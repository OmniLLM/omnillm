package serialization

import (
	"encoding/json"
	"omnillm/internal/cif"
	"strings"

	"github.com/rs/zerolog/log"
)

// Anthropic format structures
type AnthropicResponse struct {
	ID           string                  `json:"id"`
	Type         string                  `json:"type"`
	Role         string                  `json:"role"`
	Model        string                  `json:"model"`
	Content      []AnthropicContentBlock `json:"content"`
	StopReason   *string                 `json:"stop_reason,omitempty"`
	StopSequence *string                 `json:"stop_sequence,omitempty"`
	Usage        *AnthropicUsage         `json:"usage,omitempty"`
}

type AnthropicContentBlock struct {
	Type      string                 `json:"type"`
	Text      string                 `json:"text,omitempty"`
	Thinking  *string                `json:"thinking,omitempty"`
	Signature *string                `json:"signature,omitempty"`
	ID        string                 `json:"id,omitempty"`
	Name      string                 `json:"name,omitempty"`
	Input     map[string]interface{} `json:"input,omitempty"`
}

type AnthropicCacheCreation struct {
	Ephemeral5mInputTokens int `json:"ephemeral_5m_input_tokens,omitempty"`
	Ephemeral1hInputTokens int `json:"ephemeral_1h_input_tokens,omitempty"`
}

