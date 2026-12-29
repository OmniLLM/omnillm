package routes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"omnillm/internal/cif"
	"omnillm/internal/ingestion"
	"omnillm/internal/lib/responsecache"
	"omnillm/internal/providerdispatch"
	"omnillm/internal/serialization"
	"omnillm/internal/translation/toolarguments"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

func SetupGeminiRoutes(router *gin.RouterGroup, options ChatCompletionOptions) {
	handler := newChatCompletionHandler(options)
	router.POST("/models/*action", handler.handleGemini)
}

func (h *chatCompletionHandler) handleGemini(c *gin.Context) {
	start := time.Now()
	requestID := c.GetString("request_id")
	path := strings.TrimPrefix(c.Param("action"), "/")
	model, stream := strings.CutSuffix(path, ":streamGenerateContent")
	if !stream {
		var ok bool
		model, ok = strings.CutSuffix(path, ":generateContent")
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"message": "Unknown Gemini action", "code": 404}})
			return
		}
	}
	if alt := c.Query("alt"); alt != "" && ((stream && alt != "sse") || (!stream && alt != "json")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "Unsupported Gemini response format", "code": 400}})
		return
	}
	if !h.admitGeneration(c) {
		return
	}
	body, err := readGatewayRequestBody(c.Request.Body)
	if err != nil {
		status, message := gatewayRequestBodyError(err)
		logRequestBodyFailure(c, "gemini", err)
		c.JSON(status, gin.H{"error": gin.H{"message": message, "code": status, "type": "invalid_request_error"}})
		return
	}
	req, err := ingestion.ParseGemini(body, model, stream)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": parseRequestMessage(err), "code": 400, "type": "invalid_request_error"}})
		return
	}
	setInboundAPIShape(req, "gemini")
	logRequestReceived(c, requestID, "gemini", req)
	client := normalizeMeteringClient(c.GetHeader("User-Agent"))
	if hit := lookupResponseCache(c, req, requestID); hit != nil {
		if data, err := serialization.SerializeToGemini(hit); err == nil {
			c.Header(responsecache.BypassHeader, "hit")
			if stream {
				replayCachedSSE(c, []string{"data: " + string(data) + "\n\n"}, false)
			} else {
				c.Data(http.StatusOK, "application/json", data)
			}
			logCompletedResponse("gemini", requestID, model, hit.Model, "response-cache", stream, hit.StopReason, hit.Usage, start)
			recordResponseCacheHit(requestID, model, hit.Model, client, "gemini", hit.Usage, time.Since(start).Milliseconds(), stream)
			return
		} else {
			log.Warn().Err(err).Str("request_id", requestID).Msg("Cannot serialize cached Gemini response")
		}
	}
	dispatchGeneration(c, req, func(candidate *providerdispatch.Candidate, providerID string) error {
		log.Debug().Str("request_id", requestID).Str("provider", providerID).Str("api_shape", "gemini").
			Str("upstream_api", candidate.UpstreamAPI).Str("upstream_model", candidate.UpstreamModel).Msg("Converted CIF request to upstream model API")
		var response *cif.CanonicalResponse
		var err error
		if stream {
			response, err = streamGemini(c, candidate)
		} else {
			response, err = candidate.Adapter.Execute(c.Request.Context(), candidate.Request)
			if err == nil {
				response = toolarguments.NormalizeResponse(response, req.Tools)
				data, encodeErr := serialization.SerializeToGemini(response)
				if encodeErr != nil {
					return encodeErr
				}
				populateResponseCache(c, req, response)
				c.Data(http.StatusOK, "application/json", data)
			}
		}
		if err != nil {
			return err
		}
		logCompletedResponse("gemini", requestID, model, response.Model, providerID, stream, response.StopReason, response.Usage, start)
		recordUsage(requestID, model, response.Model, providerID, client, "gemini", response.Usage, time.Since(start).Milliseconds(), stream, http.StatusOK, "")
		return nil
	})
}

func streamGemini(c *gin.Context, candidate *providerdispatch.Candidate) (*cif.CanonicalResponse, error) {
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	events, err := candidate.Adapter.ExecuteStream(ctx, candidate.Request)
	if err != nil {
		return nil, err
	}
	events = toolarguments.NormalizeStream(ctx, events, candidate.Request.Tools)
	acc, cacheState := newResponseCacheStreamAccumulator(c)
	var state serialization.GeminiStream
	result := &cif.CanonicalResponse{Model: candidate.UpstreamModel}
	fail := func(err error) (*cif.CanonicalResponse, error) {
		if c.Writer.Written() && ctx.Err() == nil {
			log.Warn().Err(err).Str("request_id", c.GetString("request_id")).Msg("Gemini stream interrupted")
			_, _ = c.Writer.WriteString("data: {\"error\":{\"code\":502,\"status\":\"UNAVAILABLE\",\"message\":\"Upstream stream interrupted\"}}\n\n")
			c.Writer.Flush()
		}
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case event, ok := <-events:
			if !ok {
				return fail(errors.New("Gemini stream closed before completion"))
			}
			if acc != nil {
				acc.Observe(event)
			}
			data, err := state.Convert(event)
			if err != nil {
				return fail(err)
			}
			if len(data) > 0 {
				if !c.Writer.Written() {
					setSSEHeaders(c, false)
				}
				if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
					return nil, err
				}
				c.Writer.Flush()
			}
			switch e := event.(type) {
			case cif.CIFStreamStart:
				if e.Model != "" {
					result.Model = e.Model
				}
			case cif.CIFStreamEnd:
				result.Usage, result.StopReason = e.Usage, e.StopReason
				populateResponseCacheStream(c, candidate.Request, acc, cacheState)
				return result, nil
			}
		}
	}
}
