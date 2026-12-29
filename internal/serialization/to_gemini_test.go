package serialization

import (
	"strings"
	"testing"

	"omnillm/internal/cif"
)

func TestGeminiInterleavedCalls(t *testing.T) {
	var state GeminiStream
	var output strings.Builder
	for _, event := range []cif.CIFStreamEvent{
		cif.CIFContentDelta{Index: 2, ContentBlock: cif.CIFToolCallPart{ToolCallID: "a", ToolName: "first"}, Delta: cif.ToolArgumentsDelta{PartialJSON: `{"a":`}},
		cif.CIFContentDelta{Index: 0, ContentBlock: cif.CIFToolCallPart{ToolCallID: "b", ToolName: "second"}, Delta: cif.ToolArgumentsDelta{PartialJSON: `{"b":2}`}},
		cif.CIFContentBlockStop{Index: 0},
		cif.CIFContentDelta{Index: 2, Delta: cif.ToolArgumentsDelta{PartialJSON: `1}`}},
		cif.CIFStreamEnd{StopReason: cif.StopReasonToolUse, Usage: &cif.CIFUsage{InputTokens: 11, OutputTokens: 7}},
	} {
		data, err := state.Convert(event)
		if err != nil {
			t.Fatal(err)
		}
		output.Write(data)
	}
	got := output.String()
	for _, want := range []string{`"args":{"a":1}`, `"args":{"b":2}`, `"finishReason":"STOP"`, `"totalTokenCount":18`} {
		if strings.Count(got, want) != 1 {
			t.Errorf("want %s in %s", want, got)
		}
	}
	if strings.Index(got, "first") > strings.Index(got, "second") || strings.Count(got, "functionCall") != 2 {
		t.Errorf("out of order: %s", got)
	}
}

func TestGeminiIncompleteArguments(t *testing.T) {
	var state GeminiStream
	if _, err := state.Convert(cif.CIFContentDelta{ContentBlock: cif.CIFToolCallPart{ToolName: "read"}, Delta: cif.ToolArgumentsDelta{PartialJSON: `{"path":`}}); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Convert(cif.CIFStreamEnd{StopReason: cif.StopReasonToolUse}); err == nil {
		t.Fatal("incomplete call emitted")
	}
}
