package openaicompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"omnillm/internal/cif"
	"strings"
	"testing"
)

func TestBuildChatRequest_PromptCacheModes(t *testing.T) {
	key, retention := "session-a", "24h"
	ttl := cif.CIFCacheTTL1h
	control := &cif.CIFCacheControl{Type: "ephemeral", TTL: &ttl}
	request := &cif.CanonicalRequest{
		Model:       "gpt-5",
		System:      []cif.CIFSystemBlock{{Type: "text", Text: "stable", CacheControl: control}},
		Messages:    []cif.CIFMessage{cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{cif.CIFTextPart{Type: "text", Text: "question"}}}},
		PromptCache: &cif.CIFPromptCacheRequest{Automatic: control, Key: &key, Retention: &retention},
	}

	native, err := BuildChatRequest("gpt-5", request, false, Config{PromptCacheMode: PromptCacheOpenAINative})
	if err != nil {
		t.Fatal(err)
	}
	if native.PromptCacheKey == nil || *native.PromptCacheKey != key || native.PromptCacheRetention == nil || *native.PromptCacheRetention != retention {
		t.Fatalf("native controls changed: %#v", native)
	}
	if native.Messages[0].CacheControl != nil {
		t.Fatalf("native mode leaked inline marker: %#v", native.Messages)
	}

	inline, err := BuildChatRequest("compatible", request, false, Config{PromptCacheMode: PromptCacheAnthropicInline})
	if err != nil {
		t.Fatal(err)
	}
	parts, ok := inline.Messages[0].Content.([]ContentPart)
	if !ok || len(parts) != 1 || parts[0].CacheControl == nil || parts[0].CacheControl.TTL == nil || *parts[0].CacheControl.TTL != cif.CIFCacheTTL1h {
		t.Fatalf("inline system marker changed: %#v", inline.Messages[0])
	}
	if inline.Extras["cache_control"] == nil {
		t.Fatalf("automatic control missing: %#v", inline.Extras)
	}
}

func TestBuildChatRequest_AppliesDefaultsToolsAndSystemPrompt(t *testing.T) {
	defaultTemp := 0.3
	defaultTopP := 0.9
	maxTokens := 64
	userID := "  " + strings.Repeat("u", 80) + "  "
	request := &cif.CanonicalRequest{
		Model:  "gpt-4o",
		System: cif.SystemBlocksFromText("Be terse."),
		Messages: []cif.CIFMessage{
			cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{cif.CIFTextPart{Type: "text", Text: "Hello"}}},
		},
		MaxTokens: &maxTokens,
		UserID:    &userID,
		Tools: []cif.CIFTool{{
			Name:             "get_weather",
			ParametersSchema: map[string]interface{}{"type": "object"},
		}},
		ToolChoice: "auto",
	}

	out, err := BuildChatRequest("gpt-4o", request, true, Config{
		DefaultTemperature:   &defaultTemp,
		DefaultTopP:          &defaultTopP,
		IncludeUsageInStream: true,
		Extras:               map[string]interface{}{"enable_thinking": true},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Model != "gpt-4o" || !out.Stream {
		t.Fatalf("unexpected request: %#v", out)
	}
	if out.Temperature == nil || *out.Temperature != defaultTemp {
		t.Fatalf("unexpected temperature: %#v", out.Temperature)
	}
	if out.TopP == nil || *out.TopP != defaultTopP {
		t.Fatalf("unexpected top_p: %#v", out.TopP)
	}
	if out.MaxTokens == nil || *out.MaxTokens != maxTokens {
		t.Fatalf("unexpected max tokens: %#v", out.MaxTokens)
	}
	if out.User == nil || len(*out.User) != 64 {
		t.Fatalf("unexpected user id: %#v", out.User)
	}
	if len(out.Messages) != 2 || out.Messages[0].Role != "system" {
		t.Fatalf("unexpected messages: %#v", out.Messages)
	}
	if len(out.Tools) != 1 || out.Tools[0].Function.Name != "get_weather" {
		t.Fatalf("unexpected tools: %#v", out.Tools)
	}
	if out.StreamOptions == nil || !out.StreamOptions.IncludeUsage {
		t.Fatalf("unexpected stream options: %#v", out.StreamOptions)
	}
	if out.Extras["enable_thinking"] != true {
		t.Fatalf("unexpected extras: %#v", out.Extras)
	}
}

func TestMarshal_MergesExtras(t *testing.T) {
	body, err := Marshal(&ChatRequest{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "Hello"}},
		Extras:   map[string]interface{}{"enable_thinking": true},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, `"enable_thinking":true`) {
		t.Fatalf("expected extras in marshaled body: %s", text)
	}
}

func TestMarshal_ReappliesUserTruncationAfterExtrasMerge(t *testing.T) {
	body, err := Marshal(&ChatRequest{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "Hello"}},
		Extras: map[string]interface{}{
			"user": "  " + strings.Repeat("x", 80) + "  ",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("unexpected json error: %v", err)
	}
	user, _ := payload["user"].(string)
	if len(user) != 64 {
		t.Fatalf("expected truncated user length 64, got %d", len(user))
	}
}

