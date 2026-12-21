// Package agentservice delegates grounded knowledge runs to the independent
// TypeScript agent service over HTTP while keeping tool/model authority in Go.
package agentservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	"github.com/gin-gonic/gin"
)

const (
	maxBridgeBodyBytes = 256 << 10
	defaultTimeout     = 90 * time.Second
)

// Bridge handles one scoped tool or model callback issued by the independent agent service.
type Bridge = func(context.Context, string, json.RawMessage) (any, error)

type activeRun struct {
	token  string
	bridge Bridge
	mu     sync.Mutex
	err    error
}

func (r *activeRun) recordError(err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	if r.err == nil {
		r.err = err
	}
	r.mu.Unlock()
}

func (r *activeRun) recordedError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// Runner executes knowledge Q&A loops by invoking the independent agent service.
// When the remote agent service is not configured, Execute returns ErrAgentServiceUnavailable
// without affecting any other backend functionality.
type Runner struct {
	serviceURL      string
	serviceToken    string
	callbackBaseURL string
	client          *http.Client

	mu     sync.Mutex
	active map[string]*activeRun
}

// NewRunner creates a remote runner targeting the independent agent service.
func NewRunner(serviceURL, serviceToken, callbackBaseURL string) *Runner {
	return &Runner{
		serviceURL:      strings.TrimRight(strings.TrimSpace(serviceURL), "/"),
		serviceToken:    strings.TrimSpace(serviceToken),
		callbackBaseURL: strings.TrimRight(strings.TrimSpace(callbackBaseURL), "/"),
		client:          &http.Client{},
		active:          make(map[string]*activeRun),
	}
}

// RegisterRoutes exposes the internal per-run callback endpoint consumed by the independent agent service.
func (r *Runner) RegisterRoutes(router gin.IRouter) {
	router.POST("/internal/agent/knowledge-runs/:runId/bridge", r.handleBridge)
}

// Execute invokes POST /internal/knowledge-runs on the independent agent service
// and serves scoped search/read/model callbacks back to Go for the lifetime of the run.
func (r *Runner) Execute(ctx context.Context, runID, prompt string, bridge Bridge) (string, error) {
	if r.serviceURL == "" || r.serviceToken == "" || r.callbackBaseURL == "" {
		return "", app.ErrAgentServiceUnavailable
	}
	callbackToken, err := generateToken()
	if err != nil {
		return "", fmt.Errorf("generate bridge token: %w", err)
	}
	entry := &activeRun{token: callbackToken, bridge: bridge}
	r.mu.Lock()
	r.active[runID] = entry
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.active, runID)
		r.mu.Unlock()
	}()

	runCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	body, err := json.Marshal(struct {
		RunID         string `json:"runId"`
		Prompt        string `json:"prompt"`
		CallbackURL   string `json:"callbackUrl"`
		CallbackToken string `json:"callbackToken"`
	}{
		RunID:         runID,
		Prompt:        prompt,
		CallbackURL:   r.callbackBaseURL + "/internal/agent/knowledge-runs/" + url.PathEscape(runID) + "/bridge",
		CallbackToken: callbackToken,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(runCtx, http.MethodPost, r.serviceURL+"/internal/knowledge-runs", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+r.serviceToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if recorded := entry.recordedError(); recorded != nil {
			return "", recorded
		}
		return "", fmt.Errorf("%w: %v", app.ErrAgentServiceUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if recorded := entry.recordedError(); recorded != nil {
			return "", recorded
		}
		if resp.StatusCode == http.StatusServiceUnavailable {
			return "", app.ErrAgentServiceUnavailable
		}
		return "", fmt.Errorf("agent service returned HTTP %d", resp.StatusCode)
	}

	var reply struct {
		Answer string `json:"answer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBridgeBodyBytes)).Decode(&reply); err != nil {
		return "", fmt.Errorf("decode agent service reply: %w", err)
	}
	if strings.TrimSpace(reply.Answer) == "" {
		return "", errors.New("agent service returned empty answer")
	}
	return reply.Answer, nil
}

func (r *Runner) handleBridge(c *gin.Context) {
	runID := c.Param("runId")
	r.mu.Lock()
	entry := r.active[runID]
	r.mu.Unlock()
	if entry == nil {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "run_not_active"})
		return
	}
	expected := []byte("Bearer " + entry.token)
	if subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), expected) != 1 {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBridgeBodyBytes)
	var req struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	switch req.Kind {
	case "model", "search", "read":
	default:
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid_operation"})
		return
	}
	data, err := entry.bridge(c.Request.Context(), req.Kind, req.Payload)
	if err != nil {
		entry.recordError(err)
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "bridge_failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"payload": data})
}

func generateToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
