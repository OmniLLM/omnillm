package copilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"omnillm/internal/cif"
	"omnillm/internal/providers/types"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func debugEnabled() bool {
	return log.Logger.GetLevel() <= zerolog.DebugLevel
}

func logCopilotElapsed(providerID, endpoint, model string, started time.Time, message string) {
	log.Debug().
		Str("provider", providerID).
		Str("endpoint", endpoint).
		Str("model", model).
		Int64("elapsed_ms", time.Since(started).Milliseconds()).
		Msg(message)
}

func (p *GitHubCopilotProvider) GetAdapter() types.ProviderAdapter {
	return &CopilotAdapter{provider: p}
}

// CIF Adapter implementation
func (a *CopilotAdapter) GetProvider() types.Provider {
	return a.provider
}

func (a *CopilotAdapter) Execute(ctx context.Context, request *cif.CanonicalRequest) (*cif.CanonicalResponse, error) {
	if request == nil {
		return nil, errors.New("missing Copilot request")
	}
	a = a.forRequest(request)
	switch a.shape {
	case shapeMessages:
		body, err := a.sendMessages(ctx, request, false)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return parseMessagesResponse(body)
	case shapeResponses:
		return a.executeResponses(ctx, request)
	case shapeChat:
		return a.executeOpenAI(ctx, request)
	default:
		return nil, fmt.Errorf("Copilot model %q has no compatible advertised HTTP endpoint", request.Model)
	}
}

func (a *CopilotAdapter) ExecuteStream(ctx context.Context, request *cif.CanonicalRequest) (<-chan cif.CIFStreamEvent, error) {
	if request == nil {
		return nil, errors.New("missing Copilot request")
	}
	a = a.forRequest(request)
	switch a.shape {
	case shapeMessages:
		body, err := a.sendMessages(ctx, request, true)
		if err != nil {
			return nil, err
		}
		return streamMessages(ctx, body), nil
	case shapeResponses:
		return a.executeResponsesStream(ctx, request)
	case shapeChat:
		return a.executeOpenAIStream(ctx, request)
	default:
		return nil, fmt.Errorf("Copilot model %q has no compatible advertised HTTP endpoint", request.Model)
	}
}

func (a *CopilotAdapter) RemapModel(canonicalModel string) string {
	if a.profile.id != "" {
		return a.profile.id
	}
	return strings.TrimSpace(canonicalModel)
}

func (a *CopilotAdapter) generationClient(stream bool) (*http.Client, time.Duration) {
	if a.profile.messages {
		if stream {
			return copilotClaudeClient, copilotClaudeHeaderTimeout
		}
		return copilotClaudeBoundedClient, copilotClaudeHeaderTimeout
	}
	if stream {
		return copilotChatStreamClient, copilotHTTPClient.Timeout
	}
	return copilotHTTPClient, copilotHTTPClient.Timeout
}

func (a *CopilotAdapter) logUpstreamTimeout(ctx context.Context, request *cif.CanonicalRequest, endpoint string, budget, elapsed time.Duration, err error) {
	if err == nil || !isTimeoutError(err) {
		return
	}

	event := zerolog.Ctx(ctx).Warn().
		Err(err).
		Str("provider", a.provider.GetInstanceID()).
		Str("endpoint", endpoint).
		Int64("timeout_budget_ms", budget.Milliseconds()).
		Int64("elapsed_ms", elapsed.Milliseconds())
	if request != nil {
		event = event.Str("model", request.Model)
	}
	event.Msg("Copilot upstream timed out awaiting response headers")
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return (errors.As(err, &netErr) && netErr.Timeout()) ||
		strings.Contains(strings.ToLower(err.Error()), "client.timeout exceeded")
}

func (a *CopilotAdapter) executeOpenAI(ctx context.Context, request *cif.CanonicalRequest) (*cif.CanonicalResponse, error) {
	return a.executeOpenAIWithRetry(ctx, request, true, true)
}

