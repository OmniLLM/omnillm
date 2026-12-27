// Package copilot contains shared types for the GitHub Copilot provider
package copilot

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"omnillm/internal/providers/shared"
	ghservice "omnillm/internal/services/github"

	"golang.org/x/sync/singleflight"
)

// Shared HTTP clients. Ordinary calls keep a short total budget. Messages
// and /responses get reasoning-sized response-header budgets, and
// streaming bodies remain unbounded after headers arrive.
var (
	copilotHTTPClient = shared.DefaultHTTPClient(
		shared.TimeoutFromEnv("COPILOT_HTTP_TIMEOUT", shared.DefaultRequestTimeout))
	copilotClaudeHeaderTimeout = shared.TimeoutFromEnv("COPILOT_CLAUDE_TIMEOUT", shared.DefaultResponsesTimeout)
	copilotClaudeClient        = shared.DefaultResponseHeaderClient(copilotClaudeHeaderTimeout)
	copilotClaudeBoundedClient = shared.DefaultBoundedResponseHeaderClient(copilotClaudeHeaderTimeout, copilotClaudeHeaderTimeout)
	copilotChatStreamClient    = shared.DefaultResponseHeaderClient(copilotHTTPClient.Timeout)
	// copilotResponsesClient is used for POST /responses only.
	copilotResponsesClient = shared.DefaultHTTPClient(
		shared.TimeoutFromEnv("COPILOT_RESPONSES_TIMEOUT", shared.DefaultResponsesTimeout))
	copilotStreamClient = shared.DefaultStreamClient()
)

// copilotResponsesBudget reports the configured timeout for /responses calls.
func copilotResponsesBudget() time.Duration {
	return copilotResponsesClient.Timeout
}

type GitHubCopilotProvider struct {
	// mu guards the mutable auth fields (token, githubToken, expiresAt, name)
	// which are read on every request via GetToken/GetHeaders and written by
	// RefreshToken/LoadFromDB/SetupAuth. A single *GitHubCopilotProvider is
	// shared across all concurrent requests by the registry, so these accesses
	// must be synchronized.
	mu           sync.RWMutex
	id           string
	instanceID   string
	name         string
	token        string // short-lived Copilot API token
	githubToken  string // long-lived GitHub OAuth token
	generation   uint64
	rejected     bool
	accountID    string
	login        string
	expiresAt    int64 // Copilot token expiry (unix timestamp)
	baseURL      string
	tokenFetcher func(string) (*ghservice.CopilotTokenResponse, error)
	// refreshGroup collapses concurrent token refreshes into a single upstream
	// call (thundering-herd protection): when many requests find the token
	// expired at once, only one performs the exchange and the rest wait for it.
	refreshGroup singleflight.Group
	shapeCache   modelShapeCache // guarded by mu along with the credential generation
}

type CopilotAdapter struct {
	provider   *GitHubCopilotProvider
	profile    modelProfile
	shape      copilotAPIShape
	generation uint64
	bound      bool
	native     *nativeMessages
}

const (
	copilotMaxUserIDLength   = 64
	copilotMaxToolNameLength = 64
)

// copilotAPIShape identifies which upstream wire format to use for a model.
type copilotAPIShape string

const (
	shapeChat      copilotAPIShape = "chat_completions" // POST /chat/completions
	shapeResponses copilotAPIShape = "responses"        // POST /responses
	shapeMessages  copilotAPIShape = "messages"         // POST /v1/messages
)

type modelProfile struct {
	id                        string
	chat, responses, messages bool
	outputLimit               int
	parallelTools             bool
}

type modelShapeCache map[string]modelProfile

var copilotToolNamePattern = regexp.MustCompile(`[^A-Za-z0-9_-]`)

type copilotAPIError struct {
	statusCode int
	body       []byte
}

func (e *copilotAPIError) Error() string {
	return fmt.Sprintf("API request failed with status %d: %s", e.statusCode, string(e.body))
}

func (e *copilotAPIError) StatusCode() int {
	if e == nil {
		return 0
	}
	return e.statusCode
}

func (e *copilotAPIError) IsAuthenticationError() bool {
	if e == nil {
		return false
	}
	if e.statusCode == http.StatusUnauthorized || e.statusCode == http.StatusForbidden {
		return true
	}

	body := strings.ToLower(string(e.body))
	return strings.Contains(body, "token expired") || strings.Contains(body, "unauthorized")
}

type copilotToolNameMapper struct {
	upstreamByCanonical map[string]string
	canonicalByUpstream map[string]string
}
