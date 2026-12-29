package routes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"omnillm/internal/cif"
	"omnillm/internal/ingestion"
	"omnillm/internal/lib/affinity"
	"omnillm/internal/lib/approval"
	"omnillm/internal/lib/modelrouting"
	"omnillm/internal/lib/ratelimit"
	"omnillm/internal/lib/responsecache"
	"omnillm/internal/providerdispatch"
	"omnillm/internal/providers/types"
	"omnillm/internal/serialization"
	"omnillm/internal/translation/toolarguments"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

var modelCache = modelrouting.NewModelCache()

type ChatCompletionOptions struct {
	RateLimiter    *ratelimit.RateLimiter
	ManualApproval bool
}

type chatCompletionHandler struct {
	rateLimiter    *ratelimit.RateLimiter
	manualApproval bool
}

func SetupChatCompletionRoutes(router *gin.RouterGroup, options ChatCompletionOptions) {
	handler := newChatCompletionHandler(options)
	router.POST("/chat/completions", handler.handleChatCompletions)
}

func newChatCompletionHandler(options ChatCompletionOptions) *chatCompletionHandler {
	rl := options.RateLimiter
	if rl == nil {
		rl = ratelimit.NewRateLimiter(0, false)
	}

	return &chatCompletionHandler{
		rateLimiter:    rl,
		manualApproval: options.ManualApproval,
	}
}

func (h *chatCompletionHandler) admitGeneration(c *gin.Context) bool {
	// Check rate limits
	if err := h.rateLimiter.CheckAndWait(c.Request.Context()); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false
		}
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": gin.H{
				"message": err.Error(),
				"type":    "rate_limit_exceeded",
			},
		})
		return false
	}

	// Manual approval if enabled
	if h.manualApproval {
		if err := approval.AwaitApproval(); err != nil {
			c.JSON(http.StatusForbidden, gin.H{
				"error": gin.H{
					"message": err.Error(),
					"type":    "request_rejected",
				},
			})
			return false
		}
	}
	return true
}

func (h *chatCompletionHandler) handleChatCompletions(c *gin.Context) {
	requestIDStr := c.GetString("request_id")
	startTime := time.Now()
	if !h.admitGeneration(c) {
		return
	}

	// Parse request body and convert to CIF.
	// json.Valid is omitted: ParseOpenAIChatCompletions calls json.Unmarshal which
	// already validates syntax and returns a clear error, avoiding a double parse pass.
	body, err := readGatewayRequestBody(c.Request.Body)
	if err != nil {
		status, message := gatewayRequestBodyError(err)
		logRequestBodyFailure(c, "openai", err)
		c.JSON(status, gin.H{
			"error": gin.H{
				"message": message,
				"type":    "invalid_request_error",
			},
		})
		return
	}

	canonicalRequest, err := ingestion.ParseOpenAIChatCompletions(body)
	if err != nil {
		log.Error().Err(err).Str("request_id", requestIDStr).Msg("Failed to parse OpenAI request")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"message": parseRequestMessage(err),
				"type":    "invalid_request_error",
			},
		})
		return
	}

	originalModel := prepareCanonicalRequest(c, canonicalRequest, "openai")

	if hit := lookupResponseCache(c, canonicalRequest, requestIDStr); hit != nil {
		if canonicalRequest.Stream {
			if replayOpenAIStreamFromCache(c, hit) {
				logCompletedResponse("openai", requestIDStr, originalModel, hit.Model, "response-cache", true, hit.StopReason, hit.Usage, startTime)
				recordResponseCacheHit(requestIDStr, originalModel, hit.Model, normalizeMeteringClient(c.GetHeader("User-Agent")), "openai", hit.Usage, time.Since(startTime).Milliseconds(), true)
				return
			}
			log.Warn().Str("request_id", requestIDStr).Msg("Cache hit failed to serialize; falling through to upstream")
		} else {
			openaiResp, err := serialization.SerializeToOpenAI(hit)
			if err == nil {
				c.Header(responsecache.BypassHeader, "hit")
				logCompletedResponse("openai", requestIDStr, originalModel, hit.Model, "response-cache", false, hit.StopReason, hit.Usage, startTime)
				recordResponseCacheHit(requestIDStr, originalModel, hit.Model, normalizeMeteringClient(c.GetHeader("User-Agent")), "openai", hit.Usage, time.Since(startTime).Milliseconds(), false)
				c.JSON(http.StatusOK, openaiResp)
				return
			}
			log.Warn().Err(err).Str("request_id", requestIDStr).Msg("Cache hit failed to serialize; falling through to upstream")
		}
	}

	dispatchGeneration(c, canonicalRequest, func(candidate *providerdispatch.Candidate, providerID string) error {
		if candidate.Request.Stream {
			return handleStreamingResponse(c, candidate.Adapter, candidate.Request, requestIDStr, originalModel, providerID, startTime)
		}
		return handleNonStreamingResponse(c, candidate.Adapter, candidate.Request, requestIDStr, originalModel, providerID, startTime)
	})
}

