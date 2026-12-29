package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"omnillm/internal/cif"
	"omnillm/internal/database"
	"omnillm/internal/ingestion"
	"omnillm/internal/lib/responsecache"
	"omnillm/internal/providers/copilot"
	"omnillm/internal/serialization"
	"omnillm/internal/testcompat"
)

const (
	copilotMessages  = "/v1/messages"
	copilotResponses = "/responses"
	copilotChat      = "/chat/completions"
)

// Only the token exchange uses the default transport. All subsequent calls
// use the real provider clients against the account URL returned here.
type copilotTokenExchange string

func (api copilotTokenExchange) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path != "/copilot_internal/v2/token" || r.Header.Get("Authorization") != "token synthetic-github" {
		return nil, fmt.Errorf("unexpected token exchange: %s", r.URL.Path)
	}
	body := fmt.Sprintf(`{"token":"synthetic-copilot","expires_at":4102444800,"endpoints":{"api":%q}}`, api)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

type copilotRequest struct {
	header http.Header
	body   []byte
}

func registerCopilotScript(t *testing.T, model string, endpoints []string, wantPath string, status int, replies []string) (string, <-chan copilotRequest) {
	t.Helper()
	catalog := fmt.Sprintf(`{"data":[{"id":%q,"supported_endpoints":%s,"capabilities":{"supports":{"tool_calls":true},"limits":{"max_output_tokens":4096}}}]}`,
		model, mustMarshalJSON(t, endpoints))
	requests := make(chan copilotRequest, len(replies))
	var generations atomic.Int32
	var discovered atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Equal(r.Header.Values("Authorization"), []string{"Bearer synthetic-copilot"}) ||
			r.Header.Get("Copilot-Integration-Id") == "" || r.Header.Get("X-Api-Key") != "" ||
			r.Header.Get("Anthropic-Workspace-Id") != "" || r.Header.Get("X-Private") != "" {
			t.Error("missing Copilot authentication or leaked inbound headers")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/models" {
			discovered.Store(true)
			_, _ = io.WriteString(w, catalog)
			return
		}
		i := int(generations.Add(1)) - 1
		if !discovered.Load() || r.Method != http.MethodPost || r.URL.Path != wantPath || i >= len(replies) {
			t.Errorf("unexpected generation %d: %s %s (want %s after discovery)", i+1, r.Method, r.URL.Path, wantPath)
			http.Error(w, "unexpected generation", http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			t.Errorf("invalid upstream JSON request: %v", err)
		}
		requests <- copilotRequest{r.Header.Clone(), raw}
		if strings.HasPrefix(replies[i], "event:") || strings.HasPrefix(replies[i], "data:") {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, replies[i])
	}))
	t.Cleanup(upstream.Close)
	id := fmt.Sprintf("copilot-wire-%d", stubProviderCounter.Add(1))
	p := copilot.NewGitHubCopilotProvider(id, "")
	p.SetGitHubToken("synthetic-github")
	original := http.DefaultTransport
	http.DefaultTransport = copilotTokenExchange(upstream.URL)
	defer func() { http.DefaultTransport = original }()
	if err := p.RefreshToken(); err != nil || p.GetBaseURL() != upstream.URL {
		t.Fatalf("configure fake Copilot account: %v", err)
	}
	registerProviderAndActivate(t, p)
	// Prefix resolution reads the instance store, not the active registry.
	if err := database.NewProviderInstanceStore().Save(&database.ProviderInstanceRecord{
		InstanceID: id, ProviderID: p.GetID(), Name: id, Activated: true,
	}); err != nil {
		t.Fatalf("seed Copilot instance: %v", err)
	}
	return id, requests
}

