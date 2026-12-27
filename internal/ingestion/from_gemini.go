package ingestion

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"omnillm/internal/cif"
)

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text             *string `json:"text"`
	Thought          bool    `json:"thought"`
	ThoughtSignature *string `json:"thoughtSignature"`
	InlineData       *struct {
		MIMEType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData"`
	FunctionCall *struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"functionCall"`
	FunctionResponse *struct {
		ID       string         `json:"id"`
		Name     string         `json:"name"`
		Response map[string]any `json:"response"`
	} `json:"functionResponse"`
}

type geminiRequest struct {
	SystemInstruction geminiContent   `json:"systemInstruction"`
	Contents          []geminiContent `json:"contents"`
	Tools             []struct {
		Declarations []struct {
			Name        string         `json:"name"`
			Description *string        `json:"description"`
			Parameters  map[string]any `json:"parameters"`
			JSONSchema  map[string]any `json:"parametersJsonSchema"`
		} `json:"functionDeclarations"`
	} `json:"tools"`
	ToolConfig struct {
		Calling struct {
			Mode    string   `json:"mode"`
			Allowed []string `json:"allowedFunctionNames"`
		} `json:"functionCallingConfig"`
	} `json:"toolConfig"`
	Generation struct {
		Temperature        *float64       `json:"temperature"`
		TopP               *float64       `json:"topP"`
		MaxOutputTokens    *int           `json:"maxOutputTokens"`
		StopSequences      []string       `json:"stopSequences"`
		CandidateCount     *int           `json:"candidateCount"`
		ResponseMIMEType   string         `json:"responseMimeType"`
		ResponseSchema     map[string]any `json:"responseSchema"`
		ResponseJSONSchema map[string]any `json:"responseJsonSchema"`
	} `json:"generationConfig"`
}

func ParseGemini(body []byte, model string, stream bool) (*cif.CanonicalRequest, error) {
	var input geminiRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return nil, errors.New("invalid Gemini request")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("invalid Gemini request")
	}
	cfg := input.Generation
	if len(input.Contents) == 0 || strings.TrimSpace(model) == "" {
		return nil, errors.New("model and contents are required")
	}
	if cfg.CandidateCount != nil && *cfg.CandidateCount != 1 ||
		cfg.MaxOutputTokens != nil && *cfg.MaxOutputTokens <= 0 ||
		cfg.Temperature != nil && (*cfg.Temperature < 0 || *cfg.Temperature > 2) ||
		cfg.TopP != nil && (*cfg.TopP < 0 || *cfg.TopP > 1) {
		return nil, errors.New("invalid or unsupported generationConfig")
	}
	req := &cif.CanonicalRequest{Model: model, Stream: stream, Temperature: cfg.Temperature, TopP: cfg.TopP, MaxTokens: cfg.MaxOutputTokens, Stop: cfg.StopSequences}
	switch cfg.ResponseMIMEType {
	case "", "text/plain":
		if cfg.ResponseSchema != nil || cfg.ResponseJSONSchema != nil {
			return nil, errors.New("response schema requires application/json")
		}
	case "application/json":
		schema := cfg.ResponseJSONSchema
		if cfg.ResponseSchema != nil {
			if schema != nil {
				return nil, errors.New("conflicting response schemas")
			}
			schema = cfg.ResponseSchema
			normalizeGeminiSchema(schema)
		}
		req.ResponseFormat = map[string]any{"type": "json_object"}
		if schema != nil {
			req.ResponseFormat = map[string]any{"type": "json_schema", "name": "response", "schema": schema}
		}
	default:
		return nil, errors.New("unsupported response MIME type")
	}
	for _, part := range input.SystemInstruction.Parts {
		if !part.valid() || part.Text == nil || part.Thought {
			return nil, errors.New("systemInstruction requires text")
		}
		req.System = append(req.System, cif.CIFSystemBlock{Type: "text", Text: *part.Text})
	}
	if err := input.parseTools(req); err != nil {
		return nil, err
	}
	var pending geminiCalls
	for i, turn := range input.Contents {
		if len(turn.Parts) == 0 {
			return nil, errors.New("empty Gemini turn")
		}
		assistant := turn.Role == "model"
		if assistant {
			pending = geminiCalls{byID: make(map[string]string), byName: make(map[string][]string)}
		} else if turn.Role != "" && turn.Role != "user" && turn.Role != "function" {
			return nil, errors.New("invalid Gemini role")
		}
		parts := make([]cif.CIFContentPart, 0, len(turn.Parts))
		for j, part := range turn.Parts {
			content, err := pending.convert(part, assistant, i, j)
			if err != nil {
				return nil, fmt.Errorf("contents[%d].parts[%d]: %w", i, j, err)
			}
			parts = append(parts, content)
		}
		if assistant {
			req.Messages = append(req.Messages, cif.CIFAssistantMessage{Role: "assistant", Content: parts})
		} else {
			req.Messages = append(req.Messages, cif.CIFUserMessage{Role: "user", Content: parts})
		}
	}
	return req, nil
}

func (p geminiPart) valid() bool {
	n := 0
	for _, set := range []bool{p.Text != nil, p.InlineData != nil, p.FunctionCall != nil, p.FunctionResponse != nil} {
		if set {
			n++
		}
	}
	return n == 1
}

// Gemini may omit IDs, including for parallel calls to the same function.
// Keep the pending calls of one model turn in declaration order.
type geminiCalls struct {
	byID   map[string]string
	byName map[string][]string
}

func (calls *geminiCalls) convert(p geminiPart, assistant bool, turn, index int) (cif.CIFContentPart, error) {
	if !p.valid() {
		return nil, errors.New("expected one supported part")
	}
	switch {
	case p.Text != nil:
		if assistant && (p.Thought || p.ThoughtSignature != nil) {
			return cif.CIFThinkingPart{Type: "thinking", Thinking: *p.Text, Signature: p.ThoughtSignature}, nil
		}
		return cif.CIFTextPart{Type: "text", Text: *p.Text}, nil
	case p.InlineData != nil && !assistant:
		image := p.InlineData
		if !strings.HasPrefix(image.MIMEType, "image/") || image.Data == "" {
			return nil, errors.New("expected inline image data")
		}
		if _, err := base64.StdEncoding.DecodeString(image.Data); err != nil {
			return nil, errors.New("invalid base64 image")
		}
		return cif.CIFImagePart{Type: "image", MediaType: image.MIMEType, Data: &image.Data}, nil
	case p.FunctionCall != nil && assistant:
		call := p.FunctionCall
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_gemini_%d_%d", turn, index)
		}
		if call.Name == "" || calls.byID[call.ID] != "" {
			return nil, errors.New("missing function name or duplicate call ID")
		}
		if call.Args == nil {
			call.Args = map[string]any{}
		}
		calls.byID[call.ID] = call.Name
		calls.byName[call.Name] = append(calls.byName[call.Name], call.ID)
		return cif.CIFToolCallPart{Type: "tool_call", ToolCallID: call.ID, ToolName: call.Name, ToolArguments: call.Args}, nil
	case p.FunctionResponse != nil && !assistant:
		result := p.FunctionResponse
		if result.ID == "" {
			for ids := calls.byName[result.Name]; len(ids) > 0; ids = ids[1:] {
				calls.byName[result.Name] = ids[1:]
				if calls.byID[ids[0]] != "" {
					result.ID = ids[0]
					break
				}
			}
		}
		if result.Name == "" || calls.byID[result.ID] != result.Name || result.Response == nil {
			return nil, errors.New("invalid or unmatched functionResponse")
		}
		delete(calls.byID, result.ID)
		raw, err := json.Marshal(result.Response)
		if err != nil {
			return nil, err
		}
		isError := result.Response["error"] != nil
		return cif.CIFToolResultPart{Type: "tool_result", ToolCallID: result.ID, ToolName: result.Name, Content: string(raw), RawOutput: result.Response, IsError: &isError}, nil
	default:
		return nil, errors.New("unsupported part for role")
	}
}

func (input *geminiRequest) parseTools(req *cif.CanonicalRequest) error {
	names := make(map[string]bool)
	for _, group := range input.Tools {
		if len(group.Declarations) == 0 {
			return errors.New("only functionDeclarations are supported")
		}
		for _, decl := range group.Declarations {
			if decl.Name == "" || names[decl.Name] || decl.Parameters != nil && decl.JSONSchema != nil {
				return errors.New("invalid function declaration")
			}
			names[decl.Name] = true
			schema := decl.JSONSchema
			if decl.Parameters != nil {
				schema = decl.Parameters
				normalizeGeminiSchema(schema)
			}
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			req.Tools = append(req.Tools, cif.CIFTool{Name: decl.Name, Description: decl.Description, ParametersSchema: schema})
		}
	}
	choice := input.ToolConfig.Calling
	if len(choice.Allowed) > 0 && (choice.Mode != "ANY" || len(choice.Allowed) != 1 || !names[choice.Allowed[0]]) {
		return errors.New("unsupported allowedFunctionNames")
	}
	switch choice.Mode {
	case "", "MODE_UNSPECIFIED":
	case "AUTO", "NONE":
		req.ToolChoice = strings.ToLower(choice.Mode)
	case "ANY":
		if len(names) == 0 {
			return errors.New("ANY requires a function declaration")
		}
		req.ToolChoice = "required"
		if len(choice.Allowed) == 1 {
			req.ToolChoice = map[string]any{"type": "function", "functionName": choice.Allowed[0]}
		}
	default:
		return errors.New("unsupported function calling mode")
	}
	return nil
}

// Only convert schema keywords, never property names, enum values or defaults.
func normalizeGeminiSchema(schema map[string]any) {
	if kind, ok := schema["type"].(string); ok {
		schema["type"] = strings.ToLower(kind)
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		for _, prop := range props {
			if child, ok := prop.(map[string]any); ok {
				normalizeGeminiSchema(child)
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		normalizeGeminiSchema(items)
	}
	if choices, ok := schema["anyOf"].([]any); ok {
		for _, choice := range choices {
			if child, ok := choice.(map[string]any); ok {
				normalizeGeminiSchema(child)
			}
		}
	}
}
