package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/agent"
	"github.com/StephenQiu30/apelles/backend/internal/app"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
)

func TestAgentDisabledConfigSkipsTasksAndKafka(t *testing.T) {
	t.Setenv("AGENT_ENABLED", "false")
	t.Setenv("AGENT_TASKS_ENABLED", "true")
	t.Setenv("AGENT_SERVICE_TOKEN", "")
	t.Setenv("KAFKA_BROKERS", "")

	cfg, err := agent.LoadConfig()
	if err != nil {
		t.Fatalf("load disabled agent config: %v", err)
	}
	if !cfg.Disabled {
		t.Fatal("expected agent config to be disabled")
	}
	taskCfg, err := agent.LoadTaskConfig()
	if err != nil {
		t.Fatalf("expected disabled agent to skip task validation, got %v", err)
	}
	if taskCfg != nil {
		t.Fatalf("expected nil task config when agent is disabled, got %+v", taskCfg)
	}
}

func TestBackendRunsIndependentlyWhenAgentDisabled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var workers sync.WaitGroup
	accounts := identity.New(nil, nil, identity.Config{})

	router := app.New(nil, accounts, app.Options{
		Lifecycle:  ctx,
		Background: &workers,
		Agent:      agent.Config{Disabled: true},
	})

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/assistant/governance/summary"},
		{http.MethodGet, "/api/assistant/models"},
		{http.MethodPost, "/api/studio/workspaces/ws1/ips/ip1/knowledge/search"},
		{http.MethodPost, "/api/studio/workspaces/ws1/ips/ip1/knowledge/questions"},
		{http.MethodPost, "/api/works/w1/knowledge/search"},
		{http.MethodPost, "/api/works/w1/remix/knowledge/search"},
		{http.MethodPost, "/internal/agent/memories/recall"},
		{http.MethodPost, "/internal/agent/tasks"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		if resp.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s returned %d, expected 503: %s", tc.method, tc.path, resp.Code, resp.Body.String())
		}
		if got := resp.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s %s Cache-Control = %q, want no-store", tc.method, tc.path, got)
		}
		var payload map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("%s %s invalid json: %v", tc.method, tc.path, err)
		}
		if payload["error"] != "agent_service_disabled" {
			t.Fatalf("%s %s error = %q, want agent_service_disabled", tc.method, tc.path, payload["error"])
		}
	}

	// Non-agent business routes remain mounted and unaffected.
	req := httptest.NewRequest(http.MethodGet, "/api/identity/me", nil)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/identity/me returned %d, expected 401", resp.Code)
	}

	cancel()
	workers.Wait()
}