func TestChatStreamTerminalOutcomes(t *testing.T) {
	const partial = `data: {"id":"chat_1","model":"compatibility-model","choices":[{"delta":{"content":"partial"}}]}` + "\n\n"
	const failure = `data: {"error":{"message":"generation failed","type":"server_error"}}` + "\n\ndata: [DONE]\n\n"
	const final = `data: {"id":"chat_2","model":"compatibility-model","choices":[{"delta":{"content":"complete-answer"},"finish_reason":"stop"}]}` + "\n\n"
	for _, tc := range []struct {
		name, path, body, failureEvent, successEvent string
	}{
		{"chat", "/v1/chat/completions", `{"model":%q,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, `"error":`, "data: [DONE]"},
		{"messages", "/v1/messages", `{"model":%q,"max_tokens":128,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, "event: error", "event: message_stop"},
		{"responses", "/v1/responses", `{"model":%q,"stream":true,"input":"hi"}`, "event: response.failed", "event: response.completed"},
		{"gemini", "/v1beta/models/%s:streamGenerateContent?alt=sse", geminiPrompt, `"error":`, `"finishReason":"STOP"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, requests := registerCopilotScript(t, testcompat.Model, []string{copilotChat}, copilotChat, http.StatusOK, []string{partial + failure, partial, final})
			srv, cache := newResponseCacheTestServer(t)
			model := id + "/" + testcompat.Model
			path, body := tc.path, tc.body
			if tc.name == "gemini" {
				path = fmt.Sprintf(path, model)
			} else {
				body = fmt.Sprintf(body, model)
			}
			for i, outcome := range []string{"provider error", "premature EOF", "clean EOF after finish"} {
				resp := postJSON(t, srv.URL+path, body, nil)
				wire := readBody(t, resp)
				if resp.StatusCode != http.StatusOK || len(requests) != i+1 || resp.Header.Get(responsecache.BypassHeader) != "miss" {
					t.Fatalf("%s: status=%d, upstream requests=%d, cache=%q: %s", outcome, resp.StatusCode, len(requests), resp.Header.Get(responsecache.BypassHeader), wire)
				}
				if i == 2 {
					if strings.Count(wire, tc.successEvent) != 1 || strings.Contains(wire, tc.failureEvent) || !strings.Contains(wire, "complete-answer") {
						t.Fatalf("%s: missing final content or incorrect terminal event: %s", outcome, wire)
					}
					continue
				}
				if strings.Count(wire, "partial") != 1 || strings.Count(wire, tc.failureEvent) != 1 || strings.Contains(wire, tc.successEvent) {
					t.Fatalf("%s: incorrect partial output or terminal event: %s", outcome, wire)
				}
				if tc.name == "responses" {
					events := parseSSEBody(t, wire)
					last := events[len(events)-1]
					failed, _ := last.Data["response"].(map[string]any)
					if last.Event != "response.failed" || failed["status"] != "failed" || failed["id"] != "chat_1" || failed["model"] != testcompat.Model || failed["error"] == nil || strings.Contains(wire, "event: response.output_item.done") {
						t.Fatalf("incorrect failed response: %s", wire)
					}
				}
				if stats, _ := cache.Stats(t.Context()); stats.Entries != 0 {
					t.Fatalf("%s: cached a partial response", outcome)
				}
			}
			resp := postJSON(t, srv.URL+path, body, nil)
			wire := readBody(t, resp)
			if resp.Header.Get(responsecache.BypassHeader) != "hit" || !strings.Contains(wire, "complete-answer") {
				t.Fatalf("only the completed stream should replay: %s", wire)
			}
		})
	}
}

func TestCopilotNegotiationToolLoops(t *testing.T) {
	scenario := testcompat.AgenticScenario()
	scenario.Prelude = "" // one call and one result item per Responses turn
	for i := range scenario.Exchanges {
		scenario.Exchanges[i].Result = mustMarshalJSON(t, testcompat.StructuredResponsesOutput(i+1))
	}
	fixtures := append(testcompat.ClientCacheFixtures(), testcompat.ClientCacheFixture{
		Name: "structured-function-results", Model: testcompat.Model, Endpoint: "/v1/responses",
		Request: testcompat.StructuredResponsesRequest(scenario, false), Exchanges: scenario.Exchanges,
	})
	for _, fixture := range fixtures {
		paths := []string{copilotMessages, copilotResponses, copilotChat}
		custom := fixture.Exchanges[0].ToolKind == cif.CIFToolKindCustom
		if custom {
			paths = []string{copilotResponses}
		}
		for _, path := range paths {
			endpoints := []string{path}
			if custom {
				endpoints = []string{copilotMessages, copilotChat, copilotResponses}
			}
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s%s/stream=%t", fixture.Name, path, stream), func(t *testing.T) {
					runCopilotToolLoop(t, fixture, path, endpoints, stream)
				})
			}
		}
	}
}

func runCopilotToolLoop(t *testing.T, fixture testcompat.ClientCacheFixture, path string, endpoints []string, stream bool) {
	exchanges := slices.Clone(fixture.Exchanges)
	if len(exchanges) != testcompat.MinimumSequentialToolCalls {
		t.Fatal("incomplete agent fixture")
	}
	var replies []string
	for i := range exchanges {
		if fixture.Endpoint == copilotMessages {
			id := exchanges[i].ID
			exchanges[i].ID = "toolu_" + id
			fixture.Request = bytes.ReplaceAll(fixture.Request, []byte(id), []byte(exchanges[i].ID))
		}
		replies = append(replies, copilotWireReply(t, fixture.Model, path, stream, &exchanges[i]))
	}
	replies = append(replies, copilotWireReply(t, fixture.Model, path, stream, nil))
	id, requests := registerCopilotScript(t, fixture.Model, endpoints, path, http.StatusOK, replies)
	srv := newTestServer(t)
	defer srv.Close()
	for turn := range replies {
		prefix := compatibilityHistoryPrefix(t, fixture.Request, fixture.Endpoint, turn)
		var payload map[string]any
		if err := json.Unmarshal([]byte(prefix), &payload); err != nil {
			t.Fatal(err)
		}
		payload["model"], payload["stream"] = id+"/"+fixture.Model, stream
		switch fixture.Endpoint {
		case "/v1/responses":
			payload["instructions"], payload["max_output_tokens"] = testcompat.SystemPrompt, 256
		case "/v1/chat/completions":
			system := map[string]any{"role": "system", "content": testcompat.SystemPrompt}
			payload["messages"] = append([]any{system}, payload["messages"].([]any)...)
			payload["max_tokens"] = 256
		}
		resp := postJSON(t, srv.URL+fixture.Endpoint, mustMarshalJSON(t, payload), fixture.Headers)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || len(requests) != 1 {
			t.Fatalf("turn %d: status=%d generation requests=%d: %s", turn, resp.StatusCode, len(requests), body)
		}
		assertCopilotWireRequest(t, <-requests, path, fixture, stream, exchanges[:turn])
		var next *testcompat.ToolExchange
		if turn < len(exchanges) {
			next = &exchanges[turn]
		}
		assertCopilotTurn(t, fixture.Endpoint, body, stream, next)
	}
}

// Keep the fake independent of both the Copilot codecs and gateway serializers.
func copilotWireReply(t *testing.T, model, path string, stream bool, call *testcompat.ToolExchange) string {
	t.Helper()
	const usage = `{"input_tokens":21,"output_tokens":13}`
	text := testcompat.FinalAnswer
	event := func(kind, fields string) string {
		return fmt.Sprintf("event: %s\ndata: {\"type\":%q,%s}\n\n", kind, kind, fields)
	}
	switch path {
	case copilotMessages:
		stop := "end_turn"
		block := fmt.Sprintf(`{"type":"text","text":%q}`, text)
		start, delta := `{"type":"text","text":""}`, fmt.Sprintf(`{"type":"text_delta","text":%q}`, text)
		if call != nil {
			stop = "tool_use"
			args := mustMarshalJSON(t, call.Arguments)
			start = fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":{}}`, call.ID, call.Name)
			block = strings.Replace(start, "{}", args, 1)
			delta = fmt.Sprintf(`{"type":"input_json_delta","partial_json":%q}`, args)
		}
		message := fmt.Sprintf(`"id":"msg_1","type":"message","role":"assistant","model":%q`, model)
		if !stream {
			return fmt.Sprintf(`{%s,"content":[%s],"stop_reason":%q,"usage":%s}`, message, block, stop, usage)
		}
		return event("message_start", `"message":{`+message+`,"content":[],"usage":{"input_tokens":21,"output_tokens":0}}`) +
			event("content_block_start", `"index":0,"content_block":`+start) +
			event("content_block_delta", `"index":0,"delta":`+delta) +
			event("content_block_stop", `"index":0`) +
			event("message_delta", fmt.Sprintf(`"delta":{"stop_reason":%q},"usage":{"output_tokens":13}`, stop)) +
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	case copilotResponses:
		item := map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text}}}
		deltaType, delta, field := "response.output_text.delta", text, "content"
		if call != nil {
			item = map[string]any{"type": "function_call", "id": "fc_1", "call_id": call.ID, "name": call.Name}
			deltaType, delta, field = "response.function_call_arguments.delta", mustMarshalJSON(t, call.Arguments), "arguments"
			if call.RawInput != nil {
				item["type"], item["namespace"] = "custom_tool_call", call.Namespace
				deltaType, delta, field = "response.custom_tool_call_input.delta", *call.RawInput, "input"
			}
			item[field] = delta
		}
		done := mustMarshalJSON(t, item)
		base := fmt.Sprintf(`"id":"resp_1","model":%q`, model)
		response := fmt.Sprintf(`{%s,"status":"completed","output":[%s],"usage":%s}`, base, done, usage)
		if !stream {
			return response
		}
		delete(item, field)
		return event("response.created", `"response":{`+base+`}`) +
			event("response.output_item.added", `"output_index":0,"item":`+mustMarshalJSON(t, item)) +
			event(deltaType, fmt.Sprintf(`"output_index":0,"content_index":0,"item_id":%q,"delta":%q`, item["id"], delta)) +
			event("response.output_item.done", `"output_index":0,"item":`+done) +
			event("response.completed", `"response":`+response)
	default:
		base := fmt.Sprintf(`"id":"chat_1","model":%q`, model)
		message, stop := fmt.Sprintf(`{"role":"assistant","content":%q}`, text), "stop"
		if call != nil {
			stop = "tool_calls"
			message = fmt.Sprintf(`{"role":"assistant","tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]}`,
				call.ID, call.Name, mustMarshalJSON(t, call.Arguments))
		}
		const counts = `"usage":{"prompt_tokens":21,"completion_tokens":13}`
		if !stream {
			return fmt.Sprintf(`{%s,"choices":[{"message":%s,"finish_reason":%q}],%s}`, base, message, stop, counts)
		}
		return fmt.Sprintf(`data: {%s,"choices":[{"delta":%s}]}`, base, message) + "\n\n" +
			fmt.Sprintf(`data: {%s,"choices":[{"delta":{},"finish_reason":%q}],%s}`, base, stop, counts) + "\n\ndata: [DONE]\n\n"
	}
}

