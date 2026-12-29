package serialization

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"omnillm/internal/cif"
)

type geminiPart struct {
	Text      string      `json:"text,omitempty"`
	Thought   bool        `json:"thought,omitempty"`
	Signature *string     `json:"thoughtSignature,omitempty"`
	Call      *geminiCall `json:"functionCall,omitempty"`
}

type geminiCall struct {
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name"`
	Args      map[string]any `json:"args"`
	fragments bytes.Buffer
}

func geminiOutputPart(part cif.CIFContentPart) (geminiPart, error) {
	switch p := part.(type) {
	case cif.CIFTextPart:
		return geminiPart{Text: p.Text}, nil
	case cif.CIFThinkingPart:
		return geminiPart{Text: p.Thinking, Thought: true, Signature: p.Signature}, nil
	case cif.CIFToolCallPart:
		if p.ToolKind == cif.CIFToolKindCustom || p.ToolName == "" {
			return geminiPart{}, errors.New("expected a named Gemini function")
		}
		args := p.ToolArguments
		if args == nil {
			args = map[string]any{}
		}
		return geminiPart{Call: &geminiCall{ID: p.ToolCallID, Name: p.ToolName, Args: args}}, nil
	default:
		return geminiPart{}, fmt.Errorf("unsupported Gemini output part %T", part)
	}
}

func SerializeToGemini(response *cif.CanonicalResponse) ([]byte, error) {
	if response == nil || response.StopReason == "" {
		return nil, errors.New("missing Gemini completion")
	}
	parts := make([]geminiPart, 0, len(response.Content))
	for _, part := range response.Content {
		out, err := geminiOutputPart(part)
		if err != nil {
			return nil, err
		}
		parts = append(parts, out)
	}
	return geminiChunk(parts, response.StopReason, response.Usage)
}

func geminiChunk(parts []geminiPart, stop cif.CIFStopReason, usage *cif.CIFUsage) ([]byte, error) {
	candidate := map[string]any{"index": 0}
	if len(parts) > 0 {
		candidate["content"] = map[string]any{"role": "model", "parts": parts}
	}
	switch stop {
	case "":
	case cif.StopReasonEndTurn, cif.StopReasonToolUse, cif.StopReasonStopSequence:
		candidate["finishReason"] = "STOP"
	case cif.StopReasonMaxTokens:
		candidate["finishReason"] = "MAX_TOKENS"
	case cif.StopReasonContentFilter:
		candidate["finishReason"] = "SAFETY"
	default:
		return nil, errors.New("invalid Gemini completion")
	}
	chunk := map[string]any{"candidates": []any{candidate}}
	if usage != nil {
		counts := map[string]int{"promptTokenCount": usage.InputTokens, "candidatesTokenCount": usage.OutputTokens, "totalTokenCount": usage.InputTokens + usage.OutputTokens}
		if usage.CacheReadInputTokens != nil {
			counts["cachedContentTokenCount"] = *usage.CacheReadInputTokens
		}
		chunk["usageMetadata"] = counts
	}
	return json.Marshal(chunk)
}

// Gemini needs a complete object for each functionCall. Hold the suffix starting
// at the first unfinished call so interleaved arguments cannot reorder parts.
type GeminiStream struct {
	pending []geminiPart
	calls   map[int]*geminiCall
}

func (s *GeminiStream) Convert(event cif.CIFStreamEvent) ([]byte, error) {
	switch e := event.(type) {
	case cif.CIFStreamStart:
		return nil, nil
	case cif.CIFContentBlockStop:
		delete(s.calls, e.Index)
		return nil, nil
	case cif.CIFContentDelta:
		return s.delta(e)
	case cif.CIFStreamEnd:
		if e.StopReason == "" {
			return nil, errors.New("missing Gemini finish reason")
		}
		for _, part := range s.pending {
			call := part.Call
			if call == nil || call.fragments.Len() == 0 {
				continue
			}
			data := call.fragments.Bytes()
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			call.Args = nil
			if !json.Valid(data) || decoder.Decode(&call.Args) != nil || call.Args == nil {
				return nil, errors.New("invalid streamed function arguments")
			}
		}
		return geminiChunk(s.pending, e.StopReason, e.Usage)
	case cif.CIFStreamError:
		return nil, errors.New("upstream Gemini generation failed")
	default:
		return nil, fmt.Errorf("unsupported Gemini stream event %T", event)
	}
}

func (s *GeminiStream) delta(e cif.CIFContentDelta) ([]byte, error) {
	var part geminiPart
	if e.ContentBlock != nil {
		var err error
		part, err = geminiOutputPart(e.ContentBlock)
		if err != nil {
			return nil, err
		}
		if call := part.Call; call != nil {
			if s.calls == nil {
				s.calls = make(map[int]*geminiCall)
			}
			previous := s.calls[e.Index]
			if previous == nil || previous.ID != call.ID || previous.Name != call.Name {
				s.calls[e.Index] = call
				s.pending = append(s.pending, part)
			}
		}
	}
	switch d := e.Delta.(type) {
	case cif.ToolArgumentsDelta:
		call := s.calls[e.Index]
		if call == nil {
			return nil, errors.New("unmatched function arguments")
		}
		call.fragments.WriteString(d.PartialJSON)
		return nil, nil
	case cif.TextDelta:
		part.Text += d.Text
	case cif.ThinkingDelta:
		part.Thought = true
		part.Text += d.Thinking
	case nil:
	default:
		return nil, fmt.Errorf("unsupported Gemini delta %T", d)
	}
	if part.Text == "" && part.Signature == nil {
		return nil, nil
	}
	if len(s.pending) > 0 {
		s.pending = append(s.pending, part)
		return nil, nil
	}
	return geminiChunk([]geminiPart{part}, "", nil)
}
