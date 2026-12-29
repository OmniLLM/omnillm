package copilot

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"omnillm/internal/database"
	"omnillm/internal/lib/catalogstate"
	ghservice "omnillm/internal/services/github"

	"github.com/rs/zerolog/log"
)

// SetGitHubToken sets the long-lived GitHub OAuth token (used for Copilot token refresh)
func (p *GitHubCopilotProvider) SetGitHubToken(token string) {
	p.mu.Lock()
	if p.githubToken != token {
		p.token, p.expiresAt = "", 0
	}
	p.shapeCache = nil
	p.githubToken = token
	p.generation++
	p.rejected = false
	catalogstate.Invalidate(p.instanceID)
	p.mu.Unlock()
}

func (p *GitHubCopilotProvider) GetToken() string {
	token, _ := p.currentToken()
	return token
}

func (p *GitHubCopilotProvider) ReauthRequired() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.rejected
}

func (p *GitHubCopilotProvider) currentToken() (string, error) {
	p.mu.RLock()
	githubToken := p.githubToken
	token := p.token
	expiresAt := p.expiresAt
	rejected := p.rejected
	p.mu.RUnlock()

	if githubToken == "" {
		if expiresAt > 0 && time.Now().Unix() >= expiresAt {
			return "", errors.New("Copilot token expired")
		}
		return token, nil
	}

	needsRefresh := rejected || token == "" || expiresAt == 0 || time.Now().Unix() > expiresAt-300
	if !needsRefresh {
		return token, nil
	}

	var refreshStart time.Time
	if debugEnabled() {
		refreshStart = time.Now()
	}
	if err := p.RefreshToken(); err != nil {
		log.Warn().Err(err).Str("provider", p.instanceID).Msg("Failed to auto-refresh Copilot token")
		if errors.Is(err, ghservice.ErrCredentialsRejected) {
			return "", ghservice.ErrCredentialsRejected
		}
		if expiresAt <= time.Now().Unix() {
			token = ""
		}
		return token, errors.New("Copilot token renewal temporarily unavailable; retry later")
	}
	if debugEnabled() {
		log.Debug().
			Str("provider", p.instanceID).
			Bool("needs_refresh", needsRefresh).
			Int64("elapsed_ms", time.Since(refreshStart).Milliseconds()).
			Msg("Copilot GetToken refresh path")
	}

	p.mu.RLock()
	token = p.token
	p.mu.RUnlock()
	return token, nil
}

func (p *GitHubCopilotProvider) RefreshToken() error {
	p.mu.RLock()
	githubToken := p.githubToken
	fetcher := p.tokenFetcher
	generation := p.generation
	instanceID := p.instanceID
	p.mu.RUnlock()

	if githubToken == "" {
		log.Debug().Str("provider", instanceID).Msg("No GitHub token available for refresh")
		return nil
	}
	if fetcher == nil {
		fetcher = ghservice.GetCopilotToken
	}

	// Collapse concurrent refreshes into a single upstream exchange
	// (thundering-herd protection): when many requests find the token expired
	// at once, only one performs the exchange and the rest wait for its result.
	_, err, _ := p.refreshGroup.Do(fmt.Sprintf("%s:%d", instanceID, generation), func() (interface{}, error) {
		copilotToken, err := fetcher(githubToken)
		if err != nil {
			p.mu.Lock()
			if p.generation == generation && errors.Is(err, ghservice.ErrCredentialsRejected) {
				p.rejected = true
			}
			p.mu.Unlock()
			return nil, fmt.Errorf("failed to refresh Copilot token: %w", err)
		}

		// Enterprise Copilot seats serve from an account-specific API host
		// (e.g. https://api.enterprise.githubcopilot.com) advertised in the
		// token exchange's endpoints.api field. Personal seats return the
		// public host. Adopt whatever the exchange reports so enterprise seats
		// route correctly instead of hitting the hardcoded public host and
		// failing every request.
		p.mu.Lock()
		if generation != p.generation {
			p.mu.Unlock()
			return nil, errors.New("Copilot credentials changed")
		}
		p.rejected = false
		p.token = copilotToken.Token
		p.expiresAt = copilotToken.ExpiresAt
		oldBaseURL := p.baseURL
		newBaseURL := oldBaseURL
		if api := strings.TrimSpace(copilotToken.Endpoints.API); api != "" && api != oldBaseURL {
			p.baseURL = api
			newBaseURL = api
		}
		p.mu.Unlock()

		if newBaseURL != oldBaseURL {
			log.Info().
				Str("provider", instanceID).
				Str("old_base_url", oldBaseURL).
				Str("new_base_url", newBaseURL).
				Msg("Copilot upstream API host updated from token exchange")
		}

		log.Info().Str("provider", instanceID).Msg("Copilot token refreshed")
		return nil, nil
	})
	return err
}

// LoadFromDB loads saved tokens from the database
func (p *GitHubCopilotProvider) LoadFromDB() error {
	defer catalogstate.Invalidate(p.instanceID)
	tokenStore := database.NewTokenStore()
	record, err := tokenStore.Get(p.instanceID)
	if err != nil {
		return fmt.Errorf("failed to load token: %w", err)
	}
	if record == nil {
		return nil // no saved token
	}

	var tokenData map[string]interface{}
	if err := json.Unmarshal([]byte(record.TokenData), &tokenData); err != nil {
		return fmt.Errorf("failed to parse token data: %w", err)
	}

	p.mu.Lock()
	p.generation++
	p.shapeCache = nil
	p.accountID, _ = tokenData["github_account_id"].(string)
	if gt, ok := tokenData["github_token"].(string); ok {
		p.githubToken = gt
	}
	if ct, ok := tokenData["copilot_token"].(string); ok {
		p.token = ct
	}
	if ea, ok := tokenData["expires_at"].(float64); ok {
		p.expiresAt = int64(ea)
	}
	if p.name == "" {
		if name, ok := tokenData["name"].(string); ok && name != "" {
			p.name = name
		}
	}

	refresh := p.githubToken != "" && (p.token == "" || time.Now().Unix() > p.expiresAt-300)
	p.mu.Unlock()
	if refresh {
		if err := p.RefreshToken(); err != nil {
			log.Warn().Err(err).Str("provider", p.instanceID).Msg("Failed to refresh token on load")
		}
	}

	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.token != "" {
		log.Info().Str("provider", p.instanceID).Msg("Loaded saved token")
	}

	return nil
}

// SaveToDB saves the GitHub OAuth token and Copilot API token to database
func (p *GitHubCopilotProvider) SaveToDB() error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	tokenStore := database.NewTokenStore()
	tokenData := map[string]interface{}{
		"github_token":      p.githubToken,
		"github_account_id": p.accountID,
		"copilot_token":     p.token,
		"expires_at":        p.expiresAt,
		"name":              p.name,
	}

	return tokenStore.Save(p.instanceID, tokenData)
}
