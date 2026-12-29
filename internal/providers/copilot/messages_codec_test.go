package copilot

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"omnillm/internal/cif"
	"omnillm/internal/ingestion"
	"omnillm/internal/lib/responsecache"
)

func TestMessagesCodecToolHistory(t *testing.T) {
	req, err := ingestion.ParseResponsesPayload(json.RawMessage(`{
		"model":"example/opaque","instructions":"First","stream":true,"temperature":0,
		"tools":[{"type":"function","name":"read","description":"Read","parameters":{"type":"object"}}],
		"input":[
			{"role":"developer","content":"Second"},
			{"role":"user","content":"Go"},
			{"role":"assistant","content":"Checking"},
			{"type":"function_call","name":"read","call_id":"one","arguments":"{\"file\":\"a\"}"},
			{"type":"function_call","name":"read","call_id":"two","arguments":"{}"},
			{"type":"function_call_output","call_id":"one","output":[
				{"type":"input_text","text":"a"},{"type":"input_image","image_url":"data:image/png;base64,YQ=="}]},
			{"type":"function_call_output","call_id":"two","output":[{"type":"input_file","file_id":"f"}]}
		]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.ToolChoice = map[string]any{"type": "function", "functionName": "read"}
	req.Stop = []string{"halt"}
	if _, err := buildMessagesPayload(req, 0); err == nil {
		t.Fatal("missing both max_tokens and advertised output limit")
	}
	payload, err := buildMessagesPayload(req, 512)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
		"model":"example/opaque","max_tokens":512,"stream":true,"temperature":0,"stop_sequences":["halt"],
		"system":[{"type":"text","text":"First"},{"type":"text","text":"Second"}],
		"tools":[{"name":"read","description":"Read","input_schema":{"type":"object"}}],
		"tool_choice":{"type":"tool","name":"read"},
		"messages":[
			{"role":"user","content":[{"type":"text","text":"Go"}]},
			{"role":"assistant","content":[
				{"type":"text","text":"Checking"},
				{"type":"tool_use","id":"one","name":"read","input":{"file":"a"}},
				{"type":"tool_use","id":"two","name":"read","input":{}}]},
			{"role":"user","content":[
				{"type":"tool_result","tool_use_id":"one","content":[{"type":"text","text":"a"},
					{"type":"image","source":{"type":"base64","media_type":"image/png","data":"YQ=="}}]},
				{"type":"tool_result","tool_use_id":"two","content":"[{\"file_id\":\"f\",\"type\":\"input_file\"}]"}]}
		]}`
	var actual, expected any
	if json.Unmarshal(payload, &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("unexpected Messages request: %s", payload)
	}
	if req.MaxTokens != nil || len(req.System) != 1 {
		t.Fatal("translation mutated the original request")
	}
	req.MaxTokens = new(37)
	req.ToolChoice = "required"
	payload, err = buildMessagesPayload(req, 512)
	if err != nil || !strings.Contains(string(payload), `"max_tokens":37`) || !strings.Contains(string(payload), `"tool_choice":{"type":"any"}`) {
		t.Fatalf("explicit limit and tool choice: %s, %v", payload, err)
	}
}

func TestMessagesCodecResponse(t *testing.T) {
	resp, err := parseMessagesResponse(strings.NewReader(`{
		"type":"message","id":"m","model":"returned","stop_reason":"end_turn",
		"content":[{"type":"thinking","thinking":"check","signature":"sig"},{"type":"text","text":"Running"},
			{"type":"tool_use","id":"c","name":"read","input":{"key":"v"}}],
		"usage":{"input_tokens":2,"cache_read_input_tokens":4,"cache_creation_input_tokens":6,
			"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":5},"output_tokens":8}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &cif.CanonicalResponse{
		ID: "m", Model: "returned", StopReason: cif.StopReasonToolUse,
		Content: []cif.CIFContentPart{
			cif.CIFThinkingPart{Type: "thinking", Thinking: "check", Signature: new("sig")},
			cif.CIFTextPart{Type: "text", Text: "Running"},
			cif.CIFToolCallPart{Type: "tool_call", ToolCallID: "c", ToolName: "read", ToolArguments: map[string]any{"key": "v"}},
		},
		Usage: &cif.CIFUsage{InputTokens: 12, OutputTokens: 8, UncachedInputTokens: new(2), CacheReadInputTokens: new(4),
			CacheWriteInputTokens: new(6), CacheWrite5mInputTokens: new(1), CacheWrite1hInputTokens: new(5)},
	}
	if !reflect.DeepEqual(resp, want) {
		t.Fatalf("unexpected response: %#v, usage: %+v", resp, resp.Usage)
	}
	if _, err := parseMessagesResponse(strings.NewReader(`{"type":"error","error":{"type":"api_error","message":"failed"}}`)); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("upstream error = %v", err)
	}
}

func TestMessagesCodecStopSequenceAndCumulativeUsage(t *testing.T) {
	body := `data: {"type":"message_start","message":{"usage":{"input_tokens":4,"cache_read_input_tokens":5,"output_tokens":1}}}

data: {"type":"message_delta","delta":{"stop_reason":"stop_sequence","stop_sequence":"halt"},"usage":{"output_tokens":3}}

data: {"type":"message_stop"}

`
	events := streamMessages(t.Context(), io.NopCloser(strings.NewReader(body)))
	if _, ok := (<-events).(cif.CIFStreamStart); !ok {
		t.Fatal("missing start")
	}
	end, ok := (<-events).(cif.CIFStreamEnd)
	if !ok || end.StopReason != cif.StopReasonStopSequence || end.StopSequence == nil || *end.StopSequence != "halt" ||
		end.Usage == nil || end.Usage.InputTokens != 9 || end.Usage.OutputTokens != 3 || end.Usage.CacheWriteInputTokens != nil {
		t.Fatalf("unexpected stream end: %+v, usage: %+v", end, end.Usage)
	}
}

func TestMessagesCodecStream(t *testing.T) {
	body := `event: message_start
data: {"type":"message_start","message":{"id":"m","model":"actual","usage":{"input_tokens":4,"output_tokens":1}}}

event: ping
data: {"type":"ping"}

data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":"A"}}

data: {"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"B"}}

data: {"type":"content_block_stop","index":2}

data: {"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"a","name":"read","input":{}}}

data: {"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"x\":"}}

data: {"type":"content_block_start","index":7,"content_block":{"type":"tool_use","id":"b","name":"write","input":{"y":2}}}

data: {"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"1}"}}

data: {"type":"content_block_stop","index":7}

data: {"type":"content_block_stop","index":3}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},
data: "usage":{"output_tokens":9}}

data: {"type":"message_stop"}

data: {"type":"message_stop"}

`
	acc := responsecache.NewStreamAccumulator()
	var stops []int
	var ends int
	args := map[int]string{}
	for event := range streamMessages(t.Context(), io.NopCloser(strings.NewReader(body))) {
		acc.Observe(event)
		switch e := event.(type) {
		case cif.CIFContentDelta:
			if d, ok := e.Delta.(cif.ToolArgumentsDelta); ok {
				args[e.Index] += d.PartialJSON
			}
		case cif.CIFContentBlockStop:
			stops = append(stops, e.Index)
		case cif.CIFStreamEnd:
			ends++
		case cif.CIFStreamError:
			t.Fatal(e.Error)
		}
	}
	got := acc.Response()
	if got == nil || got.ID != "m" || got.Model != "actual" || got.StopReason != cif.StopReasonToolUse || ends != 1 ||
		len(got.Content) != 3 || got.Content[0].(cif.CIFTextPart).Text != "AB" ||
		got.Content[1].(cif.CIFToolCallPart).ToolCallID != "a" || got.Content[2].(cif.CIFToolCallPart).ToolCallID != "b" ||
		!reflect.DeepEqual(stops, []int{2, 7, 3}) || args[3] != `{"x":1}` || args[7] != `{"y":2}` {
		t.Fatalf("response = %#v, stops = %v, arguments = %v, ends = %d", got, stops, args, ends)
	}
	if got.Usage == nil || got.Usage.InputTokens != 4 || got.Usage.OutputTokens != 9 || got.Usage.CacheReadInputTokens != nil {
		t.Fatalf("stream usage = %+v", got.Usage)
	}
}

func TestMessagesCodecStreamFailures(t *testing.T) {
	for _, input := range []string{
		"data: {bad}\n\n",
		`data: {"type":"message_start","message":{"id":"m"}}` + "\n\n",
		`data: {"type":"error","error":{"type":"overloaded_error","message":"busy"}}` + "\n\ndata: {\"type\":\"message_stop\"}\n\n",
	} {
		var failures int
		for event := range streamMessages(t.Context(), io.NopCloser(strings.NewReader(input))) {
			switch e := event.(type) {
			case cif.CIFStreamEnd:
				t.Fatal("failed stream emitted successful end")
			case cif.CIFStreamError:
				if strings.Contains(input, "busy") && (e.Error.Type != "overloaded_error" || e.Error.Message != "busy") {
					t.Fatalf("lost upstream error: %+v", e)
				}
				failures++
			}
		}
		if failures != 1 {
			t.Fatalf("got %d failures for %q", failures, input)
		}
	}
}

func TestMessagesCodecCancelClosesBlockedBody(t *testing.T) {
	body, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := streamMessages(ctx, body)
	if _, err := io.WriteString(writer, "data: {\"type\":\"message_start\",\"message\":{}}\n\n"); err != nil {
		t.Fatal(err)
	}
	if _, ok := (<-events).(cif.CIFStreamStart); !ok {
		t.Fatal("missing start")
	}
	cancel()
	select {
	case event := <-events:
		if e, ok := event.(cif.CIFStreamError); !ok || !strings.Contains(e.Error.Message, context.Canceled.Error()) {
			t.Fatalf("cancellation = %#v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream still blocked on body read")
	}
	if _, ok := <-events; ok {
		t.Fatal("extra event after cancellation")
	}
	if _, err := writer.Write([]byte("after cancel")); err != io.ErrClosedPipe {
		t.Fatalf("body not closed: %v", err)
	}
}

func TestMessagesCodecAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	body := `data: {"type":"message_start","message":{}}

data: {"type":"message_stop"}

`
	events := streamMessages(ctx, io.NopCloser(strings.NewReader(body)))
	if e, ok := (<-events).(cif.CIFStreamError); !ok || e.Error.Message != context.Canceled.Error() {
		t.Fatalf("expected immediate cancellation, got %#v", e)
	}
}
