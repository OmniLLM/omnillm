package testcompat

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSemanticScenarioManifestCompleteness(t *testing.T) {
	required := []string{
		"plain", "one-tool-cycle", "five-sequential-tool-cycles", "parallel-interleaved-calls",
		"mixed-text-and-calls", "empty-arguments", "large-result", "tool-error",
		"thinking-before-tool", "normal-completion", "abrupt-failure", "cancellation",
	}
	seen := make(map[string]bool)
	for _, scenario := range SemanticScenarios() {
		if scenario.Name == "" {
			t.Fatal("semantic scenario has an empty name")
		}
		if seen[scenario.Name] {
			t.Fatalf("duplicate semantic scenario %q", scenario.Name)
		}
		seen[scenario.Name] = true
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("semantic scenario %q has no deterministic fixture", name)
		}
	}
	if got := len(AgenticScenario().Exchanges); got < MinimumSequentialToolCalls {
		t.Fatalf("agentic scenario has %d exchanges, want at least %d", got, MinimumSequentialToolCalls)
	}
}

func TestClientCacheFixtureCompleteness(t *testing.T) {
	required := map[string]string{
		"claude-code":                        "/v1/messages",
		"codex-cli":                          "/v1/responses",
		"droid":                              "/v1/responses",
		"github-copilot-cli-custom-provider": "/v1/chat/completions",
		"opencode":                           "/v1/chat/completions",
		"grok-build-cli":                     "/v1/chat/completions",
	}
	chatIDs := make(map[string]string)
	for _, fixture := range ClientCacheFixtures() {
		if want, ok := required[fixture.Name]; !ok || fixture.Endpoint != want {
			t.Fatalf("unexpected or duplicate client/endpoint: %s %s", fixture.Name, fixture.Endpoint)
		}
		delete(required, fixture.Name)
		var request struct{ Model string }
		if err := json.Unmarshal(fixture.Request, &request); err != nil || request.Model == "" || request.Model != fixture.Model {
			t.Fatalf("%s: request model %q, want %q: %v", fixture.Name, request.Model, fixture.Model, err)
		}
		if fixture.Name == "claude-code" && !strings.HasPrefix(request.Model, "claude-") ||
			fixture.Name == "codex-cli" && !strings.HasPrefix(request.Model, "gpt-") {
			t.Errorf("%s: incompatible model family %q", fixture.Name, request.Model)
		}
		if got := len(fixture.Exchanges); got != 5 {
			t.Fatalf("%s exchanges = %d, want 5", fixture.Name, got)
		}
		ids, results := make(map[string]bool), make(map[string]bool)
		for index, exchange := range fixture.Exchanges {
			if exchange.ID == "" || exchange.Name == "" || exchange.Result == "" || ids[exchange.ID] || results[exchange.Result] {
				t.Fatalf("%s exchange %d is incomplete or repeated", fixture.Name, index)
			}
			ids[exchange.ID], results[exchange.Result] = true, true
			if fixture.Endpoint == "/v1/chat/completions" {
				if other, ok := chatIDs[exchange.ID]; ok {
					t.Fatalf("%s reused %s's Chat history", fixture.Name, other)
				}
				chatIDs[exchange.ID] = fixture.Name
			}
		}
	}
	for name := range required {
		t.Errorf("coding-agent cache fixture %q is missing", name)
	}
}

func TestProviderStrategyManifestCompleteness(t *testing.T) {
	rows := ProviderStrategies()
	providers := make(map[string]int)
	strategies := make(map[string]bool)
	for _, row := range rows {
		if row.Name == "" || row.Model == "" || row.UpstreamShape == "" || row.StreamingStrategy == "" {
			t.Errorf("incomplete provider strategy row: %#v", row)
		}
		if strategies[row.Name] {
			t.Errorf("duplicate provider strategy name %q", row.Name)
		}
		strategies[row.Name] = true
		providers[string(row.Provider)]++
		for capabilityName, capability := range map[string]Capability{"tools": row.Tools, "streaming": row.Streaming} {
			if !capability.Supported && capability.NotApplicableReason == "" {
				t.Errorf("%s %s capability is unsupported without an explicit not-applicable reason", row.Name, capabilityName)
			}
		}
	}
	for _, provider := range SupportedProviderTypes() {
		if providers[string(provider)] == 0 {
			t.Errorf("supported provider %q has no deterministic strategy row", provider)
		}
	}
	for _, required := range []string{"copilot-chat", "copilot-responses", "copilot-claude-stream", "openai-compatible-chat", "openai-compatible-responses"} {
		if !strategies[required] {
			t.Errorf("dynamic upstream strategy %q has no deterministic row", required)
		}
	}
}
