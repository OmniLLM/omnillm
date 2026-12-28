package shared

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"strings"

	"omnillm/internal/cif"

	"github.com/rs/zerolog"
)

type OpenAIPromptTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

type OpenAIUsage struct {
	PromptTokens        int                        `json:"prompt_tokens"`
	CompletionTokens    int                        `json:"completion_tokens"`
	TotalTokens         int                        `json:"total_tokens"`
	PromptTokensDetails *OpenAIPromptTokensDetails `json:"prompt_tokens_details,omitempty"`
}

func (u *OpenAIUsage) ToCIF() *cif.CIFUsage {
	if u == nil {
		return nil
	}
	var cached *int
	if u.PromptTokensDetails != nil {
		cached = &u.PromptTokensDetails.CachedTokens
	}
	return cif.UsageFromTotal(u.PromptTokens, u.CompletionTokens, cached)
}

type OpenAIStreamChunk struct {
	ID      string               `json:"id"`
	Model   string               `json:"model"`
	Choices []OpenAIStreamChoice `json:"choices"`
	Usage   *OpenAIUsage         `json:"usage,omitempty"`
	Error   *json.RawMessage     `json:"error,omitempty"`
}

type OpenAIStreamChoice struct {
	Index        int                `json:"index"`
	Delta        OpenAIMessageDelta `json:"delta"`
	FinishReason string             `json:"finish_reason"`
}

type OpenAIMessageDelta struct {
	Role               string                `json:"role,omitempty"`
	Content            string                `json:"content,omitempty"`
	ReasoningContent   string                `json:"reasoning_content,omitempty"`
	ReasoningSignature string                `json:"reasoning_signature,omitempty"`
	ToolCalls          []OpenAIToolCallDelta `json:"tool_calls,omitempty"`
}

type OpenAIToolCallDelta struct {
	Index    int                     `json:"index"`
	ID       string                  `json:"id,omitempty"`
	CallID   string                  `json:"call_id,omitempty"`
	Type     string                  `json:"type,omitempty"`
	Function OpenAIFunctionCallDelta `json:"function"`
}

type OpenAIFunctionCallDelta struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type openAIToolBlock struct {
	id    string
	index int
}

type openAIStream struct {
	send         func(cif.CIFStreamEvent) bool
	toolName     func(string) string
	tools        map[int]openAIToolBlock
	lastBlock    int
	textBlock    int
	thinking     bool
	started      bool
	finishReason string
	usage        *OpenAIUsage
}

// ParseOpenAISSE parses a Chat Completions stream and closes both body and eventCh.
func ParseOpenAISSE(ctx context.Context, body io.ReadCloser, eventCh chan cif.CIFStreamEvent) {
	ParseOpenAISSEWithToolNames(ctx, body, eventCh, nil)
}

// ParseOpenAISSEWithToolNames restores provider aliases when announcing tools.
func ParseOpenAISSEWithToolNames(ctx context.Context, body io.ReadCloser, eventCh chan cif.CIFStreamEvent, toolName func(string) string) {
	defer close(eventCh)
	stop := context.AfterFunc(ctx, func() { body.Close() })
	defer func() {
		if stop() {
			body.Close()
		}
	}()

	stream := openAIStream{
		toolName: toolName,
		tools:    make(map[int]openAIToolBlock),
		send: func(event cif.CIFStreamEvent) bool {
			if ctx.Err() != nil {
				return false
			}
			select {
			case eventCh <- event:
				return true
			case <-ctx.Done():
				return false
			}
		},
	}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 4*1024), 1024*1024)
	for ctx.Err() == nil && scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			stream.end()
			return
		}
		var chunk OpenAIStreamChunk
		err := json.Unmarshal([]byte(data), &chunk)
		if chunk.Error != nil {
			var info cif.ErrorInfo
			if json.Unmarshal(*chunk.Error, &info) != nil {
				info = cif.ErrorInfo{}
			}
			stream.fail(info.Type, info.Message)
			return
		}
		if err != nil {
			zerolog.Ctx(ctx).Warn().Msg("Failed to parse OpenAI SSE chunk")
			continue
		}
		if !stream.consume(chunk) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	if err := scanner.Err(); err != nil {
		if !IsBenignStreamEndError(ctx, err) {
			zerolog.Ctx(ctx).Error().Err(err).Msg("Chat Completions SSE scanner error")
		}
		stream.fail("stream_error", "Failed to read upstream Chat Completions stream")
	} else if stream.finishReason == "" {
		stream.fail("stream_error", "Upstream Chat Completions stream ended before completion")
	} else {
		stream.end()
	}
}

