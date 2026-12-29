package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"omnillm/internal/cif"
	"omnillm/internal/database"
	"omnillm/internal/testcompat"
)

const geminiPrompt = `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`

func TestGeminiGatewayValidation(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()
	for _, tc := range []struct {
		action, body, auth string
		status             int
	}{
		{"streamGenerateContent?alt=sse&key=test-api-key", geminiPrompt, "", 401},
		{"generateContent", "{", "Bearer test-api-key", 400},
		{"streamGenerateContent?alt=sse", "{}", "Bearer test-api-key", 400},
		{"generateContent", strings.Repeat(" ", 16<<20+1), "Bearer test-api-key", 413},
		{"other", geminiPrompt, "Bearer test-api-key", 404},
	} {
		resp := postJSON(t, srv.URL+"/v1beta/models/opaque:"+tc.action, tc.body, map[string]string{"Authorization": tc.auth})
		body := readBody(t, resp)
		if resp.StatusCode != tc.status || tc.status != 404 && !json.Valid([]byte(body)) {
			t.Errorf("%s: got %d %s, want %d", tc.action, resp.StatusCode, body, tc.status)
		}
	}
}

func TestGeminiVirtualFailoverAndCache(t *testing.T) {
	srv, _ := newResponseCacheTestServer(t)
	var first, second atomic.Int64
	var model string
	setupVirtualModel(t, "gemini-fixture", database.LbStrategyPriority, []vmUpstreamSpec{
		{providerID: "gem-first", modelID: "unavailable", executeErr: errors.New("unavailable"), capturedCount: &first},
		{providerID: "gem-second", modelID: "org/opaque", capturedCount: &second, capturedModel: &model},
	})
	for _, action := range []string{"generateContent", "streamGenerateContent?alt=sse", "generateContent"} {
		resp := postJSON(t, srv.URL+"/v1beta/models/gemini-fixture:"+action, geminiPrompt, nil)
		body := readBody(t, resp)
		if resp.StatusCode != 200 || strings.Count(body, "vm-pong") != 1 || strings.Count(body, `"finishReason":"STOP"`) != 1 || strings.HasPrefix(body, "data:") != strings.HasPrefix(action, "stream") {
			t.Fatalf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	if first.Load() != 1 || second.Load() != 1 || model != "org/opaque" {
		t.Fatalf("calls=%d/%d model=%s", first.Load(), second.Load(), model)
	}
}

func TestGeminiStreamTermination(t *testing.T) {
	for _, disconnect := range []bool{true, false} {
		t.Run(fmt.Sprint(disconnect), func(t *testing.T) {
			cancelled := make(chan struct{})
			registerStubProvider(t, "org/stream", nil, func(ctx context.Context, _ *cif.CanonicalRequest) (<-chan cif.CIFStreamEvent, error) {
				events := make(chan cif.CIFStreamEvent, 2)
				events <- cif.CIFContentDelta{Delta: cif.TextDelta{Text: "partial"}}
				if disconnect {
					go func() { <-ctx.Done(); close(cancelled); close(events) }()
				} else {
					events <- cif.CIFStreamError{Error: cif.ErrorInfo{Message: "private upstream detail"}}
					close(events)
				}
				return events, nil
			})
			srv := newTestServer(t)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			req := newAuthenticatedRequest(t, "POST", srv.URL+"/v1beta/models/org/stream:streamGenerateContent?alt=sse", strings.NewReader(geminiPrompt))
			resp, err := http.DefaultClient.Do(req.WithContext(ctx))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("status %d", resp.StatusCode)
			}
			if disconnect {
				cancel()
				select {
				case <-cancelled:
				case <-time.After(2 * time.Second):
					t.Fatal("upstream not cancelled")
				}
			} else if body := readBody(t, resp); strings.Count(body, "partial") != 1 || !strings.Contains(body, `"error"`) || strings.Contains(body, "private") || strings.Contains(body, "finishReason") {
				t.Fatalf("unexpected interrupted stream: %s", body)
			}
		})
	}
}

func TestGeminiCopilotToolLoops(t *testing.T) {
	for _, path := range []string{copilotMessages, copilotResponses, copilotChat} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", strings.TrimPrefix(path, "/"), stream), func(t *testing.T) {
				exchanges := testcompat.AgenticScenario().Exchanges
				if len(exchanges) != testcompat.MinimumSequentialToolCalls {
					t.Fatal("incomplete agent fixture")
				}
				var replies []string
				for i := range exchanges {
					exchanges[i].ID = "toolu_" + exchanges[i].ID
					replies = append(replies, copilotWireReply(t, testcompat.Model, path, stream, &exchanges[i]))
				}
				replies = append(replies, copilotWireReply(t, testcompat.Model, path, stream, nil))
				id, requests := registerCopilotScript(t, testcompat.Model, []string{path}, path, 200, replies)
				srv := newTestServer(t)
				defer srv.Close()
				action := "generateContent"
				if stream {
					action = "streamGenerateContent?alt=sse"
				}
				url := srv.URL + "/v1beta/models/" + id + "/" + testcompat.Model + ":" + action
				contents := []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "read"}}}}
				for turn := range replies {
					decl := map[string]any{"name": exchanges[0].Name, "parameters": map[string]any{"type": "OBJECT"}}
					payload := map[string]any{"contents": contents, "tools": []any{map[string]any{"functionDeclarations": []any{decl}}}}
					resp := postJSON(t, url, mustMarshalJSON(t, payload), nil)
					body := readBody(t, resp)
					if resp.StatusCode != 200 || len(requests) != 1 || strings.Count(body, `"finishReason":"STOP"`) != 1 || strings.Contains(body, "[DONE]") {
						t.Fatalf("turn %d: %d %s", turn, resp.StatusCode, body)
					}
					wire := string((<-requests).body)
					if path == copilotResponses && turn > 0 {
						var upstream struct {
							Input []struct {
								Type   string
								Output json.RawMessage
							}
						}
						if err := json.Unmarshal([]byte(wire), &upstream); err != nil {
							t.Fatal(err)
						}
						outputs := 0
						for _, item := range upstream.Input {
							if item.Type == "function_call_output" {
								var text string
								if err := json.Unmarshal(item.Output, &text); err != nil || !json.Valid([]byte(text)) {
									t.Fatal("Responses requires JSON text for Gemini object results")
								}
								outputs++
							}
						}
						if outputs != turn {
							t.Fatalf("expected %d results, got %d", turn, outputs)
						}
					}
					for i := 0; i < turn; i++ {
						if !strings.Contains(wire, exchanges[i].ID) || !strings.Contains(wire, fmt.Sprintf("marker-%d", i)) {
							t.Fatalf("missing history for call %d", i)
						}
					}
					if turn == len(exchanges) {
						if !strings.Contains(body, testcompat.FinalAnswer) || strings.Contains(body, "functionCall") {
							t.Fatalf("bad final: %s", body)
						}
						break
					}
					var calls []map[string]any
					for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
						if line == "" {
							continue
						}
						var chunk struct {
							Candidates []struct {
								Content struct {
									Parts []struct{ FunctionCall map[string]any }
								}
							}
						}
						if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk); err != nil {
							t.Fatal(err)
						}
						for _, candidate := range chunk.Candidates {
							for _, part := range candidate.Content.Parts {
								if part.FunctionCall != nil {
									calls = append(calls, part.FunctionCall)
								}
							}
						}
					}
					x := exchanges[turn]
					if len(calls) != 1 || calls[0]["id"] != x.ID || calls[0]["name"] != x.Name || mustMarshalJSON(t, calls[0]["args"]) != mustMarshalJSON(t, x.Arguments) {
						t.Fatalf("bad call %s", body)
					}
					result := map[string]any{"id": x.ID, "name": x.Name, "response": map[string]any{"output": fmt.Sprintf("marker-%d", turn)}}
					contents = append(contents, map[string]any{"role": "model", "parts": []any{map[string]any{"functionCall": calls[0]}}}, map[string]any{"role": "user", "parts": []any{map[string]any{"functionResponse": result}}})
				}
			})
		}
	}
}
