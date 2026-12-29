package copilot

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"omnillm/internal/cif"
	"omnillm/internal/ingestion"
	"omnillm/internal/providers/shared"
)

func buildMessagesPayload(request *cif.CanonicalRequest, outputLimit int) ([]byte, error) {
	if request.MaxTokens != nil {
		outputLimit = *request.MaxTokens
	}
	if outputLimit <= 0 {
		return nil, fmt.Errorf("Copilot Messages requires positive max_tokens or an advertised output limit")
	}
	payload := ingestion.AnthropicMessagesRequest{
		Model: request.Model, MaxTokens: &outputLimit, Stream: &request.Stream,
		Temperature: request.Temperature, TopP: request.TopP, Stop: request.Stop,
		Messages: make([]ingestion.AnthropicMessage, 0, len(request.Messages)),
	}
	if request.UserID != nil {
		payload.Metadata = &struct {
			UserID string `json:"user_id,omitempty"`
		}{*request.UserID}
	}
	for _, tool := range request.Tools {
		def := ingestion.AnthropicTool{Name: tool.Name, InputSchema: shared.NormalizeToolParameters(tool.ParametersSchema)}
		if tool.Description != nil {
			def.Description = *tool.Description
		}
		payload.Tools = append(payload.Tools, def)
	}
	switch choice := request.ToolChoice.(type) {
	case string:
		if choice == "required" {
			choice = "any"
		}
		payload.ToolChoice = map[string]string{"type": choice}
	case map[string]any:
		payload.ToolChoice = map[string]any{"type": "tool", "name": choice["functionName"]}
	}

	// Messages accepts instructions only at the top level. Build new blocks
	// rather than forwarding CIF cache hints from other protocols.
	var system []map[string]string
	addSystem := func(blocks []cif.CIFSystemBlock) {
		for _, block := range blocks {
			system = append(system, map[string]string{"type": "text", "text": block.Text})
		}
	}
	addSystem(request.System)
	var content []map[string]any
	for _, msg := range request.Messages {
		var parts []cif.CIFContentPart
		switch m := msg.(type) {
		case cif.CIFSystemMessage:
			addSystem(m.Content)
			continue
		case cif.CIFUserMessage:
			parts = m.Content
		case cif.CIFAssistantMessage:
			parts = m.Content
		default:
			return nil, fmt.Errorf("unsupported Messages role %T", msg)
		}
		// Parallel function results arrive as separate CIF messages but
		// belong in the same user turn immediately after the tool calls.
		last := len(payload.Messages) - 1
		if last < 0 || payload.Messages[last].Role != msg.GetRole() {
			content = make([]map[string]any, 0, len(parts))
			payload.Messages = append(payload.Messages, ingestion.AnthropicMessage{Role: msg.GetRole()})
			last++
		}
		for _, part := range parts {
			block, err := messagesContent(part)
			if err != nil {
				return nil, err
			}
			content = append(content, block)
		}
		payload.Messages[last].Content = content
	}
	if len(system) > 0 {
		payload.System = system
	}
	return json.Marshal(payload)
}

func messagesContent(part cif.CIFContentPart) (map[string]any, error) {
	switch p := part.(type) {
	case cif.CIFTextPart:
		return map[string]any{"type": "text", "text": p.Text}, nil
	case cif.CIFThinkingPart:
		block := map[string]any{"type": "thinking", "thinking": p.Thinking}
		if p.Signature != nil {
			block["signature"] = *p.Signature
		}
		return block, nil
	case cif.CIFImagePart:
		return messagesImage(p)
	case cif.CIFToolCallPart:
		return map[string]any{"type": "tool_use", "id": p.ToolCallID, "name": p.ToolName, "input": shared.NormalizeToolArguments(p.ToolArguments)}, nil
	case cif.CIFToolResultPart:
		block := map[string]any{"type": "tool_result", "tool_use_id": p.ToolCallID, "content": messagesResult(p)}
		if p.IsError != nil {
			block["is_error"] = *p.IsError
		}
		return block, nil
	default:
		return nil, fmt.Errorf("unsupported Messages content %T", part)
	}
}

func messagesImage(p cif.CIFImagePart) (map[string]any, error) {
	if p.Data == nil {
		if p.URL == nil || *p.URL == "" {
			return nil, fmt.Errorf("Messages image has no source")
		}
		data, ok := strings.CutPrefix(*p.URL, "data:")
		if !ok {
			return map[string]any{"type": "image", "source": map[string]string{"type": "url", "url": *p.URL}}, nil
		}
		media, encoded, ok := strings.Cut(data, ";base64,")
		if !ok {
			return nil, fmt.Errorf("Messages image requires base64 data")
		}
		p.MediaType, p.Data = media, &encoded
	}
	return map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": p.MediaType, "data": *p.Data}}, nil
}