// logTransportRetry emits the single structured warning that accompanies a
// transient-transport retry. It carries no credentials or request content.
func (a *CopilotAdapter) logTransportRetry(request *cif.CanonicalRequest, endpoint, reason string, statusCode int) {
	event := log.Warn().
		Str("provider", a.provider.GetInstanceID()).
		Str("endpoint", endpoint).
		Str("retry_reason", reason).
		Int("attempt", 2)
	if request != nil {
		event = event.Str("model", request.Model)
	}
	if statusCode > 0 {
		event = event.Int("upstream_status", statusCode)
	}
	event.Msg("Copilot upstream transient transport failure, retrying once")
}

func (a *CopilotAdapter) executeOpenAIWithRetry(ctx context.Context, request *cif.CanonicalRequest, allowAuthRetry, allowTransportRetry bool) (*cif.CanonicalResponse, error) {
	toolNameMapper := newCopilotToolNameMapper(request)
	openaiPayload := a.convertCIFToOpenAI(request, toolNameMapper)
	openaiPayload["stream"] = false

	reqBody, err := json.Marshal(openaiPayload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/chat/completions", a.provider.GetBaseURL())
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	if err := a.setRequestHeaders(req, request); err != nil {
		return nil, err
	}

	started := time.Now()
	client, budget := a.generationClient(false)
	resp, err := client.Do(req)
	elapsed := time.Since(started)
	if debugEnabled() {
		logCopilotElapsed(a.provider.GetInstanceID(), "chat.completions", request.Model, started, "Copilot upstream request completed")
	}
	if err != nil {
		a.logUpstreamTimeout(ctx, request, "chat.completions", budget, elapsed, err)
		if allowTransportRetry {
			if transient, reason := isTransientTransportFailure(err, 0); transient {
				a.logTransportRetry(request, "chat.completions", reason, 0)
				if waitBeforeTransportRetry(ctx) {
					return a.executeOpenAIWithRetry(ctx, request, allowAuthRetry, false)
				}
			}
		}
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		apiErr := &copilotAPIError{statusCode: resp.StatusCode, body: body}
		if allowAuthRetry && a.shouldRetryAfterAuthError(request, apiErr) && a.refreshTokenForRetry("chat.completions") {
			return a.executeOpenAIWithRetry(ctx, request, false, allowTransportRetry)
		}
		if allowTransportRetry {
			if transient, reason := isTransientTransportFailure(nil, resp.StatusCode); transient {
				a.logTransportRetry(request, "chat.completions", reason, resp.StatusCode)
				if waitBeforeTransportRetry(ctx) {
					return a.executeOpenAIWithRetry(ctx, request, allowAuthRetry, false)
				}
			}
		}
		return nil, apiErr
	}

	var openaiResp map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&openaiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return a.convertOpenAIToCIF(openaiResp, toolNameMapper), nil
}

func (a *CopilotAdapter) executeOpenAIStream(ctx context.Context, request *cif.CanonicalRequest) (<-chan cif.CIFStreamEvent, error) {
	return a.executeOpenAIStreamWithRetry(ctx, request, true, true)
}

func (a *CopilotAdapter) executeOpenAIStreamWithRetry(ctx context.Context, request *cif.CanonicalRequest, allowAuthRetry, allowTransportRetry bool) (<-chan cif.CIFStreamEvent, error) {
	toolNameMapper := newCopilotToolNameMapper(request)
	openaiPayload := a.convertCIFToOpenAI(request, toolNameMapper)
	openaiPayload["stream"] = true

	reqBody, err := json.Marshal(openaiPayload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/chat/completions", a.provider.GetBaseURL())
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	if err := a.setRequestHeaders(req, request); err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")

	started := time.Now()
	client, budget := a.generationClient(true)
	resp, err := client.Do(req)
	elapsed := time.Since(started)
	if debugEnabled() {
		logCopilotElapsed(a.provider.GetInstanceID(), "chat.completions-stream", request.Model, started, "Copilot upstream request completed")
	}
	if err != nil {
		a.logUpstreamTimeout(ctx, request, "chat.completions-stream", budget, elapsed, err)
		// Safe to retry: no response body exists yet, so parseOpenAISSE has
		// not started and no stream event can have reached the caller.
		if allowTransportRetry {
			if transient, reason := isTransientTransportFailure(err, 0); transient {
				a.logTransportRetry(request, "chat.completions-stream", reason, 0)
				if waitBeforeTransportRetry(ctx) {
					return a.executeOpenAIStreamWithRetry(ctx, request, allowAuthRetry, false)
				}
			}
		}
		return nil, fmt.Errorf("streaming request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		apiErr := &copilotAPIError{statusCode: resp.StatusCode, body: body}
		if allowAuthRetry && a.shouldRetryAfterAuthError(request, apiErr) && a.refreshTokenForRetry("chat.completions-stream") {
			return a.executeOpenAIStreamWithRetry(ctx, request, false, allowTransportRetry)
		}
		if allowTransportRetry {
			if transient, reason := isTransientTransportFailure(nil, resp.StatusCode); transient {
				a.logTransportRetry(request, "chat.completions-stream", reason, resp.StatusCode)
				if waitBeforeTransportRetry(ctx) {
					return a.executeOpenAIStreamWithRetry(ctx, request, allowAuthRetry, false)
				}
			}
		}
		return nil, apiErr
	}

	// Past this point the SSE goroutine owns the body. Any later failure is
	// reported through the event channel and is deliberately unreachable from
	// the retry path above, which is what guarantees we never replay output
	// the caller has already seen.
	eventCh := make(chan cif.CIFStreamEvent, 64)
	go a.parseOpenAISSE(ctx, resp.Body, eventCh, toolNameMapper)
	return eventCh, nil
}

func (a *CopilotAdapter) shouldRetryAfterAuthError(request *cif.CanonicalRequest, apiErr *copilotAPIError) bool {
	if request != nil &&
		request.Extensions != nil &&
		request.Extensions.DisableAuthRetry != nil &&
		*request.Extensions.DisableAuthRetry {
		return false
	}

	a.provider.mu.RLock()
	defer a.provider.mu.RUnlock()
	return apiErr != nil && apiErr.IsAuthenticationError() && a.provider.githubToken != ""
}

func (a *CopilotAdapter) setRequestHeaders(req *http.Request, request *cif.CanonicalRequest) error {
	token, err := a.provider.currentToken()
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("Copilot provider not authenticated")
	}
	if a.bound && a.generation != a.provider.CredentialGeneration() {
		return errors.New("Copilot credentials changed after endpoint selection")
	}
	for k, v := range copilotHeaders(token, a.requestUsesVision(request)) {
		req.Header.Set(k, v)
	}
	req.Header.Set("X-Initiator", a.requestInitiator(request))
	return nil
}

func (a *CopilotAdapter) requestUsesVision(request *cif.CanonicalRequest) bool {
	if request == nil {
		return false
	}

	for _, message := range request.Messages {
		for _, part := range messageContentParts(message) {
			if _, ok := part.(cif.CIFImagePart); ok {
				return true
			}
		}
	}

	return false
}

func (a *CopilotAdapter) requestInitiator(request *cif.CanonicalRequest) string {
	if request == nil {
		return "user"
	}

	for _, message := range request.Messages {
		switch msg := message.(type) {
		case cif.CIFAssistantMessage:
			if len(msg.Content) > 0 {
				return "agent"
			}
		case cif.CIFUserMessage:
			for _, part := range msg.Content {
				if _, ok := part.(cif.CIFToolResultPart); ok {
					return "agent"
				}
			}
		}
	}

	return "user"
}

func messageContentParts(message cif.CIFMessage) []cif.CIFContentPart {
	switch msg := message.(type) {
	case cif.CIFUserMessage:
		return msg.Content
	case cif.CIFAssistantMessage:
		return msg.Content
	default:
		return nil
	}
}

func (a *CopilotAdapter) refreshTokenForRetry(endpoint string) bool {
	if err := a.provider.RefreshToken(); err != nil {
		log.Warn().
			Err(err).
			Str("provider", a.provider.GetInstanceID()).
			Str("endpoint", endpoint).
			Msg("Failed to refresh Copilot token after upstream auth error")
		return false
	}

	log.Info().
		Str("provider", a.provider.GetInstanceID()).
		Str("endpoint", endpoint).
		Msg("Refreshed Copilot token after upstream auth error, retrying request")
	return true
}