func assertCopilotTurn(t *testing.T, endpoint, body string, stream bool, next *testcompat.ToolExchange) {
	t.Helper()
	stop, finish := "end_turn", "stop"
	if next != nil {
		stop, finish = "tool_use", "tool_calls"
	}
	if stream {
		terminal := map[string]string{copilotMessages: "event: message_stop", "/v1/responses": "event: response.completed", "/v1/chat/completions": "data: [DONE]"}[endpoint]
		if strings.Count(body, terminal) != 1 || strings.Contains(body, `"error":`) {
			t.Fatalf("expected one successful terminal event: %s", body)
		}
		if endpoint == "/v1/responses" {
			events := parseSSEBody(t, body)
			if len(events) == 0 || events[len(events)-1].Event != "response.completed" {
				t.Fatalf("missing Responses completion: %s", body)
			}
			delta, want := "response.output_text.delta", testcompat.FinalAnswer
			if next != nil {
				delta, want = "response.function_call_arguments.delta", mustMarshalJSON(t, next.Arguments)
				if next.RawInput != nil {
					delta, want = "response.custom_tool_call_input.delta", *next.RawInput
				}
			}
			var got string
			for _, ev := range events {
				if ev.Event == delta {
					piece, _ := ev.Data["delta"].(string)
					got += piece
				}
			}
			if got != want {
				t.Fatalf("incorrect %s: %s", delta, body)
			}
			body = mustMarshalJSON(t, events[len(events)-1].Data["response"])
		} else {
			assertCopilotDeltas(t, endpoint, body, stop, finish, next)
			return
		}
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	usage, _ := payload["usage"].(map[string]any)
	if endpoint == "/v1/chat/completions" {
		if !containsJSONValue(payload["choices"], finish) || usage["prompt_tokens"] != 21.0 || usage["completion_tokens"] != 13.0 {
			t.Fatalf("incorrect Chat finish or usage: %s", body)
		}
	} else if usage["input_tokens"] != 21.0 || usage["output_tokens"] != 13.0 ||
		(endpoint == copilotMessages && payload["stop_reason"] != stop) || (endpoint == "/v1/responses" && payload["status"] != "completed") {
		t.Fatalf("incorrect stop or usage: %s", body)
	}
	if next == nil {
		assertEndpointResponseText(t, endpoint, body, testcompat.FinalAnswer)
		assertNoCompatibilityToolCall(t, endpoint, body)
		return
	}
	assertToolResponseID(t, endpoint, body, next.ID)
	if !containsJSONValue(payload, next.Name) {
		t.Fatalf("tool name changed: %s", body)
	}
	if next.RawInput != nil {
		if !containsJSONValue(payload, *next.RawInput) || !containsJSONValue(payload, "custom_tool_call") ||
			(next.Namespace != "" && !containsJSONValue(payload, next.Namespace)) {
			t.Fatalf("custom tool kind, namespace or raw input changed: %s", body)
		}
	} else if args := mustMarshalJSON(t, next.Arguments); !containsJSONValue(payload, args) && !strings.Contains(body, `"input":`+args) {
		t.Fatalf("tool name, kind or arguments changed: %s", body)
	}
}

func assertCopilotDeltas(t *testing.T, endpoint, body, stop, finish string, next *testcompat.ToolExchange) {
	t.Helper()
	var text, id, name, args string
	if endpoint == copilotMessages {
		if strings.Count(body, `"stop_reason":"`+stop+`"`) != 1 || !strings.Contains(body, `"output_tokens":13`) {
			t.Fatalf("incorrect Messages stop or usage: %s", body)
		}
		for _, ev := range parseSSEBody(t, body) {
			if block, ok := ev.Data["content_block"].(map[string]any); ok && block["type"] == "tool_use" {
				id += fmt.Sprint(block["id"])
				name += fmt.Sprint(block["name"])
			}
			if delta, ok := ev.Data["delta"].(map[string]any); ok {
				if partial, ok := delta["partial_json"].(string); ok {
					args += partial
				}
				if piece, ok := delta["text"].(string); ok {
					text += piece
				}
			}
		}
	} else {
		if strings.Count(body, `"finish_reason":"`+finish+`"`) != 1 || !strings.HasSuffix(strings.TrimSpace(body), "data: [DONE]") {
			t.Fatalf("incorrect Chat finish: %s", body)
		}
		for line := range strings.SplitSeq(body, "\n") {
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok || data == "[DONE]" {
				continue
			}
			var chunk serialization.OpenAIResponse
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				t.Fatal(err)
			}
			for _, choice := range chunk.Choices {
				if choice.Delta == nil {
					t.Fatalf("missing Chat delta: %s", line)
				}
				if choice.Delta.Content != nil {
					text += *choice.Delta.Content
				}
				for _, tool := range choice.Delta.ToolCalls {
					id += tool.ID
					if tool.Function != nil {
						name += tool.Function.Name
						args += tool.Function.Arguments
					}
				}
			}
		}
	}
	if next == nil {
		if text != testcompat.FinalAnswer || id+name+args != "" {
			t.Fatalf("unexpected terminal continuation: %s", body)
		}
	} else if id != next.ID || name != next.Name || args != mustMarshalJSON(t, next.Arguments) {
		t.Fatalf("incorrect streamed tool call: %s", body)
	}
}