func (s *openAIStream) fail(kind, message string) {
	s.send(cif.CIFStreamError{Type: "stream_error", Error: cif.ErrorInfo{
		Type: cmp.Or(kind, "stream_error"), Message: cmp.Or(message, "Upstream Chat Completions stream failed"),
	}})
}

func (s *openAIStream) end() {
	reason := OpenAIStopReason(s.finishReason)
	if len(s.tools) > 0 {
		reason = cif.StopReasonToolUse
	}
	s.send(cif.CIFStreamEnd{Type: "stream_end", StopReason: reason, Usage: s.usage.ToCIF()})
}

func (s *openAIStream) consume(chunk OpenAIStreamChunk) bool {
	if !s.started {
		if !s.send(cif.CIFStreamStart{Type: "stream_start", ID: chunk.ID, Model: chunk.Model}) {
			return false
		}
		s.started = true
	}
	if chunk.Usage != nil {
		s.usage = chunk.Usage
	}
	if len(chunk.Choices) == 0 {
		return true
	}
	choice := chunk.Choices[0]
	delta := choice.Delta
	if delta.ReasoningContent != "" {
		thinking := cif.CIFContentDelta{
			Type: "content_delta", Index: -1,
			Delta: cif.ThinkingDelta{Type: "thinking_delta", Thinking: delta.ReasoningContent},
		}
		if !s.thinking || delta.ReasoningSignature != "" {
			thinking.ContentBlock = cif.CIFThinkingPart{Type: "thinking", Signature: nonEmptyStringPtr(delta.ReasoningSignature)}
			s.thinking = true
		}
		if !s.send(thinking) {
			return false
		}
	}
	if delta.Content != "" {
		if s.textBlock != s.lastBlock {
			s.lastBlock++
			s.textBlock = s.lastBlock
		}
		if !s.send(cif.CIFContentDelta{
			Type: "content_delta", Index: s.textBlock, ContentBlock: cif.CIFTextPart{Type: "text"},
			Delta: cif.TextDelta{Type: "text_delta", Text: delta.Content},
		}) {
			return false
		}
	}
	for _, call := range delta.ToolCalls {
		if !s.tool(call) {
			return false
		}
	}
	// A finish reason can share the final delta and precede usage or an error.
	if choice.FinishReason != "" {
		s.finishReason = choice.FinishReason
	}
	return true
}

func (s *openAIStream) tool(call OpenAIToolCallDelta) bool {
	block, exists := s.tools[call.Index]
	id := cmp.Or(call.ID, call.CallID)
	if id != "" && id != block.id {
		s.lastBlock++
		block = openAIToolBlock{id, s.lastBlock}
		s.tools[call.Index] = block
		name := call.Function.Name
		if s.toolName != nil {
			name = s.toolName(name)
		}
		if !s.send(cif.CIFContentDelta{
			Type: "content_delta", Index: block.index,
			ContentBlock: cif.CIFToolCallPart{Type: "tool_call", ToolCallID: id, ToolName: name, ToolArguments: map[string]any{}},
			Delta:        cif.ToolArgumentsDelta{Type: "tool_arguments_delta"},
		}) {
			return false
		}
	} else if !exists {
		return true
	}
	// Arguments may arrive with the ID or later, keyed only by provider index.
	return call.Function.Arguments == "" || s.send(cif.CIFContentDelta{
		Type: "content_delta", Index: block.index,
		Delta: cif.ToolArgumentsDelta{Type: "tool_arguments_delta", PartialJSON: call.Function.Arguments},
	})
}
