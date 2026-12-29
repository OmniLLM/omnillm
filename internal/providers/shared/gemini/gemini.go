package gemini

import "omnillm/internal/cif"

const skipThoughtSignatureValidator = "skip_thought_signature_validator"

func FunctionResponse(result cif.CIFToolResultPart) map[string]any {
	if object, ok := result.RawOutput.(map[string]any); ok {
		return object
	}
	return map[string]any{"output": result.Content}
}

// CIFMessagesToGemini converts CIF messages to the Google Gemini contents format.
func CIFMessagesToGemini(messages []cif.CIFMessage) []map[string]interface{} {
	var contents []map[string]interface{}
	toolCallNamesByID := make(map[string]string)
	for _, msg := range messages {
		switch m := msg.(type) {
		case cif.CIFSystemMessage:
			// System messages are handled via systemInstruction; skip here
			_ = m
		case cif.CIFUserMessage:
			var parts []map[string]interface{}
			for _, part := range m.Content {
				switch p := part.(type) {
				case cif.CIFTextPart:
					parts = append(parts, map[string]interface{}{"text": p.Text})
				case cif.CIFToolResultPart:
					toolName := p.ToolName
					if toolName == "" {
						toolName = toolCallNamesByID[p.ToolCallID]
					}
					response := map[string]any{"name": toolName, "response": FunctionResponse(p)}
					if _, native := p.RawOutput.(map[string]any); native && p.ToolCallID != "" {
						response["id"] = p.ToolCallID
					}
					parts = append(parts, map[string]interface{}{"functionResponse": response})
				case cif.CIFImagePart:
					if p.Data != nil {
						parts = append(parts, map[string]interface{}{
							"inlineData": map[string]interface{}{
								"mimeType": p.MediaType,
								"data":     *p.Data,
							},
						})
					}
				}
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]interface{}{"role": "user", "parts": parts})
			}
		case cif.CIFAssistantMessage:
			var parts []map[string]interface{}
			for _, part := range m.Content {
				switch p := part.(type) {
				case cif.CIFTextPart:
					parts = append(parts, map[string]interface{}{"text": p.Text})
				case cif.CIFToolCallPart:
					functionCall := map[string]interface{}{
						"name": p.ToolName,
						"args": p.ToolArguments,
					}
					if p.ToolCallID != "" {
						functionCall["id"] = p.ToolCallID
						toolCallNamesByID[p.ToolCallID] = p.ToolName
					}
					part := map[string]interface{}{
						"functionCall":     functionCall,
						"thoughtSignature": skipThoughtSignatureValidator,
					}
					parts = append(parts, part)
				case cif.CIFThinkingPart:
					parts = append(parts, map[string]interface{}{"text": p.Thinking})
				}
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]interface{}{"role": "model", "parts": parts})
			}
		}
	}
	return contents
}

// SanitizeGeminiSchema removes fields that Gemini rejects from JSON Schema objects.
func SanitizeGeminiSchema(schema map[string]interface{}) map[string]interface{} {
	if schema == nil {
		return nil
	}
	blocked := map[string]bool{
		"$schema": true, "$id": true, "patternProperties": true, "prefill": true,
		"enumTitles": true, "deprecated": true, "propertyNames": true,
		"exclusiveMinimum": true, "exclusiveMaximum": true, "const": true,
		"additionalProperties": true,
	}
	clean := make(map[string]interface{}, len(schema))
	for k, v := range schema {
		if blocked[k] {
			continue
		}
		switch nested := v.(type) {
		case map[string]interface{}:
			clean[k] = SanitizeGeminiSchema(nested)
		case []interface{}:
			cleaned := make([]interface{}, 0, len(nested))
			for _, item := range nested {
				if m, ok := item.(map[string]interface{}); ok {
					cleaned = append(cleaned, SanitizeGeminiSchema(m))
				} else {
					cleaned = append(cleaned, item)
				}
			}
			clean[k] = cleaned
		default:
			clean[k] = v
		}
	}
	return clean
}
