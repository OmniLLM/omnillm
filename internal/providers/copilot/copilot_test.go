package copilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"omnillm/internal/cif"
)

func TestGetModels_PopulatesShapeCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[
						{"id":"gpt-5.4","name":"GPT-5.4","capabilities":{},"supported_endpoints":["/responses","ws:/responses"]},
						{"id":"grok-4.5","name":"Grok 4.5","capabilities":{"limits":{"max_context_window_tokens":328000,"max_output_tokens":128000},"supports":{"tool_calls":true,"parallel_tool_calls":true}},"supported_endpoints":["/responses"]},
						{"id":"grok-4.6","name":"Grok 4.6","capabilities":{"limits":{"max_context_window_tokens":328000,"max_output_tokens":128000},"supports":{"tool_calls":true,"parallel_tool_calls":true}},"supported_endpoints":["/responses"]},
						{"id":"claude-opus-4.7","name":"Claude Opus 4.7","capabilities":{},"supported_endpoints":["/v1/messages","/chat/completions"]},
						{"id":"gpt-4o","name":"GPT-4o","capabilities":{},"supported_endpoints":["/chat/completions"]}
					]}`))
	}))
	defer server.Close()

	provider := NewGitHubCopilotProvider("test", "")
	provider.baseURL = server.URL
	provider.token = "test-token"

	_, err := provider.GetModels()
	if err != nil {
		t.Fatalf("GetModels returned error: %v", err)
	}

	if provider.shapeCache == nil {
		t.Fatal("expected shapeCache to be populated after GetModels")
	}
	if got := provider.shapeCache["gpt-5.4"]; !got.responses {
		t.Errorf("gpt-5.4: expected Responses, got %+v", got)
	}
	for _, model := range []string{"grok-4.5", "grok-4.6"} {
		if got := provider.shapeCache[model]; !got.responses || !got.parallelTools || got.outputLimit != 128000 {
			t.Errorf("%s: unexpected capabilities %+v", model, got)
		}
	}
	if got := provider.shapeCache["claude-opus-4.7"]; !got.chat || !got.messages {
		t.Errorf("expected Messages and Chat, got %+v", got)
	}
	if got := provider.shapeCache["gpt-4o"]; !got.chat {
		t.Errorf("expected Chat, got %+v", got)
	}
}

func TestGetModels_ShapeCacheRemainsNilOnServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal server error"}`))
	}))
	defer server.Close()

	provider := NewGitHubCopilotProvider("test", "")
	provider.baseURL = server.URL
	provider.token = "test-token"

	if models, err := provider.GetModels(); err == nil || models != nil {
		t.Fatal("catalog failure invented a fallback model")
	}

	if provider.shapeCache != nil {
		t.Errorf("expected shapeCache to remain nil on server error, got %v", provider.shapeCache)
	}
}

func TestSelectShape_CatalogOverridesNamesAndForcedChat(t *testing.T) {
	provider := NewGitHubCopilotProvider("test", "")
	provider.shapeCache = modelShapeCache{
		"gpt-5.4":  {responses: true},
		"grok-4.5": {chat: true},
		"opaque":   {messages: true, responses: true},
	}
	adapter := provider.GetAdapter().(*CopilotAdapter)
	force := true
	req := &cif.CanonicalRequest{Extensions: &cif.Extensions{ForceChatCompletions: &force}}
	for model, want := range map[string]copilotAPIShape{"gpt-5.4": shapeResponses, "grok-4.5": shapeChat, "opaque": shapeMessages, "gpt-5-mini": "", "grok-4.6": ""} {
		req.Model = model
		if got := adapter.forRequest(req).shape; got != want {
			t.Errorf("%s: got %q, want %q", model, got, want)
		}
	}
}

func TestSelectShape_CustomHistoryNeedsResponses(t *testing.T) {
	profile := modelProfile{messages: true, responses: true}
	req := &cif.CanonicalRequest{Messages: []cif.CIFMessage{cif.CIFUserMessage{Content: []cif.CIFContentPart{cif.CIFToolResultPart{ToolKind: cif.CIFToolKindCustom}}}}}
	if profile.selectShape(req) != shapeResponses {
		t.Fatal("custom result lost native shape")
	}
	profile.responses = false
	if profile.selectShape(req) != "" {
		t.Fatal("custom result sent to an incompatible endpoint")
	}
}

