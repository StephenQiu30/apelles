package provider

import (
	"encoding/json"
	"fmt"
	"strings"

	p "github.com/StephenQiu30/apelles/backend/internal/agent/domain/provider"
)

// The explicitly enabled local provider exercises the same tool wire contract.
// An extractive response identifies the simulation; it measures no model quality.
func (c *Client) simulateKnowledge(info p.ModelInfo, req *p.GenerateRequest) *p.GenerateResponse {
	last := req.Messages[len(req.Messages)-1]
	args := map[string]string{}
	name := ""
	text := `{"claims":[]}`
	switch last.Role {
	case "user":
		name = "search"
		parts := strings.Split(last.Content, "本次问题：")
		args["query"] = parts[len(parts)-1]
	case "tool":
		var result struct {
			References   []string `json:"references"`
			Ref, Excerpt string
		}
		if json.Unmarshal([]byte(last.Content), &result) == nil {
			if len(result.References) > 0 {
				name = "read"
				args["ref"] = result.References[0]
			}
			if result.Ref != "" && result.Excerpt != "" {
				raw, _ := json.Marshal(map[string]any{"claims": []map[string]string{{"text": "本地模拟：" + result.Excerpt, "quote": result.Excerpt, "ref": result.Ref}}})
				text = string(raw)
			}
		}
	}
	body, _ := json.Marshal(req.Messages)
	input := p.EstimateTokensFromRunes(len([]rune(string(body))))
	out := &p.GenerateResponse{Simulated: true, PriceVersion: info.PriceVersion, ProviderRequestID: fmt.Sprintf("sim_%d", c.nowFunc().UnixNano()), PromptTokens: input, FinishReason: "stop", Content: text}
	if name != "" {
		raw, _ := json.Marshal(args)
		out.FinishReason = "tool_calls"
		out.Content = ""
		out.ToolCalls = []p.ToolCall{{ID: fmt.Sprintf("tool_%d", len(req.Messages)), Type: "function", Function: p.CalledFunction{Name: name, Arguments: string(raw)}}}
	}
	out.CompletionTokens = p.EstimateTokensFromRunes(len([]rune(out.Content)) + 20)
	out.CostCents = p.CalculateCostCents(input, out.CompletionTokens, info.PromptPricePerK, info.CompletionPricePerK)
	return out
}
