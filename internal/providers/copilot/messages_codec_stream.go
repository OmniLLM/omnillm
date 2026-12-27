package copilot

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"omnillm/internal/cif"
	"omnillm/internal/ingestion"
)

func streamMessages(ctx context.Context, body io.ReadCloser) <-chan cif.CIFStreamEvent {
	out := make(chan cif.CIFStreamEvent, 16)
	go func() {
		defer close(out)
		closeBody := sync.OnceFunc(func() { body.Close() })
		defer closeBody()
		stop := context.AfterFunc(ctx, closeBody)
		defer stop()

		err := readMessagesStream(ctx, body, out)
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		failure := cif.CIFStreamError{Type: "stream_error", Error: cif.ErrorInfo{Type: "stream_error", Message: err.Error()}}
		select {
		case out <- failure:
		case <-ctx.Done():
			// The consumer may have stopped reading on cancellation.
			select {
			case out <- failure:
			default:
			}
		}
	}()
	return out
}

type messagesStreamState struct {
	message *messagesResponse
	toolUse bool
	open    map[int]bool // true for a tool_use still waiting for its first argument
}

type messagesEvent struct {
	Type    string                          `json:"type"`
	Message *messagesResponse               `json:"message"`
	Block   ingestion.AnthropicContentBlock `json:"content_block"`
	Index   int                             `json:"index"`
	Usage   *messagesUsage                  `json:"usage"`
	Error   *cif.ErrorInfo                  `json:"error"`
	Delta   struct {
		Type         string  `json:"type"`
		Text         string  `json:"text"`
		Thinking     string  `json:"thinking"`
		Signature    string  `json:"signature"`
		PartialJSON  string  `json:"partial_json"`
		StopReason   string  `json:"stop_reason"`
		StopSequence *string `json:"stop_sequence"`
	} `json:"delta"`
}

func readMessagesStream(ctx context.Context, body io.Reader, out chan<- cif.CIFStreamEvent) error {
	scanner := bufio.NewScanner(body)
	const maxEvent = 1024 * 1024
	scanner.Buffer(make([]byte, 0, 4096), maxEvent)
	state := messagesStreamState{open: make(map[int]bool)}
	var data bytes.Buffer
	var name string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if scanner.Scan() {
			line := scanner.Text()
			if value, ok := strings.CutPrefix(line, "event:"); ok {
				name = strings.TrimSpace(value)
			}
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				data.WriteString(value)
				data.WriteByte('\n')
				if data.Len() > maxEvent {
					return fmt.Errorf("Copilot Messages event too large")
				}
			}
			if line != "" {
				continue
			}
		} else if err := scanner.Err(); err != nil {
			return err
		} else if data.Len() == 0 {
			return fmt.Errorf("Copilot Messages stream ended before message_stop: %w", io.ErrUnexpectedEOF)
		}
		if data.Len() == 0 {
			name = ""
			continue
		}
		e := messagesEvent{Type: name}
		if state.message != nil {
			// Delta usage counters are cumulative; retain omitted start counters.
			e.Usage = state.message.Usage
		}
		if err := json.Unmarshal(data.Bytes(), &e); err != nil {
			return fmt.Errorf("decode Copilot Messages event: %w", err)
		}
		data.Reset()
		name = ""
		events, err := state.convert(e)
		if err != nil {
			return err
		}
		for _, event := range events {
			select {
			case out <- event:
			case <-ctx.Done():
				return ctx.Err()
			}
			switch event.(type) {
			case cif.CIFStreamEnd, cif.CIFStreamError:
				return nil
			}
		}
	}
}