func TestConvertCIFToOpenAI_PrependsSystemPrompt(t *testing.T) {
	provider := NewGitHubCopilotProvider("test", "")
	adapter := provider.GetAdapter().(*CopilotAdapter)
	systemPrompt := "Follow the project instructions."

	payload := adapter.convertCIFToOpenAI(&cif.CanonicalRequest{
		Model:  "grok-4.5",
		System: cif.SystemBlocksFromText(systemPrompt),
		Messages: []cif.CIFMessage{
			cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{cif.CIFTextPart{Type: "text", Text: "ping"}}},
		},
	}, newCopilotToolNameMapper(nil))

	messages := payload["messages"].([]map[string]interface{})
	if len(messages) != 2 {
		t.Fatalf("messages = %#v, want system and user messages", messages)
	}
	if messages[0]["role"] != "system" || messages[0]["content"] != systemPrompt {
		t.Fatalf("system message = %#v", messages[0])
	}
}

func TestBuildResponsesPayload_FlattensNamedToolChoice(t *testing.T) {
	provider := NewGitHubCopilotProvider("test", "")
	adapter := provider.GetAdapter().(*CopilotAdapter)
	adapter.profile.parallelTools = true

	payload := adapter.buildResponsesPayload(&cif.CanonicalRequest{
		Model: "grok-4.5",
		Tools: []cif.CIFTool{{Name: "matrix_echo", ParametersSchema: map[string]interface{}{"type": "object"}}},
		ToolChoice: map[string]interface{}{
			"type":         "function",
			"functionName": "matrix_echo",
		},
	}, false)

	choice, ok := payload["tool_choice"].(map[string]interface{})
	if !ok || choice["type"] != "function" || choice["name"] != "matrix_echo" {
		t.Fatalf("tool_choice = %#v, want flat Responses function choice", payload["tool_choice"])
	}
	if payload["parallel_tool_calls"] != true {
		t.Fatalf("parallel_tool_calls = %#v, want true", payload["parallel_tool_calls"])
	}
	if _, nested := choice["function"]; nested {
		t.Fatalf("tool_choice unexpectedly retained Chat Completions nesting: %#v", choice)
	}
}

func TestCopilotAdapter_ShapeCacheDrivesRouting(t *testing.T) {
	// Verify that a model explicitly listed as responses-only in the cache
	// routes to /responses, and a model listed as chat routes to /chat/completions,
	// regardless of the model name's GPT-5 heuristic.

	cases := []struct {
		name         string
		model        string
		shape        copilotAPIShape
		expectedPath string
		serverResp   string
	}{
		{
			name:         "cache says responses",
			model:        "some-future-model",
			shape:        shapeResponses,
			expectedPath: "/responses",
			serverResp:   `{"id":"resp_cache","model":"some-future-model","status":"completed","output":[{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`,
		},
		{
			name:         "grok cache says responses",
			model:        "grok-4.5",
			shape:        shapeResponses,
			expectedPath: "/responses",
			serverResp:   `{"id":"resp_grok","model":"grok-4.5","status":"completed","output":[{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`,
		},
		{
			name:         "cache says chat",
			model:        "gpt-5.5", // would normally route to /responses by heuristic
			shape:        shapeChat,
			expectedPath: "/chat/completions",
			serverResp: func() string {
				b, _ := json.Marshal(map[string]interface{}{
					"id":    "chatcmpl_cache",
					"model": "gpt-5.5",
					"choices": []map[string]interface{}{{
						"index":         0,
						"message":       map[string]interface{}{"role": "assistant", "content": "ok"},
						"finish_reason": "stop",
					}},
				})
				return string(b)
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var capturedPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capturedPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.serverResp))
			}))
			defer server.Close()

			provider := NewGitHubCopilotProvider("test", "")
			provider.baseURL = server.URL
			provider.token = "test-token"
			provider.shapeCache = modelShapeCache{tc.model: {responses: tc.shape == shapeResponses, chat: tc.shape == shapeChat}}
			adapter := provider.GetAdapter().(*CopilotAdapter)

			_, err := adapter.Execute(context.Background(), &cif.CanonicalRequest{
				Model: tc.model,
				Messages: []cif.CIFMessage{
					cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{cif.CIFTextPart{Type: "text", Text: "ping"}}},
				},
			})
			if err != nil {
				t.Fatalf("Execute returned error: %v", err)
			}
			if capturedPath != tc.expectedPath {
				t.Errorf("expected path %q, got %q", tc.expectedPath, capturedPath)
			}
		})
	}
}