func TestBuildChatRequest_AssistantToolCallsOmitEmptyContent(t *testing.T) {
	request := &cif.CanonicalRequest{
		Model: "deepseek-v4-flash",
		Messages: []cif.CIFMessage{
			cif.CIFAssistantMessage{
				Role: "assistant",
				Content: []cif.CIFContentPart{
					cif.CIFToolCallPart{
						Type:          "tool_call",
						ToolCallID:    "call_ls",
						ToolName:      "ls",
						ToolArguments: map[string]interface{}{"path": "."},
					},
				},
			},
		},
	}

	out, err := BuildChatRequest("deepseek-v4-flash", request, false, Config{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Messages) != 1 {
		t.Fatalf("unexpected messages: %#v", out.Messages)
	}
	if out.Messages[0].Content != nil {
		t.Fatalf("expected assistant tool-call content to be omitted, got %#v", out.Messages[0].Content)
	}
}

func TestExecute_ParsesChatResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat_123","model":"gpt-4o","choices":[{"message":{"content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer srv.Close()

	resp, err := Execute(context.Background(), srv.URL, map[string]string{"Authorization": "Bearer test"}, &ChatRequest{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "ping"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ID != "chat_123" || resp.Model != "gpt-4o" {
		t.Fatalf("unexpected response identity: %#v", resp)
	}
	if len(resp.Content) != 1 {
		t.Fatalf("unexpected content: %#v", resp.Content)
	}
}

func TestParseSSEPreservesTrailingCacheUsage(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"id":"chat_stream","model":"gpt-5","choices":[{"delta":{"content":"ok"},"finish_reason":""}]}`,
		`data: {"id":"chat_stream","model":"gpt-5","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`data: {"id":"chat_stream","model":"gpt-5","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":80}}}`,
		`data: [DONE]`,
	}, "\n")
	events := make(chan cif.CIFStreamEvent, 8)
	go ParseSSE(context.Background(), io.NopCloser(strings.NewReader(stream)), events)
	var end cif.CIFStreamEnd
	for event := range events {
		if typed, ok := event.(cif.CIFStreamEnd); ok {
			end = typed
		}
	}
	if end.Usage == nil || end.Usage.CacheReadInputTokens == nil || *end.Usage.CacheReadInputTokens != 80 || end.Usage.InputTokens != 100 {
		t.Fatalf("stream cache usage lost: %#v", end.Usage)
	}
}

func TestParseSSETermination(t *testing.T) {
	const first = `data: {"id":"chat_1","choices":[{"delta":{"content":"A"}}]}` + "\n\n"
	const last = `data: {"choices":[{"delta":{"content":"B"},"finish_reason":"stop"}]}` + "\n\n"
	const failure = `data: {"error":{"type":"server_error","message":"provider failed"}}` + "\n\n"
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name, stream, text string
		failed             bool
	}{
		{"combined final choice", first + last + done, "AB", false},
		{"clean EOF after finish", first + last, "AB", false},
		{"sentinel without finish", first + done, "A", false},
		{"unexpected EOF", first, "A", true},
		{"error before content", failure + done, "", true},
		{"error after content", first + failure + done, "A", true},
		{"error after finish", first + last + failure + done, "AB", true},
		{"non-object error", first + "data:{\"error\":\"unavailable\"}\n\n" + done, "A", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan cif.CIFStreamEvent)
			go ParseSSE(t.Context(), io.NopCloser(strings.NewReader(tc.stream)), events)
			var text string
			var terminal cif.CIFStreamEvent
			for event := range events {
				if terminal != nil {
					t.Fatalf("unexpected %T after %T", event, terminal)
				}
				switch e := event.(type) {
				case cif.CIFContentDelta:
					if d, ok := e.Delta.(cif.TextDelta); ok {
						text += d.Text
					}
				case cif.CIFStreamEnd, cif.CIFStreamError:
					terminal = event
				}
			}
			if text != tc.text {
				t.Errorf("text = %q, want %q", text, tc.text)
			}
			if tc.failed {
				err, ok := terminal.(cif.CIFStreamError)
				if !ok || err.Error.Message == "" || (strings.Contains(tc.stream, failure) && err.Error.Type != "server_error") {
					t.Fatalf("want stream error, got %#v", terminal)
				}
			} else if end, ok := terminal.(cif.CIFStreamEnd); !ok || end.StopReason != cif.StopReasonEndTurn {
				t.Fatalf("want ordinary end, got %#v", terminal)
			}
		})
	}
}

func TestExecute_ReturnsAPIErrorDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad upstream", http.StatusBadGateway)
	}))
	defer srv.Close()

	_, err := Execute(context.Background(), srv.URL, nil, &ChatRequest{Model: "gpt-4o"})
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected wrapped API error, got %v", err)
	}
}

func TestMarshalAssistantToolOnlyContentShowsEmptyString(t *testing.T) {
	body, err := Marshal(&ChatRequest{
		Model: "glm-5.1",
		Messages: []Message{
			{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "call_1", Type: "function", Function: FunctionCallSpec{Name: "ls", Arguments: "{}"}}}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, `"content":""`) {
		t.Fatalf("expected content: \"\" in marshaled body: %s", text)
	}
	if strings.Contains(text, `"call_id":"call_1"`) {
		t.Fatalf("did not expect provider-specific call_id in shared marshaled body: %s", text)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func stringPtr(s string) *string { return &s }
