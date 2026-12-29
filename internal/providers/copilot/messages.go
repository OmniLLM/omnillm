package copilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"omnillm/internal/cif"
)

type nativeMessages struct {
	body           []byte
	model, version string
	beta           []string
}

// SetMessagesInput is only called on a request-bound adapter after validation.
func (a *CopilotAdapter) SetMessagesInput(body []byte, model, version string, beta []string) {
	if a.shape == shapeMessages {
		a.native = &nativeMessages{body: body, model: model, version: version, beta: beta}
	}
}

func (a *CopilotAdapter) messagesBody(request *cif.CanonicalRequest, stream bool) ([]byte, error) {
	req := *request
	req.Model, req.Stream = a.RemapModel(req.Model), stream
	if a.native == nil {
		return buildMessagesPayload(&req, a.profile.outputLimit)
	}
	if req.MaxTokens != nil && *req.MaxTokens <= 0 {
		return nil, errors.New("Copilot Messages requires positive max_tokens")
	}
	raw := a.native.body
	adjust := a.native.model != req.Model || request.Stream != stream || req.MaxTokens == nil
	if !adjust && !bytes.Contains(raw, []byte("cache_control")) && !bytes.Contains(raw, []byte(`"thinking"`)) && !bytes.Contains(raw, []byte(`\u`)) {
		return raw, nil
	}
	var payload map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	payload["model"] = req.Model
	if request.Stream != stream {
		payload["stream"] = stream
	}
	if req.MaxTokens == nil {
		if a.profile.outputLimit <= 0 {
			return nil, errors.New("Copilot Messages requires max_tokens or an advertised output limit")
		}
		payload["max_tokens"] = a.profile.outputLimit
	}
	removedHints := stripMessagesCacheControls(payload)
	if !stripEmptyThinkingPlaceholders(payload) && !removedHints && !adjust {
		return raw, nil
	}
	return json.Marshal(payload)
}

// Claude Code can replay an unsigned, empty thinking block before a tool call.
// Only inspect assistant blocks, never objects embedded in tool arguments.
func stripEmptyThinkingPlaceholders(payload map[string]any) bool {
	messages, _ := payload["messages"].([]any)
	changed := false
	for _, item := range messages {
		msg, _ := item.(map[string]any)
		if msg["role"] != "assistant" {
			continue
		}
		blocks, _ := msg["content"].([]any)
		if len(blocks) < 2 {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(blocks), func(value any) bool {
			b, _ := value.(map[string]any)
			return b["type"] == "thinking" && (b["thinking"] == nil || b["thinking"] == "") &&
				(b["signature"] == nil || b["signature"] == "")
		})
		if len(kept) > 0 && len(kept) != len(blocks) {
			msg["content"] = kept
			changed = true
		}
	}
	return changed
}

func stripMessagesCacheControls(obj map[string]any) bool {
	_, removed := obj["cache_control"]
	delete(obj, "cache_control")
	for _, key := range []string{"tools", "system", "messages", "content"} {
		items, _ := obj[key].([]any)
		for _, item := range items {
			if child, ok := item.(map[string]any); ok {
				removed = stripMessagesCacheControls(child) || removed
			}
		}
	}
	return removed
}

func (a *CopilotAdapter) sendMessages(ctx context.Context, request *cif.CanonicalRequest, stream bool) (io.ReadCloser, error) {
	body, err := a.messagesBody(request, stream)
	if err != nil {
		return nil, fmt.Errorf("encode Copilot Messages: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.provider.GetBaseURL()+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if err := a.setRequestHeaders(req, request); err != nil {
		return nil, err
	}
	version := "2023-06-01"
	if a.native != nil {
		if a.native.version != "" {
			version = a.native.version
		}
		for _, beta := range a.native.beta {
			req.Header.Add("Anthropic-Beta", beta)
		}
	}
	req.Header.Set("Anthropic-Version", version)
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	client, budget := a.generationClient(stream)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		a.logUpstreamTimeout(ctx, request, "messages", budget, time.Since(start), err)
		return nil, fmt.Errorf("Copilot Messages request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err != nil {
			return nil, err
		}
		apiErr := &copilotAPIError{statusCode: resp.StatusCode, body: data}
		if a.native != nil && resp.StatusCode == http.StatusBadRequest {
			var detail struct {
				Error struct {
					Type string `json:"type"`
				} `json:"error"`
			}
			if json.Unmarshal(data, &detail) == nil && detail.Error.Type == "invalid_request_error" {
				return nil, &messagesValidationError{apiErr}
			}
		}
		return nil, apiErr
	}
	return resp.Body, nil
}

type messagesValidationError struct{ *copilotAPIError }

func (*messagesValidationError) InvalidRequest() bool              { return true }
func (*messagesValidationError) NonStreamingFallbackAllowed() bool { return false }
