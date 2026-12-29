package shared

import (
	"reflect"
	"testing"

	"omnillm/internal/cif"
	"omnillm/internal/providers/shared/gemini"
)

func TestGeminiNativeFunctionResult(t *testing.T) {
	object := map[string]any{"error": map[string]any{"message": "missing"}}
	messages := []cif.CIFMessage{cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{
		cif.CIFToolResultPart{ToolCallID: "call_1", ToolName: "read", RawOutput: object, Content: `{"error":{"message":"missing"}}`},
	}}}
	for _, contents := range [][]map[string]any{CIFMessagesToGemini(messages), gemini.CIFMessagesToGemini(messages)} {
		result := contents[0]["parts"].([]map[string]any)[0]["functionResponse"].(map[string]any)
		if result["id"] != "call_1" || !reflect.DeepEqual(result["response"], object) {
			t.Fatalf("lost native result: %v", result)
		}
	}
}

func TestCIFMessagesToGeminiUsesStructuredOutputFallbackText(t *testing.T) {
	const fallback = `[{"type":"input_text","text":"Structured"}]`
	contents := CIFMessagesToGemini([]cif.CIFMessage{
		cif.CIFUserMessage{Role: "user", Content: []cif.CIFContentPart{
			cif.CIFToolResultPart{
				Type:       "tool_result",
				ToolCallID: "call_structured",
				ToolName:   "Read",
				Content:    fallback,
				RawOutput:  []interface{}{map[string]interface{}{"type": "input_text", "text": "Structured"}},
			},
		}},
	})
	if len(contents) != 1 {
		t.Fatalf("contents = %#v", contents)
	}
	parts := contents[0]["parts"].([]map[string]interface{})
	response := parts[0]["functionResponse"].(map[string]interface{})["response"].(map[string]interface{})
	if response["output"] != fallback {
		t.Fatalf("Gemini output = %#v", response["output"])
	}
}
