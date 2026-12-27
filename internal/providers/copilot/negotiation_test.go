package copilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"omnillm/internal/cif"
	"omnillm/internal/lib/modelrouting"
	"omnillm/internal/providerdispatch"
	"omnillm/internal/providers/types"
)

func TestNegotiatedEndpointIsBoundToCandidate(t *testing.T) {
	for _, tc := range []struct {
		endpoints []string
		want      string
	}{
		{[]string{"/chat/completions", "/v1/messages"}, "/v1/messages"},
		{[]string{"/v1/messages", "/chat/completions"}, "/v1/messages"},
		{[]string{"/chat/completions", "/responses"}, "/responses"},
		{[]string{"/responses", "/chat/completions"}, "/responses"},
		{[]string{"ws:/responses", "/chat/completions"}, "/chat/completions"},
		{[]string{"ws:/responses"}, ""},
		{[]string{"https://example.invalid/responses"}, ""},
		{nil, ""},
		{[]string{}, ""},
	} {
		var calls atomic.Int32
		var refreshed atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/models" {
				endpoints := tc.endpoints
				if refreshed.Load() {
					endpoints = []string{"/unknown"}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "Opaque-ID", "supported_endpoints": endpoints}}})
				return
			}
			calls.Add(1)
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["model"] != "Opaque-ID" || r.URL.Path != tc.want {
				t.Errorf("endpoints=%v: sent %s %v: %v", tc.endpoints, r.URL.Path, payload, err)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"unsupported_api_for_model"}}`))
		}))
		t.Cleanup(server.Close)
		p := newTestAdapter(t, server.URL).provider
		if _, err := p.GetModels(); err != nil {
			t.Fatal(err)
		}
		maxTokens := 32
		req := &cif.CanonicalRequest{Model: "Opaque-ID", MaxTokens: &maxTokens, Messages: testRequest().Messages}
		ex := providerdispatch.NewExecutor(providerdispatch.ApplyGitHubCopilotSingleUpstreamMode, providerdispatch.DefaultUpstreamAPI)
		candidate, err := ex.BuildCandidate(p, req)
		if err != nil {
			t.Fatal(err)
		}
		refreshed.Store(true)
		if _, err := p.GetModels(); err != nil {
			t.Fatal(err)
		}
		if _, err := ex.Execute(context.Background(), candidate); err == nil {
			t.Error("expected protocol error")
		}
		if _, err := p.GetAdapter().Execute(context.Background(), req); err == nil {
			t.Error("expected unknown endpoint error")
		}
		var wantCalls int32
		if tc.want != "" {
			wantCalls = 1
		}
		if calls.Load() != wantCalls {
			t.Errorf("endpoints=%v: got %d requests, want %d", tc.endpoints, calls.Load(), wantCalls)
		}
	}
}

func TestCopilotCatalogCannotOutliveCredentialChange(t *testing.T) {
	p := NewGitHubCopilotProvider("one", "")
	p.token = "fixture"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.SetGitHubToken("replacement")
		_, _ = w.Write([]byte(`{"data":[{"id":"opaque","supported_endpoints":["/responses"]}]}`))
	}))
	defer server.Close()
	p.baseURL = server.URL
	if _, err := p.GetModels(); err == nil || len(p.shapeCache) != 0 {
		t.Fatal("stale model discovery published after account change")
	}
}

func TestCopilotFailoverBindsEachAccountIndependently(t *testing.T) {
	first, second := NewGitHubCopilotProvider("first", ""), NewGitHubCopilotProvider("second", "")
	first.shapeCache = modelShapeCache{"opaque": {id: "opaque", messages: true}}
	second.shapeCache = modelShapeCache{"opaque": {id: "opaque", responses: true}}
	resolve := func(_, _, _ string, _ *modelrouting.ModelCache) (*modelrouting.ResolvedModelRoute, error) {
		return &modelrouting.ResolvedModelRoute{CandidateProviders: []types.Provider{first, second}}, nil
	}
	ex := providerdispatch.NewExecutor(providerdispatch.ApplyGitHubCopilotSingleUpstreamMode, providerdispatch.DefaultUpstreamAPI)
	var seen []string
	err := ex.TryAttempts([]providerdispatch.Attempt{{RequestedModel: "opaque", NormalizedModel: "alias"}}, testRequest(), nil, resolve, nil, nil, func(c *providerdispatch.Candidate, id string) error {
		seen = append(seen, id+":"+c.UpstreamModel+":"+c.UpstreamAPI)
		if id == "first" {
			return &copilotAPIError{statusCode: 400}
		}
		return nil
	})
	if err != nil || len(seen) != 2 || seen[0] != "first:opaque:messages" || seen[1] != "second:opaque:responses" {
		t.Fatalf("attempts %v: %v", seen, err)
	}
}

func TestNativeMessagesCacheControlsDoNotRewriteToolInputs(t *testing.T) {
	raw := []byte(`{"model":"alias","cache_control":{"type":"ephemeral"},"messages":[{"role":"user","content":[{"type":"text","text":"ok"},{"type":"text","text":"next","cache_control":{"type":"ephemeral"}}]},{"role":"assistant","content":[{"type":"tool_use","input":{"cache_control":"literal","number":9007199254740993}}]}]}`)
	a := &CopilotAdapter{shape: shapeMessages, profile: modelProfile{id: "opaque", outputLimit: 128}}
	a.SetMessagesInput(raw, "alias", "", nil)
	body, err := a.messagesBody(&cif.CanonicalRequest{Model: "opaque"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		Messages  []struct {
			Content []map[string]json.RawMessage `json:"content"`
		} `json:"messages"`
		Cache any `json:"cache_control"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Cache != nil || payload.Model != "opaque" || payload.MaxTokens != 128 || payload.Messages[0].Content[1]["cache_control"] != nil || string(payload.Messages[1].Content[0]["input"]) != `{"cache_control":"literal","number":9007199254740993}` {
		t.Fatalf("unexpected native payload: %s", body)
	}
}
