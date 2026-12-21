package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/agentservice"
	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	provider "github.com/StephenQiu30/apelles/backend/internal/agent/domain/provider"
	"github.com/gin-gonic/gin"
)

func newTestKnowledgeRunner(t *testing.T) *agentservice.Runner {
	t.Helper()
	gin.SetMode(gin.TestMode)
	const serviceToken = "test-agent-service-token"

	var runner *agentservice.Runner
	bridgeRouter := gin.New()
	bridgeServer := httptest.NewServer(bridgeRouter)
	t.Cleanup(bridgeServer.Close)

	agentServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/knowledge-runs" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+serviceToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			RunID         string `json:"runId"`
			Prompt        string `json:"prompt"`
			CallbackURL   string `json:"callbackUrl"`
			CallbackToken string `json:"callbackToken"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		callBridge := func(kind string, payload any) (json.RawMessage, error) {
			raw, err := json.Marshal(map[string]any{"kind": kind, "payload": payload})
			if err != nil {
				return nil, err
			}
			cbReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, req.CallbackURL, bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			cbReq.Header.Set("Authorization", "Bearer "+req.CallbackToken)
			cbReq.Header.Set("Content-Type", "application/json")
			cbResp, err := http.DefaultClient.Do(cbReq)
			if err != nil {
				return nil, err
			}
			defer cbResp.Body.Close()
			if cbResp.StatusCode != http.StatusOK {
				return nil, errors.New("bridge rejected")
			}
			var env struct {
				Payload json.RawMessage `json:"payload"`
			}
			if err := json.NewDecoder(cbResp.Body).Decode(&env); err != nil {
				return nil, err
			}
			return env.Payload, nil
		}

		tools := []map[string]any{
			{"type": "function", "function": map[string]any{"name": "search", "description": "search", "parameters": map[string]any{"type": "object"}}},
			{"type": "function", "function": map[string]any{"name": "read", "description": "read", "parameters": map[string]any{"type": "object"}}},
		}
		messages := []provider.ModelMessage{
			{Role: "system", Content: "仅根据本轮 search 后 read 取得的原文答复。仅输出 JSON 对象 {claims:[{text,ref,quote}]}。"},
			{Role: "user", Content: req.Prompt},
		}
		for range 8 {
			rawReply, err := callBridge("model", map[string]any{"messages": messages, "tools": tools})
			if err != nil {
				http.Error(w, "model bridge failed", http.StatusBadGateway)
				return
			}
			var reply provider.GenerateResponse
			if err := json.Unmarshal(rawReply, &reply); err != nil {
				http.Error(w, "invalid model reply", http.StatusBadGateway)
				return
			}
			messages = append(messages, provider.ModelMessage{
				Role:      "assistant",
				Content:   reply.Content,
				ToolCalls: reply.ToolCalls,
			})
			if reply.FinishReason == "stop" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"answer": reply.Content})
				return
			}
			if reply.FinishReason != "tool_calls" {
				http.Error(w, "incomplete output", http.StatusBadGateway)
				return
			}
			for _, tc := range reply.ToolCalls {
				var args json.RawMessage = json.RawMessage(tc.Function.Arguments)
				toolOut, err := callBridge(tc.Function.Name, args)
				if err != nil {
					http.Error(w, "tool bridge failed", http.StatusBadGateway)
					return
				}
				messages = append(messages, provider.ModelMessage{
					Role:       "tool",
					ToolCallID: tc.ID,
					Content:    string(toolOut),
				})
			}
		}
		http.Error(w, "max turns exceeded", http.StatusBadGateway)
	}))
	t.Cleanup(agentServer.Close)

	runner = agentservice.NewRunner(agentServer.URL, serviceToken, bridgeServer.URL)
	runner.RegisterRoutes(bridgeRouter)
	return runner
}

func TestKnowledgeRunUnconfiguredReturnsUnavailable(t *testing.T) {
	runner := agentservice.NewRunner("", "", "")
	_, err := runner.Execute(t.Context(), "run-1", "hello", func(context.Context, string, json.RawMessage) (any, error) {
		t.Fatal("bridge should not be called when agent service is unconfigured")
		return nil, nil
	})
	if !errors.Is(err, app.ErrAgentServiceUnavailable) {
		t.Fatalf("expected ErrAgentServiceUnavailable, got %v", err)
	}
}

func TestKnowledgeRunCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	runner := newTestKnowledgeRunner(t)
	_, err := runner.Execute(ctx, "test-run", "test", func(ctx context.Context, kind string, payload json.RawMessage) (any, error) {
		if kind != "model" {
			t.Fatal(kind)
		}
		cancel()
		return nil, ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestKnowledgeRunRemoteBridgeProtocol(t *testing.T) {
	runner := newTestKnowledgeRunner(t)
	calls := 0
	output, err := runner.Execute(t.Context(), "test-loop", "资料", func(ctx context.Context, kind string, payload json.RawMessage) (any, error) {
		calls++
		switch kind {
		case "model":
			var request provider.GenerateRequest
			if err := json.Unmarshal(payload, &request); err != nil {
				t.Fatal(err)
			}
			if len(request.Tools) != 2 {
				t.Fatalf("missing tools: %s", payload)
			}
			if calls == 1 {
				return provider.GenerateResponse{
					ToolCalls:    []provider.ToolCall{{ID: "call-1", Type: "function", Function: provider.CalledFunction{Name: "search", Arguments: `{"query":"资料"}`}}},
					FinishReason: "tool_calls",
				}, nil
			}
			last := request.Messages[len(request.Messages)-1]
			if last.ToolCallID != "call-1" || last.Role != "tool" || last.Content != `{"state":"no_match"}` {
				t.Fatalf("bad result %v", last)
			}
			return provider.GenerateResponse{Content: "done", FinishReason: "stop"}, nil
		case "search":
			return map[string]string{"state": "no_match"}, nil
		default:
			t.Fatalf("unexpected %s", kind)
		}
		return nil, nil
	})
	if err != nil || calls != 3 || output != "done" {
		t.Fatalf("%q calls=%d err=%v", output, calls, err)
	}
}

func TestKnowledgeRunPropagatesBridgeDomainErrors(t *testing.T) {
	runner := newTestKnowledgeRunner(t)
	sentinel := errors.New("evidence denied sentinel")
	_, err := runner.Execute(t.Context(), "test-err", "资料", func(context.Context, string, json.RawMessage) (any, error) {
		return nil, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
