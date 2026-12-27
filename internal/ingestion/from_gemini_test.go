package ingestion

import (
	"testing"

	"omnillm/internal/cif"
)

func TestGeminiHistory(t *testing.T) {
	body := []byte(`{
		"systemInstruction":{"parts":[{"text":"one"},{"text":"two"}]},
		"generationConfig":{"temperature":0,"maxOutputTokens":128,"stopSequences":["end"]},
		"tools":[{"functionDeclarations":[
			{"name":"read","parameters":{"type":"OBJECT","properties":{"type":{"type":"STRING","enum":["UPPER"]}}}},
			{"name":"list","parametersJsonSchema":{"type":"object","required":["dir"]}}]}],
		"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["read"]}},
		"contents":[
			{"role":"user","parts":[{"text":"hi"},{"inlineData":{"mimeType":"image/png","data":"aGk="}}]},
			{"role":"model","parts":[{"functionCall":{"name":"read","args":{"index":1}}},{"functionCall":{"name":"read","args":{"index":2}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"read","response":{"output":{"n":9007199254740993}}}},{"functionResponse":{"name":"read","response":{"error":"missing"}}}]},
			{"role":"model","parts":[{"functionCall":{"id":"a","name":"list"}},{"functionCall":{"id":"b","name":"list"}}]},
			{"role":"user","parts":[{"functionResponse":{"id":"b","name":"list","response":{}}},{"functionResponse":{"id":"a","name":"list","response":{}}}]}
		]}`)
	req, err := ParseGemini(body, "org/opaque", true)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Stream || req.Model != "org/opaque" || req.MaxTokens == nil || *req.MaxTokens != 128 ||
		req.Temperature == nil || *req.Temperature != 0 || req.TopP != nil || len(req.Stop) != 1 || req.Stop[0] != "end" ||
		cif.PlainSystemText(req.System) != "one\n\ntwo" || len(req.Messages) != 5 ||
		req.Messages[0].(cif.CIFUserMessage).Content[1].GetType() != "image" {
		t.Fatalf("wrong request: %+v", req)
	}
	schema := req.Tools[0].ParametersSchema
	prop := schema["properties"].(map[string]any)["type"].(map[string]any)
	if schema["type"] != "object" || prop["type"] != "string" || prop["enum"].([]any)[0] != "UPPER" || req.Tools[1].ParametersSchema["required"] == nil || req.ToolChoice.(map[string]any)["functionName"] != "read" {
		t.Fatal("tool schema or choice lost")
	}
	calls := req.Messages[1].(cif.CIFAssistantMessage).Content
	results := req.Messages[2].(cif.CIFUserMessage).Content
	first, second := results[0].(cif.CIFToolResultPart), results[1].(cif.CIFToolResultPart)
	if first.ToolCallID == "" || first.ToolCallID == second.ToolCallID ||
		first.ToolCallID != calls[0].(cif.CIFToolCallPart).ToolCallID || second.ToolCallID != calls[1].(cif.CIFToolCallPart).ToolCallID ||
		first.Content != `{"output":{"n":9007199254740993}}` || first.RawOutput == nil || second.IsError == nil || !*second.IsError {
		t.Fatalf("bad results: %+v", results)
	}
	reversed := req.Messages[4].(cif.CIFUserMessage).Content
	if reversed[0].(cif.CIFToolResultPart).ToolCallID != "b" || reversed[1].(cif.CIFToolResultPart).ToolCallID != "a" {
		t.Fatal("explicit ids lost")
	}
}

func TestGeminiRejectsInvalidParts(t *testing.T) {
	for _, body := range []string{
		`{"contents":[{"parts":[{"functionResponse":{"name":"read","response":{}}}]}]}`,
		`{"contents":[{"role":"model","parts":[{"functionCall":{"id":"a","name":"read"}}]},{"parts":[{"functionResponse":{"id":"b","name":"read","response":{}}}]}]}`,
		`{"contents":[{"parts":[{"fileData":{"fileUri":"https://example.invalid"}}]}]}`,
		`{"contents":[{"parts":[{"text":"hi","functionCall":{"name":"read"}}]}]}`,
		`{"contents":[{"parts":[{"text":"hi"}]}]}{}`,
	} {
		if _, err := ParseGemini([]byte(body), "m", false); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