func (s *messagesStreamState) convert(e messagesEvent) ([]cif.CIFStreamEvent, error) {
	if e.Error != nil {
		return []cif.CIFStreamEvent{cif.CIFStreamError{Type: "stream_error", Error: *e.Error}}, nil
	}
	if e.Type == "error" || e.Type == "" {
		return nil, fmt.Errorf("invalid Copilot Messages event")
	}
	if e.Type == "ping" {
		return nil, nil
	}
	if e.Type == "message_start" {
		if e.Message == nil || s.message != nil {
			return nil, fmt.Errorf("invalid Copilot Messages message_start")
		}
		s.message = e.Message
		return []cif.CIFStreamEvent{cif.CIFStreamStart{Type: "stream_start", ID: e.Message.ID, Model: e.Message.Model}}, nil
	}
	if s.message == nil {
		return nil, fmt.Errorf("missing Copilot Messages message_start")
	}

	delta := cif.CIFContentDelta{Type: "content_delta", Index: e.Index}
	pending, open := s.open[e.Index]
	switch e.Type {
	case "content_block_start":
		if open {
			return nil, fmt.Errorf("duplicate Messages block %d", e.Index)
		}
		block, err := messagesPart(e.Block)
		if err != nil {
			return nil, err
		}
		s.open[e.Index] = false
		switch part := block.(type) {
		case cif.CIFTextPart:
			delta.ContentBlock = cif.CIFTextPart{Type: "text"}
			delta.Delta = cif.TextDelta{Type: "text_delta", Text: part.Text}
		case cif.CIFThinkingPart:
			delta.ContentBlock = cif.CIFThinkingPart{Type: "thinking", Signature: part.Signature}
			delta.Delta = cif.ThinkingDelta{Type: "thinking_delta", Thinking: part.Thinking}
		case cif.CIFToolCallPart:
			s.toolUse = true
			s.open[e.Index] = len(part.ToolArguments) == 0
			delta.ContentBlock = cif.CIFToolCallPart{Type: "tool_call", ToolCallID: part.ToolCallID, ToolName: part.ToolName, ToolArguments: map[string]any{}}
			delta.Delta = cif.ToolArgumentsDelta{Type: "tool_arguments_delta"}
			if len(part.ToolArguments) != 0 {
				args, err := json.Marshal(part.ToolArguments)
				if err != nil {
					return nil, err
				}
				// Chat serializers consume the announcement separately from arguments.
				return []cif.CIFStreamEvent{delta, messagesArguments(e.Index, string(args))}, nil
			}
		}
	case "content_block_delta":
		if !open {
			return nil, fmt.Errorf("delta for unopened Messages block %d", e.Index)
		}
		switch e.Delta.Type {
		case "text_delta":
			delta.Delta = cif.TextDelta{Type: "text_delta", Text: e.Delta.Text}
		case "thinking_delta":
			delta.Delta = cif.ThinkingDelta{Type: "thinking_delta", Thinking: e.Delta.Thinking}
		case "signature_delta":
			delta.ContentBlock = cif.CIFThinkingPart{Type: "thinking", Signature: &e.Delta.Signature}
		case "input_json_delta":
			if e.Delta.PartialJSON != "" {
				s.open[e.Index] = false
			}
			delta = messagesArguments(e.Index, e.Delta.PartialJSON)
		default:
			return nil, nil
		}
	case "content_block_stop":
		if !open {
			return nil, fmt.Errorf("stop for unopened Messages block %d", e.Index)
		}
		delete(s.open, e.Index)
		stop := cif.CIFContentBlockStop{Type: "content_block_stop", Index: e.Index}
		if pending {
			return []cif.CIFStreamEvent{messagesArguments(e.Index, "{}"), stop}, nil
		}
		return []cif.CIFStreamEvent{stop}, nil
	case "message_delta":
		s.message.Usage = e.Usage
		if e.Delta.StopReason != "" {
			s.message.StopReason = e.Delta.StopReason
			s.message.StopSequence = e.Delta.StopSequence
		}
		return nil, nil
	case "message_stop":
		if len(s.open) > 0 {
			return nil, fmt.Errorf("Copilot Messages ended with unfinished content")
		}
		usage, err := s.message.Usage.canonical()
		if err != nil {
			return nil, err
		}
		return []cif.CIFStreamEvent{cif.CIFStreamEnd{
			Type: "stream_end", StopReason: messagesStopReason(s.message.StopReason, s.toolUse),
			StopSequence: s.message.StopSequence, Usage: usage,
		}}, nil
	default:
		return nil, nil
	}
	return []cif.CIFStreamEvent{delta}, nil
}

func messagesArguments(index int, partial string) cif.CIFContentDelta {
	return cif.CIFContentDelta{Type: "content_delta", Index: index, Delta: cif.ToolArgumentsDelta{Type: "tool_arguments_delta", PartialJSON: partial}}
}
