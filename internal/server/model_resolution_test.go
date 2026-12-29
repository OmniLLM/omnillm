package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"omnillm/internal/cif"
	"omnillm/internal/lib/modelrouting"
	"omnillm/internal/providerdispatch"
	"omnillm/internal/providers/types"
)

type failedCatalog struct{ *stubProvider }

func (*failedCatalog) GetModels() (*types.ModelsResponse, error) {
	return nil, errors.New("private discovery diagnostic")
}

func TestGenerationErrorSurvivesMissingFallback(t *testing.T) {
	p := &stubProvider{id: "stub", instanceID: "working", models: &types.ModelsResponse{Data: []types.Model{{ID: "present"}}}}
	p.adapter = &stubAdapter{provider: p}
	want := errors.New("generation failed")
	executor := providerdispatch.NewExecutor(nil, nil)
	got := executor.TryAttempts([]providerdispatch.Attempt{{RequestedModel: "present"}, {RequestedModel: "missing"}}, &cif.CanonicalRequest{}, modelrouting.NewModelCache(), modelrouting.ProviderResolver([]types.Provider{p}), nil, nil, func(*providerdispatch.Candidate, string) error { return want })
	if !errors.Is(got, want) {
		t.Fatalf("expected generation failure, got %v", got)
	}
}

func TestGenerationModelResolution(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{copilotMessages, `{"model":%q,"max_tokens":128,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/chat/completions", `{"model":%q,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/responses", `{"model":%q,"input":"hi"}`},
		{"/v1beta/models/%s:generateContent", geminiPrompt},
	} {
		t.Run(tc.path, func(t *testing.T) {
			const advertised = "claude-opus-4.7"
			reply := copilotWireReply(t, advertised, copilotMessages, false, nil)
			id, requests := registerCopilotScript(t, advertised, []string{copilotMessages}, copilotMessages, http.StatusOK, []string{reply, reply, reply})
			srv := newTestServer(t)
			defer srv.Close()
			check := func(model string, status int, part string) {
				t.Helper()
				path, body := tc.path, tc.body
				if strings.Contains(path, "%s") {
					path = fmt.Sprintf(path, model)
				} else {
					body = fmt.Sprintf(body, model)
				}
				resp := postJSON(t, srv.URL+path, body, nil)
				result := readBody(t, resp)
				if resp.StatusCode != status || !strings.Contains(result, part) || strings.Contains(result, "private discovery") {
					t.Errorf("%s: expected %d %q, got %d %s", model, status, part, resp.StatusCode, result)
				}
				if status != 200 {
					if len(requests) != 0 {
						t.Fatal("unexpected generation")
					}
					return
				}
				if len(requests) != 1 {
					t.Fatalf("expected one generation for %s", model)
				}
				var payload struct {
					Model string `json:"model"`
				}
				if err := json.Unmarshal((<-requests).body, &payload); err != nil || payload.Model != advertised {
					t.Fatalf("wire model %q, err: %v", payload.Model, err)
				}
			}
			check("claude-opus-4-8", 404, "model_not_found")
			check(id+"/claude-opus-4-8", 404, "/v1/models")
			check("claude-opus-4-7", 200, "")
			check(id+"/claude-opus-4-7", 200, "")
			registerProviderAndActivate(t, &failedCatalog{&stubProvider{id: "stub", instanceID: "broken-catalog", name: "broken-catalog"}})
			check("claude-opus-4-7", 200, "")
			check("claude-opus-4-8", 503, "model_catalog_unavailable")
			check(id+"/claude-opus-4-8", 404, "model_not_found")
		})
	}
}