func messagesResult(result cif.CIFToolResultPart) any {
	items, ok := result.RawOutput.([]any)
	if !ok {
		return result.Content
	}
	blocks := make([]map[string]any, 0, len(items))
	for _, item := range items {
		part, _ := item.(map[string]any)
		switch part["type"] {
		case "input_text":
			blocks = append(blocks, map[string]any{"type": "text", "text": part["text"]})
		case "input_image":
			url, _ := part["image_url"].(string)
			image, err := messagesImage(cif.CIFImagePart{URL: &url})
			if err != nil {
				return result.Content
			}
			blocks = append(blocks, image)
		default:
			// Keep the complete ordered fallback if any member (e.g. a
			// Responses file reference) has no equivalent Messages block.
			return result.Content
		}
	}
	return blocks
}

type messagesResponse struct {
	Type         string                            `json:"type"`
	ID           string                            `json:"id"`
	Model        string                            `json:"model"`
	Content      []ingestion.AnthropicContentBlock `json:"content"`
	StopReason   string                            `json:"stop_reason"`
	StopSequence *string                           `json:"stop_sequence"`
	Usage        *messagesUsage                    `json:"usage"`
	Error        *cif.ErrorInfo                    `json:"error"`
}

type messagesUsage struct {
	Input  int  `json:"input_tokens"`
	Output int  `json:"output_tokens"`
	Read   *int `json:"cache_read_input_tokens"`
	Write  *int `json:"cache_creation_input_tokens"`
	Cache  struct {
		Write5m *int `json:"ephemeral_5m_input_tokens"`
		Write1h *int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (u *messagesUsage) canonical() (*cif.CIFUsage, error) {
	if u == nil {
		return nil, nil
	}
	var read, write int
	if u.Read != nil {
		read = *u.Read
	}
	if u.Write != nil {
		write = *u.Write
	}
	usage, err := cif.UsageFromExclusiveBuckets(u.Input, read, write, u.Output, u.Cache.Write5m, u.Cache.Write1h)
	if err != nil {
		return nil, err
	}
	usage.CacheReadInputTokens = u.Read
	usage.CacheWriteInputTokens = u.Write
	return usage, nil
}

func messagesStopReason(reason string, toolUse bool) cif.CIFStopReason {
	switch reason {
	case "tool_use":
		return cif.StopReasonToolUse
	case "max_tokens", "model_context_window_exceeded":
		return cif.StopReasonMaxTokens
	case "stop_sequence":
		return cif.StopReasonStopSequence
	case "refusal", "content_filter":
		return cif.StopReasonContentFilter
	case "error":
		return cif.StopReasonError
	default:
		if toolUse {
			return cif.StopReasonToolUse
		}
		return cif.StopReasonEndTurn
	}
}

func messagesPart(block ingestion.AnthropicContentBlock) (cif.CIFContentPart, error) {
	switch block.Type {
	case "text", "thinking":
	case "tool_use":
		if block.ID == "" || block.Name == "" {
			return nil, fmt.Errorf("Messages tool_use missing id or name")
		}
	default:
		return nil, fmt.Errorf("unsupported Messages output block %q", block.Type)
	}
	return ingestion.ConvertAnthropicContentBlockForAgent(block)
}

func parseMessagesResponse(r io.Reader) (*cif.CanonicalResponse, error) {
	var msg messagesResponse
	if err := json.NewDecoder(r).Decode(&msg); err != nil {
		return nil, fmt.Errorf("decode Copilot Messages response: %w", err)
	}
	if msg.Error != nil {
		return nil, fmt.Errorf("Copilot Messages %s: %s", msg.Error.Type, msg.Error.Message)
	}
	if msg.Type == "error" || msg.Content == nil {
		return nil, fmt.Errorf("invalid Copilot Messages response")
	}
	usage, err := msg.Usage.canonical()
	if err != nil {
		return nil, err
	}
	resp := &cif.CanonicalResponse{ID: msg.ID, Model: msg.Model, StopSequence: msg.StopSequence, Usage: usage}
	toolUse := false
	for _, block := range msg.Content {
		part, err := messagesPart(block)
		if err != nil {
			return nil, err
		}
		toolUse = toolUse || block.Type == "tool_use"
		resp.Content = append(resp.Content, part)
	}
	resp.StopReason = messagesStopReason(msg.StopReason, toolUse)
	return resp, nil
}