func assertCopilotWireRequest(t *testing.T, r copilotRequest, path string, fixture testcompat.ClientCacheFixture, stream bool, history []testcompat.ToolExchange) {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(r.body, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["max_completion_tokens"] != nil || (path != copilotResponses && raw["max_output_tokens"] != nil) {
		t.Fatalf("unexpected limit field for %s: %s", path, r.body)
	}
	parse := ingestion.ParseOpenAIChatCompletions
	switch path {
	case copilotMessages:
		parse = ingestion.ParseAnthropicMessages
		if r.header.Get("Anthropic-Version") == "" || raw["instructions"] != nil || raw["input"] != nil {
			t.Fatal("invalid Messages headers or payload")
		}
	case copilotResponses:
		parse = ingestion.ParseResponsesPayload
		if raw["messages"] != nil || raw["system"] != nil || raw["max_tokens"] != nil {
			t.Fatal("unexpected Messages or Chat fields in Responses")
		}
	case copilotChat:
		if raw["instructions"] != nil || raw["input"] != nil || raw["system"] != nil {
			t.Fatal("unexpected Messages or Responses fields in Chat")
		}
	}
	if path != copilotMessages && (r.header.Get("Anthropic-Version") != "" || r.header.Get("Anthropic-Beta") != "") {
		t.Fatal("Messages headers leaked into another protocol")
	}
	req, err := parse(r.body)
	if err != nil || req.Model != fixture.Model || req.Stream != stream || req.MaxTokens == nil || *req.MaxTokens != 256 ||
		cif.PlainSystemText(req.System) != testcompat.SystemPrompt || len(req.Tools) != 1 || req.Tools[0].Name != fixture.Exchanges[0].Name ||
		req.Tools[0].ToolKind != fixture.Exchanges[0].ToolKind {
		t.Fatalf("invalid %s generation: %v: %s", path, err, r.body)
	}
	if fixture.Endpoint == "/v1/chat/completions" {
		properties, _ := req.Tools[0].ParametersSchema["properties"].(map[string]any)
		for key := range fixture.Exchanges[0].Arguments {
			if _, ok := properties[key]; !ok {
				t.Fatalf("%s lost tool parameter %q on %s", fixture.Name, key, path)
			}
		}
	}
	if fixture.Name == "structured-function-results" && path == copilotMessages {
		history = slices.Clone(history)
		for i := range history {
			history[i].Result = fmt.Sprintf("result-%d", i+1)
		}
	}
	assertCompatibilityExchanges(t, req.Messages, history)
	if fixture.Name == "structured-function-results" && path == copilotResponses {
		for i, exchange := range history {
			got := compatibilityResultForCall(t, req.Messages, exchange.ID)
			if !reflect.DeepEqual(got.RawOutput, testcompat.StructuredResponsesOutput(i+1)) {
				t.Fatalf("%s lost structured output", exchange.ID)
			}
		}
	}
}

type copilotCacheProbe struct {
	*memoryResponseCacheStore
	reads atomic.Int32
}

func (s *copilotCacheProbe) Get(ctx context.Context, key string) (*responsecache.Record, error) {
	s.reads.Add(1)
	return s.memoryResponseCacheStore.Get(ctx, key)
}

func TestCopilotNegotiationNativeMessages(t *testing.T) {
	const raw = `{
  "model": "compatibility-model", "max_tokens": 64,
  "system": [{"type":"text","text":"guide"}],
  "messages": [{"role":"user","content":[{"type":"text","text":"first"},{"type":"text","text":"second"}]}],
  "top_k": 7, "output_config": {"effort":"high"}
}`
	for _, path := range []string{copilotMessages, copilotResponses, copilotChat} {
		t.Run(strings.TrimPrefix(path, "/"), func(t *testing.T) {
			reply := copilotWireReply(t, testcompat.Model, path, false, nil)
			id, requests := registerCopilotScript(t, testcompat.Model, []string{path}, path, http.StatusOK, []string{reply, reply, reply})
			if path == copilotMessages {
				enableResponseCacheForTest(t)
				cache := &copilotCacheProbe{memoryResponseCacheStore: newMemoryResponseCacheStore()}
				t.Cleanup(responsecache.ConfigureStore(cache))
				defer func() {
					stats, _ := cache.Stats(t.Context())
					if cache.reads.Load() != 0 || stats.Entries != 0 {
						t.Errorf("uncacheable native requests caused %d lookups and %d entries", cache.reads.Load(), stats.Entries)
					}
				}()
			}
			srv := newTestServer(t)
			defer srv.Close()
			pinned := strings.Replace(raw, testcompat.Model, id+"/"+testcompat.Model, 1)
			pinned = strings.Replace(pinned, `"text":"guide"`, `"text":"guide","cache_control":{"type":"ephemeral"}`, 1)
			headerOnly := `{"model":"compatibility-model","max_tokens":64,"messages":[{"role":"user","content":"hello"}]}`
			for i, body := range []string{raw, pinned, headerOnly} {
				req := newAuthenticatedRequest(t, http.MethodPost, srv.URL+copilotMessages, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Api-Key", "inbound-only")
				req.Header.Set("Anthropic-Workspace-Id", "private-workspace")
				req.Header.Set("X-Private", "not-for-upstream")
				if i != 0 {
					req.Header.Set("Anthropic-Version", "2023-01-01")
					req.Header.Add("Anthropic-Beta", "feature-a")
					req.Header.Add("Anthropic-Beta", "feature-b,feature-c")
				}
				resp, err := srv.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				result := readBody(t, resp)
				if resp.StatusCode != http.StatusOK || len(requests) != 1 {
					t.Fatalf("request %d: status=%d generation requests=%d: %s", i, resp.StatusCode, len(requests), result)
				}
				got := <-requests
				version, beta := got.header.Get("Anthropic-Version"), got.header.Values("Anthropic-Beta")
				if path != copilotMessages {
					if version != "" || len(beta) != 0 || bytes.Contains(got.body, []byte(`"output_config"`)) || bytes.Contains(got.body, []byte(`"top_k"`)) {
						t.Fatal("native Messages options leaked to another protocol")
					}
					continue
				}
				if i == 0 && (version != "2023-06-01" || len(beta) != 0) {
					t.Errorf("incorrect Messages defaults: version=%q beta=%q", version, beta)
				}
				if i != 0 && (version != "2023-01-01" || !slices.Equal(beta, req.Header.Values("Anthropic-Beta"))) {
					t.Errorf("protocol headers changed: version=%q beta=%q", version, beta)
				}
				if body == pinned {
					var want, actual any
					if json.Unmarshal([]byte(raw), &want) != nil || json.Unmarshal(got.body, &actual) != nil || !reflect.DeepEqual(want, actual) {
						t.Fatalf("expected only model resolution and cache policy adjustments: %s", got.body)
					}
				} else if string(got.body) != body {
					t.Fatalf("unchanged Messages body was rewritten: %s", got.body)
				}
			}
			invalid := strings.Replace(raw, `"top_k": 7`, `"cache_control":{"type":"invalid"}`, 1)
			resp := postJSON(t, srv.URL+copilotMessages, invalid, nil)
			_ = readBody(t, resp)
			if resp.StatusCode != http.StatusBadRequest || len(requests) != 0 {
				t.Fatal("native forwarding bypassed gateway validation")
			}
		})
	}
}

func TestCopilotThinkingStream(t *testing.T) {
	const thinking = `event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"test-signature"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

`
	reply := copilotWireReply(t, testcompat.Model, copilotMessages, true, nil)
	reply = strings.ReplaceAll(reply, `"index":0`, `"index":1`)
	reply = strings.Replace(reply, "event: content_block_start", thinking+"event: content_block_start", 1)
	id, _ := registerCopilotScript(t, testcompat.Model, []string{copilotMessages}, copilotMessages, http.StatusOK, []string{reply})
	srv := newTestServer(t)
	defer srv.Close()
	body := fmt.Sprintf(`{"model":%q,"max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, id+"/"+testcompat.Model)
	resp := postJSON(t, srv.URL+copilotMessages, body, map[string]string{"anthropic-beta": "interleaved-thinking-2025-05-14"})
	result := readBody(t, resp)
	if resp.StatusCode != 200 || strings.Count(result, "test-signature") != 1 || !strings.Contains(result, "signature_delta") || strings.Index(result, "test-signature") > strings.Index(result, "event: content_block_stop") || !strings.Contains(result, testcompat.FinalAnswer) {
		t.Fatalf("invalid signed stream: %s", result)
	}
}

func TestCopilotThinkingReplay(t *testing.T) {
	const raw = `{"model":"compatibility-model","max_tokens":64,"messages":[
	{"role":"user","content":"read"},
	{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":""},{"type":"thinking","thinking":"","signature":"signed"},{"type":"tool_use","id":"t1","name":"read","input":{"type":"thinking","thinking":"","n":9007199254740993}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}]}`
	reply := copilotWireReply(t, testcompat.Model, copilotMessages, false, nil)
	id, requests := registerCopilotScript(t, testcompat.Model, []string{copilotMessages}, copilotMessages, http.StatusOK, []string{reply, reply})
	srv := newTestServer(t)
	defer srv.Close()
	for _, model := range []string{testcompat.Model, id + "/" + testcompat.Model} {
		resp := postJSON(t, srv.URL+copilotMessages, strings.Replace(raw, testcompat.Model, model, 1), nil)
		result := readBody(t, resp)
		if resp.StatusCode != 200 || len(requests) != 1 {
			t.Fatalf("status %d: %s", resp.StatusCode, result)
		}
		got := <-requests
		want := strings.Replace(raw, `{"type":"thinking","thinking":"","signature":""},`, "", 1)
		var actual, expected any
		for _, v := range []struct {
			data []byte
			dest *any
		}{{got.body, &actual}, {[]byte(want), &expected}} {
			d := json.NewDecoder(bytes.NewReader(v.data))
			d.UseNumber()
			if err := d.Decode(v.dest); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("unexpected forwarded body %s", got.body)
		}
	}
}

func TestCopilotMessagesValidationFailure(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			reply := `{"type":"error","error":{"type":"invalid_request_error","message":"private detail"}}`
			id, requests := registerCopilotScript(t, testcompat.Model, []string{copilotMessages}, copilotMessages, 400, []string{reply})
			srv := newTestServer(t)
			defer srv.Close()
			body := fmt.Sprintf(`{"model":%q,"max_tokens":64,"stream":%t,"messages":[{"role":"user","content":"hello"}]}`, id+"/"+testcompat.Model, stream)
			resp := postJSON(t, srv.URL+copilotMessages, body, nil)
			result := readBody(t, resp)
			if resp.StatusCode != 400 || len(requests) != 1 || !strings.Contains(result, `"type":"invalid_request_error"`) || strings.Contains(result, "private detail") {
				t.Fatalf("got %d: %s", resp.StatusCode, result)
			}
		})
	}
}

func TestCopilotNegotiationRejectedStreamIsNotReplayed(t *testing.T) {
	paths := []string{copilotChat, copilotResponses, copilotMessages}
	replies := []string{`{"error":{"code":"unsupported_api_for_model","message":"protocol rejected"}}`}
	id, requests := registerCopilotScript(t, testcompat.Model, paths, copilotMessages, http.StatusBadRequest, replies)
	srv := newTestServer(t)
	defer srv.Close()

	body := fmt.Sprintf(`{"model":%q,"input":"continue","stream":true}`, id+"/"+testcompat.Model)
	resp := postJSON(t, srv.URL+"/v1/responses", body, nil)
	result := readBody(t, resp)
	if resp.StatusCode != http.StatusBadGateway || len(requests) != 1 {
		t.Fatalf("expected one rejected attempt: status=%d requests=%d: %s", resp.StatusCode, len(requests), result)
	}
	var sent struct {
		Stream bool `json:"stream"`
		Limit  int  `json:"max_tokens"`
	}
	if err := json.Unmarshal((<-requests).body, &sent); err != nil || !sent.Stream || sent.Limit != 4096 {
		t.Fatalf("expected streaming Messages with the advertised limit: %+v (%v)", sent, err)
	}
}
