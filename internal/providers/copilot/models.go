package copilot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"omnillm/internal/ingestion"
	"omnillm/internal/providers/types"
	"omnillm/internal/serialization"
	ghservice "omnillm/internal/services/github"

	"github.com/rs/zerolog/log"
)

func (p *GitHubCopilotProvider) GetHeaders(forVision bool) map[string]string {
	return copilotHeaders(p.GetToken(), forVision)
}

func copilotHeaders(token string, forVision bool) map[string]string {
	headers := map[string]string{
		"Authorization":                       fmt.Sprintf("Bearer %s", token),
		"Content-Type":                        "application/json",
		"Accept":                              "application/json",
		"copilot-integration-id":              "vscode-chat",
		"Editor-Version":                      ghservice.EditorVersion,
		"Editor-Plugin-Version":               ghservice.PluginVersion,
		"User-Agent":                          ghservice.UserAgent,
		"OpenAI-Intent":                       "conversation-panel",
		"X-Github-Api-Version":                ghservice.APIVersion,
		"X-Request-Id":                        generateCopilotRequestID(),
		"X-Vscode-User-Agent-Library-Version": "electron-fetch",
	}

	if forVision {
		headers["copilot-vision-request"] = "true"
	}

	return headers
}

func generateCopilotRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err == nil {
		return hex.EncodeToString(buf)
	}

	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func (p *GitHubCopilotProvider) GetModels() (*types.ModelsResponse, error) {
	var started time.Time
	if debugEnabled() {
		started = time.Now()
	}
	generation := p.CredentialGeneration()
	token, tokenErr := p.currentToken()
	if tokenErr != nil {
		return nil, tokenErr
	}
	if token == "" {
		return nil, fmt.Errorf("provider not authenticated")
	}

	baseURL := p.GetBaseURL()
	if generation != p.CredentialGeneration() {
		return nil, fmt.Errorf("Copilot credentials changed before discovery")
	}
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/models", baseURL), nil)
	if err != nil {
		return nil, fmt.Errorf("create Copilot catalog request: %w", err)
	}
	for k, v := range copilotHeaders(token, false) {
		req.Header.Set(k, v)
	}

	resp, err := copilotHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch Copilot catalog: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Copilot catalog returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Capabilities struct {
				Tokenizer string `json:"tokenizer"`
				Limits    struct {
					MaxContextWindowTokens int `json:"max_context_window_tokens"`
					MaxOutputTokens        int `json:"max_output_tokens"`
				} `json:"limits"`
				Supports struct {
					ToolCalls         bool `json:"tool_calls"`
					ParallelToolCalls bool `json:"parallel_tool_calls"`
					Dimensions        bool `json:"dimensions"`
				} `json:"supports"`
			} `json:"capabilities"`
			SupportedEndpoints []string `json:"supported_endpoints"`
		} `json:"data"`
		Object string `json:"object"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode Copilot catalog: %w", err)
	}
	cache := make(modelShapeCache, len(payload.Data))
	models := make([]types.Model, 0, len(payload.Data))
	for _, model := range payload.Data {
		model.ID = strings.TrimSpace(model.ID)
		if model.ID == "" {
			continue
		}
		profile := modelProfile{id: model.ID, outputLimit: model.Capabilities.Limits.MaxOutputTokens, parallelTools: model.Capabilities.Supports.ParallelToolCalls}
		for _, path := range model.SupportedEndpoints {
			switch path {
			case "/v1/messages":
				profile.messages = true
			case "/responses":
				profile.responses = true
			case "/chat/completions":
				profile.chat = true
			}
		}
		cache[model.ID] = profile
		capabilities := map[string]interface{}{}
		if model.Capabilities.Tokenizer != "" {
			capabilities["tokenizer"] = model.Capabilities.Tokenizer
		}
		if model.Capabilities.Supports.ToolCalls {
			capabilities["function_calling"] = true
		}
		if model.Capabilities.Supports.ParallelToolCalls {
			capabilities["parallel_tool_calls"] = true
		}
		if model.Capabilities.Supports.Dimensions {
			capabilities["embeddings"] = true
		}

		maxTokens := model.Capabilities.Limits.MaxContextWindowTokens
		outputTokens := model.Capabilities.Limits.MaxOutputTokens
		if maxTokens == 0 {
			maxTokens = outputTokens
		}

		models = append(models, types.Model{
			ID:           model.ID,
			Name:         firstNonEmpty(model.Name, model.ID),
			MaxTokens:    maxTokens,
			OutputTokens: outputTokens,
			Provider:     p.instanceID,
			Capabilities: capabilities,
		})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("Copilot catalog contains no models")
	}
	if !p.publishShapeCache(generation, cache) {
		return nil, fmt.Errorf("Copilot credentials changed during discovery")
	}
	if debugEnabled() {
		log.Debug().
			Str("provider", p.instanceID).
			Int("model_count", len(payload.Data)).
			Int64("elapsed_ms", time.Since(started).Milliseconds()).
			Msg("Copilot GetModels live fetch")
	}
	return &types.ModelsResponse{
		Data:   models,
		Object: firstNonEmpty(payload.Object, "list"),
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

// Legacy interface methods
func (p *GitHubCopilotProvider) CreateChatCompletions(payload map[string]interface{}) (map[string]interface{}, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}
	canonicalReq, err := ingestion.ParseOpenAIChatCompletions(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to parse request: %w", err)
	}

	// The legacy entry point does not go through the gateway's catalog resolver.
	if _, err := p.GetModels(); err != nil {
		return nil, err
	}
	adapter := p.GetAdapter().(*CopilotAdapter)
	response, err := adapter.Execute(context.Background(), canonicalReq)
	if err != nil {
		return nil, err
	}

	openaiResp, err := serialization.SerializeToOpenAI(response)
	if err != nil {
		return nil, err
	}

	respBytes, _ := json.Marshal(openaiResp)
	var result map[string]interface{}
	json.Unmarshal(respBytes, &result)

	return result, nil
}

func (p *GitHubCopilotProvider) CreateEmbeddings(payload map[string]interface{}) (map[string]interface{}, error) {
	p.mu.RLock()
	hasToken := p.token != ""
	p.mu.RUnlock()
	if !hasToken {
		return nil, fmt.Errorf("provider not authenticated")
	}

	// Forward to Copilot embeddings endpoint
	reqBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	url := fmt.Sprintf("%s/embeddings", p.GetBaseURL())
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	for k, v := range p.GetHeaders(false) {
		req.Header.Set(k, v)
	}

	resp, err := copilotHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("embeddings API failed with status %d: %s", resp.StatusCode, string(body))
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode embeddings response: %w", err)
	}

	return result, nil
}

func (p *GitHubCopilotProvider) GetUsage() (map[string]interface{}, error) {
	p.mu.RLock()
	githubToken := p.githubToken
	p.mu.RUnlock()
	if githubToken == "" {
		return nil, fmt.Errorf("GitHub token not available")
	}
	return ghservice.GetCopilotUsage(githubToken)
}