type AnthropicUsage struct {
	InputTokens              int                     `json:"input_tokens"`
	OutputTokens             int                     `json:"output_tokens"`
	CacheCreationInputTokens *int                    `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     *int                    `json:"cache_read_input_tokens,omitempty"`
	CacheCreation            *AnthropicCacheCreation `json:"cache_creation,omitempty"`
}

func anthropicUsage(usage *cif.CIFUsage) *AnthropicUsage {
	if usage == nil {
		return nil
	}
	result := &AnthropicUsage{
		InputTokens:              usage.AnthropicUncachedInput(),
		OutputTokens:             usage.OutputTokens,
		CacheCreationInputTokens: usage.CacheWriteInputTokens,
		CacheReadInputTokens:     usage.CacheReadInputTokens,
	}
	if usage.CacheWrite5mInputTokens != nil || usage.CacheWrite1hInputTokens != nil {
		result.CacheCreation = &AnthropicCacheCreation{}
		if usage.CacheWrite5mInputTokens != nil {
			result.CacheCreation.Ephemeral5mInputTokens = *usage.CacheWrite5mInputTokens
		}
		if usage.CacheWrite1hInputTokens != nil {
			result.CacheCreation.Ephemeral1hInputTokens = *usage.CacheWrite1hInputTokens
		}
	}
	return result
}

func SerializeToAnthropic(response *cif.CanonicalResponse) (*AnthropicResponse, error) {
	return SerializeToAnthropicWithSuppression(response, false)
}

func SerializeToAnthropicWithSuppression(response *cif.CanonicalResponse, suppressThinking bool) (*AnthropicResponse, error) {
	var content []AnthropicContentBlock

	for _, part := range response.Content {
		switch p := part.(type) {
		case cif.CIFTextPart:
			content = append(content, AnthropicContentBlock{
				Type: "text",
				Text: p.Text,
			})
		case cif.CIFToolCallPart:
			content = append(content, AnthropicContentBlock{
				Type:  "tool_use",
				ID:    normalizeAnthropicToolUseID(p.ToolCallID),
				Name:  p.ToolName,
				Input: p.ToolArguments,
			})
		case cif.CIFThinkingPart:
			if suppressThinking {
				continue
			}
			content = append(content, AnthropicContentBlock{
				Type:      "thinking",
				Thinking:  &p.Thinking,
				Signature: p.Signature,
			})
		}
	}

	stopReason := convertStopReasonToAnthropic(response.StopReason)
	if !anthropicContentHasToolUse(content) && response.StopReason == cif.StopReasonToolUse {
		stopReason = convertStopReasonToAnthropic(cif.StopReasonEndTurn)
	}

	anthropicResp := &AnthropicResponse{
		ID:           response.ID,
		Type:         "message",
		Role:         "assistant",
		Model:        response.Model,
		Content:      content,
		StopReason:   stopReason,
		StopSequence: response.StopSequence,
	}

	if response.Usage != nil {
		anthropicResp.Usage = anthropicUsage(response.Usage)
	}

	log.Debug().
		Str("id", response.ID).
		Str("model", response.Model).
		Str("stop_reason", *stopReason).
		Bool("suppress_thinking", suppressThinking).
		Msg("Converted CIF response to Anthropic format")

	return anthropicResp, nil
}

// anthropicOpenBlock is one content block that has been announced to the client
// with content_block_start but not yet closed with content_block_stop.
type anthropicOpenBlock struct {
	AnthropicIdx int
	BlockType    string
}

type AnthropicStreamState struct {
	MessageStartSent         bool
	NextContentBlockIndex    int
	ContentBlockOpen         bool
	CurrentBlockProviderIdx  int
	CurrentBlockAnthropicIdx int
	CurrentBlockType         string
	SuppressThinkingBlocks   bool
	SuppressedProviderIdx    int
	suppressionActive        bool

	// openBlocks maps a provider-side block index to the Anthropic block it was
	// assigned. Providers interleave deltas for concurrent tool calls (two
	// parallel tool_use blocks stream their arguments in alternating chunks), so
	// a single "currently open block" cursor would route each delta to whichever
	// block happened to be open last — corrupting both. Keeping every open block
	// addressable by its provider index is what makes interleaving safe.
	openBlocks map[int]*anthropicOpenBlock
	// openOrder preserves first-seen provider order so terminal events close
	// blocks deterministically.
	openOrder []int
}

func CreateAnthropicStreamState() *AnthropicStreamState {
	return &AnthropicStreamState{
		CurrentBlockProviderIdx:  -1,
		CurrentBlockAnthropicIdx: -1,
		SuppressedProviderIdx:    -1,
		openBlocks:               make(map[int]*anthropicOpenBlock),
	}
}

// block returns the open block for a provider index, if any.
func (s *AnthropicStreamState) block(providerIdx int) *anthropicOpenBlock {
	if s.openBlocks == nil {
		return nil
	}
	return s.openBlocks[providerIdx]
}

// openBlock registers a newly announced block against its provider index.
func (s *AnthropicStreamState) openBlock(providerIdx, anthropicIdx int, blockType string) {
	if s.openBlocks == nil {
		s.openBlocks = make(map[int]*anthropicOpenBlock)
	}
	if _, exists := s.openBlocks[providerIdx]; !exists {
		s.openOrder = append(s.openOrder, providerIdx)
	}
	s.openBlocks[providerIdx] = &anthropicOpenBlock{AnthropicIdx: anthropicIdx, BlockType: blockType}
	s.syncCurrent(providerIdx, anthropicIdx, blockType)
}

// closeBlock removes a block from the open set.
func (s *AnthropicStreamState) closeBlock(providerIdx int) {
	delete(s.openBlocks, providerIdx)
	for i, idx := range s.openOrder {
		if idx == providerIdx {
			s.openOrder = append(s.openOrder[:i], s.openOrder[i+1:]...)
			break
		}
	}
	s.syncCurrent(-1, -1, "")
}

// closeAll drains every open block in first-seen order.
func (s *AnthropicStreamState) closeAll() []map[string]interface{} {
	var events []map[string]interface{}
	for _, providerIdx := range append([]int(nil), s.openOrder...) {
		if blk := s.openBlocks[providerIdx]; blk != nil {
			events = append(events, map[string]interface{}{
				"type":  "content_block_stop",
				"index": blk.AnthropicIdx,
			})
		}
		delete(s.openBlocks, providerIdx)
	}
	s.openOrder = nil
	s.syncCurrent(-1, -1, "")
	return events
}

// syncCurrent maintains the legacy single-cursor fields. They no longer drive
// delta routing, but ContentBlockOpen remains meaningful ("is anything open?")
// and is relied on by callers and tests.
func (s *AnthropicStreamState) syncCurrent(providerIdx, anthropicIdx int, blockType string) {
	if providerIdx >= 0 {
		s.CurrentBlockProviderIdx = providerIdx
		s.CurrentBlockAnthropicIdx = anthropicIdx
		s.CurrentBlockType = blockType
	} else if len(s.openOrder) == 0 {
		s.CurrentBlockProviderIdx = -1
		s.CurrentBlockAnthropicIdx = -1
		s.CurrentBlockType = ""
	}
	s.ContentBlockOpen = len(s.openBlocks) > 0
}

func ConvertCIFEventToAnthropicSSE(event cif.CIFStreamEvent, state *AnthropicStreamState) ([]map[string]interface{}, error) {
	var events []map[string]interface{}

	switch e := event.(type) {
	case cif.CIFStreamStart:
		state.MessageStartSent = true
		state.NextContentBlockIndex = 0
		state.ContentBlockOpen = false
		state.CurrentBlockProviderIdx = -1
		state.CurrentBlockAnthropicIdx = -1
		state.CurrentBlockType = ""
		state.SuppressedProviderIdx = -1
		state.suppressionActive = false
		state.openBlocks = make(map[int]*anthropicOpenBlock)
		state.openOrder = nil

		messageStart := map[string]interface{}{
			"type": "message_start",
			"message": map[string]interface{}{
				"id":            e.ID,
				"type":          "message",
				"role":          "assistant",
				"model":         e.Model,
				"content":       []interface{}{},
				"stop_reason":   nil,
				"stop_sequence": nil,
				"usage": map[string]interface{}{
					"input_tokens":  0,
					"output_tokens": 0,
				},
			},
		}
		events = append(events, messageStart)

	case cif.CIFContentDelta:
		if state.SuppressThinkingBlocks {
			if e.ContentBlock != nil {
				if _, isThinking := e.ContentBlock.(cif.CIFThinkingPart); isThinking {
					state.SuppressedProviderIdx = e.Index
					state.suppressionActive = true
					return events, nil
				}
			}
			if state.suppressionActive && state.SuppressedProviderIdx == e.Index {
				if _, isThinkingDelta := e.Delta.(cif.ThinkingDelta); isThinkingDelta {
					return events, nil
				}
				state.SuppressedProviderIdx = -1
				state.suppressionActive = false
			}
		}

		if e.ContentBlock != nil {
			blockType := getBlockType(e.ContentBlock)
			if blockType == "" {
				return events, nil
			}

			// Only announce a block the first time this provider index is seen.
			// Some providers (notably Copilot) re-attach the ContentBlock to
			// EVERY delta; re-announcing on each one would shred a single tool
			// call into N blocks, each holding an unparseable JSON fragment.
			existing := state.block(e.Index)
			if existing == nil || existing.BlockType != blockType {
				if existing != nil {
					events = append(events, map[string]interface{}{
						"type":  "content_block_stop",
						"index": existing.AnthropicIdx,
					})
					state.closeBlock(e.Index)
				}

				anthropicIdx := state.NextContentBlockIndex
				state.NextContentBlockIndex++

				startEvent := createContentBlockStartEvent(e.ContentBlock, anthropicIdx)
				if startEvent != nil {
					events = append(events, startEvent)
				}

				state.openBlock(e.Index, anthropicIdx, blockType)
			}
		}

		// Route this delta to the block that owns e.Index — never to whichever
		// block merely happens to be open. Concurrent tool calls interleave
		// their argument deltas, so index-based routing is what keeps each
		// tool's arguments intact.
		target := state.block(e.Index)
		if target == nil {
			return events, nil
		}

		switch d := e.Delta.(type) {
		case cif.TextDelta:
			events = append(events, map[string]interface{}{
				"type":  "content_block_delta",
				"index": target.AnthropicIdx,
				"delta": map[string]interface{}{
					"type": "text_delta",
					"text": d.Text,
				},
			})
		case cif.ThinkingDelta:
			events = append(events, map[string]interface{}{
				"type":  "content_block_delta",
				"index": target.AnthropicIdx,
				"delta": map[string]interface{}{
					"type":     "thinking_delta",
					"thinking": d.Thinking,
				},
			})
		case cif.ToolArgumentsDelta:
			events = append(events, map[string]interface{}{
				"type":  "content_block_delta",
				"index": target.AnthropicIdx,
				"delta": map[string]interface{}{
					"type":         "input_json_delta",
					"partial_json": d.PartialJSON,
				},
			})
		}

		// Copilot delivers the signature separately; cache replay attaches it
		// to the thinking text. Emit it after the text in either case.
		if part, ok := e.ContentBlock.(cif.CIFThinkingPart); ok && part.Signature != nil && *part.Signature != "" {
			events = append(events, map[string]any{
				"type": "content_block_delta", "index": target.AnthropicIdx,
				"delta": map[string]any{"type": "signature_delta", "signature": *part.Signature},
			})
		}

	case cif.CIFContentBlockStop:
		if blk := state.block(e.Index); blk != nil {
			events = append(events, map[string]interface{}{
				"type":  "content_block_stop",
				"index": blk.AnthropicIdx,
			})
			state.closeBlock(e.Index)
		}

	case cif.CIFStreamEnd:
		events = append(events, state.closeAll()...)

		messageDelta := map[string]interface{}{
			"type": "message_delta",
			"delta": map[string]interface{}{
				"stop_reason":   convertStopReasonToAnthropic(e.StopReason),
				"stop_sequence": e.StopSequence,
			},
		}
		if e.Usage != nil {
			usage := anthropicUsage(e.Usage)
			messageDelta["usage"] = map[string]interface{}{
				"output_tokens": usage.OutputTokens,
			}
			if usage.CacheCreationInputTokens != nil {
				messageDelta["usage"].(map[string]interface{})["cache_creation_input_tokens"] = *usage.CacheCreationInputTokens
			}
			if usage.CacheReadInputTokens != nil {
				messageDelta["usage"].(map[string]interface{})["cache_read_input_tokens"] = *usage.CacheReadInputTokens
			}
			if usage.CacheCreation != nil {
				messageDelta["usage"].(map[string]interface{})["cache_creation"] = usage.CacheCreation
			}
		}
		events = append(events, messageDelta)
		events = append(events, map[string]interface{}{"type": "message_stop"})

	case cif.CIFStreamError:
		events = append(events, map[string]interface{}{
			"type": "error",
			"error": map[string]interface{}{
				"type":    e.Error.Type,
				"message": e.Error.Message,
			},
		})
	}

	return events, nil
}

func getBlockType(contentBlock cif.CIFContentPart) string {
	switch contentBlock.(type) {
	case cif.CIFTextPart:
		return "text"
	case cif.CIFThinkingPart:
		return "thinking"
	case cif.CIFToolCallPart:
		return "tool_call"
	default:
		return ""
	}
}

func createContentBlockStartEvent(contentBlock cif.CIFContentPart, index int) map[string]interface{} {
	switch cb := contentBlock.(type) {
	case cif.CIFTextPart:
		return map[string]interface{}{
			"type":  "content_block_start",
			"index": index,
			"content_block": map[string]interface{}{
				"type": "text",
				"text": "",
			},
		}
	case cif.CIFThinkingPart:
		return map[string]interface{}{
			"type":  "content_block_start",
			"index": index,
			"content_block": map[string]interface{}{
				"type":     "thinking",
				"thinking": "",
			},
		}
	case cif.CIFToolCallPart:
		return map[string]interface{}{
			"type":  "content_block_start",
			"index": index,
			"content_block": map[string]interface{}{
				"type":  "tool_use",
				"id":    normalizeAnthropicToolUseID(cb.ToolCallID),
				"name":  cb.ToolName,
				"input": map[string]interface{}{},
			},
		}
	default:
		return nil
	}
}

func normalizeAnthropicToolUseID(id string) string {
	id = strings.TrimSpace(id)
	switch {
	case id == "":
		return "toolu_empty"
	case strings.HasPrefix(id, "toolu_"):
		return id
	case strings.HasPrefix(id, "tooluse_"):
		return "toolu_" + strings.TrimPrefix(id, "tooluse_")
	default:
		return "toolu_" + id
	}
}

func anthropicContentHasToolUse(content []AnthropicContentBlock) bool {
	for _, block := range content {
		if block.Type == "tool_use" {
			return true
		}
	}
	return false
}

// FinalizeAnthropicStream returns the terminal SSE events needed to close a
// stream that ended without a CIFStreamEnd event (e.g. the upstream provider
// dropped the connection, or the provider goroutine closed the event channel
// after an error).
//
// Without this, the proxy simply stops writing bytes mid-stream: the client has
// seen message_start (and possibly an open content block) but never receives
// content_block_stop / message_delta / message_stop, and reports
// "Connection closed mid-response". Emitting a well-formed terminal sequence
// turns an unparseable truncation into a normal, if early, end of turn.
//
// Returns nil when no message_start was ever sent — in that case nothing has
// been committed to the wire and the caller should surface a real HTTP error.
func FinalizeAnthropicStream(state *AnthropicStreamState, stopReason cif.CIFStopReason) []map[string]interface{} {
	if state == nil || !state.MessageStartSent {
		return nil
	}

	var events []map[string]interface{}
	events = append(events, state.closeAll()...)

	events = append(events, map[string]interface{}{
		"type": "message_delta",
		"delta": map[string]interface{}{
			"stop_reason":   convertStopReasonToAnthropic(stopReason),
			"stop_sequence": nil,
		},
		"usage": map[string]interface{}{"output_tokens": 0},
	})
	events = append(events, map[string]interface{}{"type": "message_stop"})

	// Mark the stream as terminated so a later call is a no-op.
	state.MessageStartSent = false
	return events
}

func FormatAnthropicSSEData(eventType string, data interface{}) (string, error) {
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	// Use strings.Builder to avoid the extra string(jsonBytes) copy and the
	// additional allocation from fmt.Sprintf.
	var b strings.Builder
	b.Grow(len("event: ") + len(eventType) + len("\ndata: ") + len(jsonBytes) + len("\n\n"))
	b.WriteString("event: ")
	b.WriteString(eventType)
	b.WriteString("\ndata: ")
	b.Write(jsonBytes)
	b.WriteString("\n\n")
	return b.String(), nil
}

func convertStopReasonToAnthropic(reason cif.CIFStopReason) *string {
	var anthropicReason string
	switch reason {
	case cif.StopReasonEndTurn:
		anthropicReason = "end_turn"
	case cif.StopReasonMaxTokens:
		anthropicReason = "max_tokens"
	case cif.StopReasonToolUse:
		anthropicReason = "tool_use"
	case cif.StopReasonStopSequence:
		anthropicReason = "stop_sequence"
	case cif.StopReasonContentFilter:
		anthropicReason = "content_filter"
	case cif.StopReasonError:
		anthropicReason = "error"
	default:
		anthropicReason = "end_turn"
	}
	return &anthropicReason
}