func dispatchGeneration(c *gin.Context, canonicalRequest *cif.CanonicalRequest, handle providerdispatch.CandidateHandler) {
	requestIDStr := c.GetString("request_id")
	providers, releaseProviders, ok := borrowModelProviders(c)
	if !ok {
		return
	}
	defer releaseProviders()

	// Resolve providers for the requested model
	attempts, err := resolveRequestedModelsForRequest(requestIDStr, canonicalRequest.Model, canonicalRequest)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": err.Error(), "type": "invalid_provider_reference"}})
		return
	}
	executor := providerdispatch.NewExecutor(providerdispatch.ApplyGitHubCopilotSingleUpstreamMode, providerdispatch.DefaultUpstreamAPI)
	resolveFailed := false
	lastErr := executor.TryAttempts(
		toDispatchAttempts(attempts),
		canonicalRequest,
		modelCache,
		modelrouting.ProviderResolver(providers),
		func(attempt providerdispatch.Attempt) {
			log.Warn().Str("request_id", requestIDStr).Str("model", attempt.RequestedModel).Msg("No providers available for model attempt")
		},
		func(attempt providerdispatch.Attempt, err error) {
			resolveFailed = true
			log.Error().Err(err).Str("request_id", requestIDStr).Str("model", attempt.RequestedModel).Msg("Failed to resolve providers for model")
		},
		func(candidate *providerdispatch.Candidate, providerID string) error {
			log.Debug().
				Str("request_id", requestIDStr).
				Str("model", candidate.CanonicalModel).
				Str("provider", providerID).
				Msg("Trying provider for request")
			recordAttemptedCandidate(c, providerID, candidate.UpstreamModel)

			if candidate.UpstreamModel != candidate.CanonicalModel {
				log.Debug().Str("request_id", requestIDStr).Str("from", candidate.CanonicalModel).Str("to", candidate.UpstreamModel).Msg("Remapped model name")
			}

			if err := c.Request.Context().Err(); err != nil {
				return providerdispatch.Abort(err)
			}
			err := handle(candidate, providerID)
			if err != nil {
				if c.Request.Context().Err() != nil {
					log.Info().
						Str("request_id", requestIDStr).
						Str("provider", providerID).
						Str("upstream_model", candidate.UpstreamModel).
						Msg("Client canceled request, abandoning failover")
					return providerdispatch.Abort(err)
				}
				if c.Writer.Written() {
					return providerdispatch.Abort(err)
				}
				log.Warn().Err(err).
					Str("request_id", requestIDStr).
					Str("provider", providerID).
					Str("upstream_model", candidate.UpstreamModel).
					Msg("Provider failed, trying next")
			} else {
				affinity.Get().Record(canonicalRequest, candidate.CanonicalModel, providerID)
			}
			return err
		},
	)
	if lastErr == nil || c.Writer.Written() || c.Request.Context().Err() != nil {
		return
	}

	if resolveFailed {
		writeResolveProvidersError(c, lastErr, "provider_error")
		return
	}
	writeProviderFailure(c, "provider_error", lastErr)
}

//nolint:dupl // structurally similar to responses.go but serves different API shape (chat vs responses)
func handleNonStreamingResponse(c *gin.Context, adapter types.ProviderAdapter, canonicalRequest *cif.CanonicalRequest, requestID, originalModel, providerID string, startTime time.Time) error {
	response, err := adapter.Execute(c.Request.Context(), canonicalRequest)
	if err != nil {
		return fmt.Errorf("adapter execute failed: %w", err)
	}

	response = toolarguments.NormalizeResponse(response, canonicalRequest.Tools)

	// Serialize CIF response to OpenAI format
	openaiResp, err := serialization.SerializeToOpenAI(response)
	if err != nil {
		return fmt.Errorf("serialization failed: %w", err)
	}

	logCompletedResponse("openai", requestID, originalModel, response.Model, providerID, false, response.StopReason, response.Usage, startTime)
	recordUsage(requestID, originalModel, response.Model, providerID, normalizeMeteringClient(c.GetHeader("User-Agent")), "openai", response.Usage, time.Since(startTime).Milliseconds(), false, http.StatusOK, "")

	// Populate the exact-match response cache if this request was eligible.
	populateResponseCache(c, canonicalRequest, response)

	c.JSON(http.StatusOK, openaiResp)
	return nil
}

