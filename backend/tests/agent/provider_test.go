package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	providerapi "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/provider"
	providerdomain "github.com/StephenQiu30/apelles/backend/internal/agent/domain/provider"
)

func TestProvider_FourProvidersRealHTTPChatCompletions(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		providerID string
		modelID    string
		apiKey     string
	}{
		{"deepseek", "deepseek-chat", "ds-secret"},
		{"openrouter", "anthropic/claude-3.5-haiku", "or-secret"},
		{"volcengine", "doubao-pro-32k", "vc-secret"},
		{"openai", "gpt-4o-mini", "oa-secret"},
	}

	for _, tc := range cases {
		t.Run(tc.providerID, func(t *testing.T) {
			var gotAuth, gotModel string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				gotAuth = r.Header.Get("Authorization")
				var payload struct {
					Model string `json:"model"`
				}
				_ = json.NewDecoder(r.Body).Decode(&payload)
				gotModel = payload.Model

				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "chatcmpl_" + tc.providerID,
					"choices": []map[string]any{
						{"message": map[string]any{"role": "assistant", "content": "real reply from " + tc.providerID}},
					},
					"usage": map[string]any{
						"prompt_tokens":     1200,
						"completion_tokens": 300,
						"total_tokens":      1500,
					},
				})
			}))
			defer srv.Close()

			cli := providerapi.NewClientWithOptions(providerapi.ClientOptions{
				Endpoints: map[string]providerapi.Endpoint{
					tc.providerID: {APIKey: tc.apiKey, BaseURL: srv.URL},
				},
				AllowLocalSimulation: false,
			})

			res, err := cli.Generate(ctx, &providerdomain.GenerateRequest{
				ProviderID: tc.providerID,
				ModelID:    tc.modelID,
				Messages:   []providerdomain.ModelMessage{{Role: "user", Content: "你好"}},
				MaxTokens:  1000,
			})
			if err != nil {
				t.Fatalf("generate failed: %v", err)
			}
			if gotAuth != "Bearer "+tc.apiKey {
				t.Fatalf("expected Bearer auth header, got %q", gotAuth)
			}
			if gotModel != tc.modelID {
				t.Fatalf("expected model %q, got %q", tc.modelID, gotModel)
			}
			if res.Simulated || res.PromptTokens != 1200 || res.CompletionTokens != 300 || res.CostCents <= 0 {
				t.Fatalf("unexpected real response metadata: %+v", res)
			}
		})
	}
}

func TestProvider_UnconfiguredRejectsWhenSimulationDisabledAndPriceExpiration(t *testing.T) {
	ctx := context.Background()

	// Simulation disabled -> ErrProviderNotConfigured
	cli := providerapi.NewClientWithOptions(providerapi.ClientOptions{
		AllowLocalSimulation: false,
	})
	_, err := cli.Generate(ctx, &providerdomain.GenerateRequest{
		ProviderID: "deepseek",
		ModelID:    "deepseek-chat",
		Messages:   []providerdomain.ModelMessage{{Role: "user", Content: "hi"}},
	})
	if !errors.Is(err, providerdomain.ErrProviderNotConfigured) {
		t.Fatalf("expected ErrProviderNotConfigured, got %v", err)
	}

	// Simulation enabled -> clearly marked simulated response
	simCli := providerapi.NewClientWithOptions(providerapi.ClientOptions{
		AllowLocalSimulation: true,
	})
	simRes, err := simCli.Generate(ctx, &providerdomain.GenerateRequest{
		ProviderID: "deepseek",
		ModelID:    "deepseek-chat",
		Messages:   []providerdomain.ModelMessage{{Role: "user", Content: "hi"}},
	})
	if err != nil || !simRes.Simulated || !strings.Contains(simRes.Content, "本地仿真响应") {
		t.Fatalf("expected explicitly marked simulated response, got %+v err=%v", simRes, err)
	}

	// Expire model pricing -> ValidateModelForCall & Generate reject with ErrModelPriceExpired
	expiredAt := time.Now().Add(-1 * time.Hour)
	if _, err := simCli.UpdateModel(ctx, "deepseek", "deepseek-chat", providerdomain.ModelUpdate{
		ExpiresAt: &expiredAt,
	}); err != nil {
		t.Fatalf("update model failed: %v", err)
	}
	if _, err := simCli.Generate(ctx, &providerdomain.GenerateRequest{
		ProviderID: "deepseek",
		ModelID:    "deepseek-chat",
		Messages:   []providerdomain.ModelMessage{{Role: "user", Content: "hi"}},
	}); !errors.Is(err, providerdomain.ErrModelPriceExpired) {
		t.Fatalf("expected ErrModelPriceExpired, got %v", err)
	}
}
