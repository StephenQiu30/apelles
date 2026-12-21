package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/agent"
	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/assistant"
	usageapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/usage"
	"github.com/gin-gonic/gin"
)

func TestServer_TrustedAuthAndGovernanceRBAC(t *testing.T) {
	sessionsMap := map[string]assistant.Actor{
		"tok_admin":      {UserID: "usr_admin", EmailVerified: true, Roles: []string{"admin"}, AccountStatus: "active"},
		"tok_instructor": {UserID: "usr_inst", EmailVerified: true, Roles: []string{"instructor"}, AccountStatus: "active"},
		"tok_student":    {UserID: "usr_stu", EmailVerified: true, Roles: []string{"student"}, AccountStatus: "active"},
	}
	router := gin.New()
	usageSvc := usageapp.NewService()
	agent.NewWithDeps(agent.Config{AllowLocalSimulation: true}, agent.Deps{
		UsageService: usageSvc,
		SessionResolver: func(_ context.Context, token string) (*assistant.Actor, error) {
			actor, ok := sessionsMap[token]
			if !ok {
				return nil, assistant.ErrUnauthorized
			}
			return &actor, nil
		},
	}).RegisterRoutes(router)

	doReq := func(method, path, cookie string, body any, headers map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "ai2_session", Value: cookie})
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// Spoofed X-User-ID without ai2_session MUST return 401; short cookie MUST NOT panic.
	if w := doReq(http.MethodGet, "/api/assistant/governance/summary", "", nil, map[string]string{"X-User-ID": "usr_admin"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-User-ID spoofed without cookie, got %d", w.Code)
	}
	if w := doReq(http.MethodGet, "/api/assistant/governance/summary", "ab", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for short invalid cookie without panic, got %d", w.Code)
	}

	// Non-admin roles MUST get 403 on governance/model mutations.
	if w := doReq(http.MethodPost, "/api/assistant/governance/pause", "tok_instructor", map[string]any{"paused": true}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin pausing AI, got %d", w.Code)
	}
	if w := doReq(http.MethodPatch, "/api/assistant/models/openrouter/anthropic/claude-3.5-haiku", "tok_instructor", map[string]any{"enabled": false}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin updating model, got %d", w.Code)
	}

	// Authenticated users can query their own summary and model list.
	if w := doReq(http.MethodGet, "/api/assistant/governance/summary", "tok_student", nil, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 for student governance summary, got %d: %s", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodGet, "/api/assistant/models", "tok_student", nil, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 for student model catalog, got %d: %s", w.Code, w.Body.String())
	}

	// Admin can update OpenRouter model containing slash in modelId, budget config, pause toggle, and reconciliations.
	if w := doReq(http.MethodPatch, "/api/assistant/models/openrouter/anthropic/claude-3.5-haiku", "tok_admin", map[string]any{"priceVersion": "v2-2026-12"}, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin updating OpenRouter model, got %d: %s", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodPatch, "/api/assistant/governance/budget", "tok_admin", map[string]any{"alertThresholdPct": 75}, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 updating budget config, got %d: %s", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodPost, "/api/assistant/governance/pause", "tok_admin", map[string]any{"paused": true, "reason": "check"}, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 pausing AI, got %d: %s", w.Code, w.Body.String())
	}
	if w := doReq(http.MethodGet, "/api/assistant/governance/reconciliations", "tok_admin", nil, nil); w.Code != http.StatusOK {
		t.Fatalf("expected 200 listing reconciliations, got %d: %s", w.Code, w.Body.String())
	}
}