func handleStreamingResponse(c *gin.Context, adapter types.ProviderAdapter, canonicalRequest *cif.CanonicalRequest, requestID, originalModel, providerID string, startTime time.Time) error {
	eventCh, err := adapter.ExecuteStream(c.Request.Context(), canonicalRequest)
	if err != nil {
		if !isClientCanceled(c, err) && shouldFallbackToNonStreaming(err) && allowStreamingFallback(canonicalRequest) {
			log.Warn().Err(err).Str("request_id", requestID).Msg("Streaming request failed before stream start, retrying as non-streaming")
			canonicalRequest.Stream = false
			return handleNonStreamingResponse(c, adapter, canonicalRequest, requestID, originalModel, providerID, startTime)
		}
		return err
	}

	setSSEHeaders(c, true)
	ctx := c.Request.Context()
	eventCh = toolarguments.NormalizeStream(ctx, eventCh, canonicalRequest.Tools)

	// If this request is cache-eligible, accumulate the stream into a
	// CanonicalResponse so it can be stored and replayed on a future hit.
	acc, cacheState := newResponseCacheStreamAccumulator(c)

	state := serialization.CreateOpenAIStreamState()
	flusher, _ := c.Writer.(http.Flusher)
	modelUsed := canonicalRequest.Model

	c.Stream(func(w io.Writer) bool {
		select {
		case <-ctx.Done():
			return false
		case event, ok := <-eventCh:
			if !ok {
				return false
			}

			if acc != nil {
				acc.Observe(event)
			}

			sseData, err := serialization.ConvertCIFEventToOpenAISSE(event, state)
			if err != nil {
				log.Error().Err(err).Str("request_id", requestID).Msg("Failed to convert CIF event to SSE")
				return false
			}

			if sseData != "" {
				flushStreamWriter(w, flusher, sseData)
			}

			if endEvt, isEnd := event.(cif.CIFStreamEnd); isEnd {
				inputTokens := 0
				outputTokens := 0
				if endEvt.Usage != nil {
					inputTokens = endEvt.Usage.InputTokens
					outputTokens = endEvt.Usage.OutputTokens
				}

				log.Info().
					Str("request_id", requestID).
					Str("api_shape", "openai").
					Str("model_requested", originalModel).
					Str("model_used", modelUsed).
					Str("provider", providerID).
					Str("stop_reason", string(endEvt.StopReason)).
					Bool("stream", true).
					Int("input_tokens", inputTokens).
					Int("output_tokens", outputTokens).
					Int64("latency_ms", time.Since(startTime).Milliseconds()).
					Msg("\x1b[32m<--\x1b[0m RESPONSE stream")
				recordUsage(requestID, originalModel, modelUsed, providerID, normalizeMeteringClient(c.GetHeader("User-Agent")), "openai", endEvt.Usage, time.Since(startTime).Milliseconds(), true, http.StatusOK, "")

				populateResponseCacheStream(c, canonicalRequest, acc, cacheState)
				return false
			}

			if _, isErr := event.(cif.CIFStreamError); isErr {
				return false
			}

			return true
		}
	})

	return nil
}

// replayOpenAIStreamFromCache re-emits a cached CanonicalResponse as an OpenAI
// SSE stream, so a streaming client gets a cache hit as a normal (if instant)
// stream. It reuses the production event serializer via synthesized CIF events.
func normalizeCachedToolArguments(response *cif.CanonicalResponse, request *cif.CanonicalRequest) *cif.CanonicalResponse {
	if request == nil {
		return response
	}
	return toolarguments.NormalizeResponse(response, request.Tools)
}

func replayOpenAIStreamFromCache(c *gin.Context, resp *cif.CanonicalResponse) bool {
	state := serialization.CreateOpenAIStreamState()
	var payloads []string
	for _, event := range responsecache.SynthesizeStream(resp) {
		sseData, err := serialization.ConvertCIFEventToOpenAISSE(event, state)
		if err != nil {
			return false
		}
		if sseData != "" {
			payloads = append(payloads, sseData)
		}
	}

	return replayCachedSSE(c, payloads, true)
}
