// Package copilot provides GitHub Copilot provider implementation
package copilot

import (
	"maps"

	ghservice "omnillm/internal/services/github"
)

func NewGitHubCopilotProvider(instanceID, name string) *GitHubCopilotProvider {
	if name == "" {
		name = "GitHub Copilot"
	}
	return &GitHubCopilotProvider{
		id:           "github-copilot",
		instanceID:   instanceID,
		name:         name,
		baseURL:      "https://api.githubcopilot.com",
		tokenFetcher: ghservice.GetCopilotToken,
	}
}

// Provider interface implementation
func (p *GitHubCopilotProvider) GetID() string         { return p.id }
func (p *GitHubCopilotProvider) GetInstanceID() string { return p.instanceID }
func (p *GitHubCopilotProvider) GetName() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.name
}
func (p *GitHubCopilotProvider) SetName(name string) {
	p.mu.Lock()
	p.name = name
	p.mu.Unlock()
}

// SetInstanceID updates the provider's in-memory instance ID.
// Used by auth-and-create flow to assign the canonical ID after successful auth.
func (p *GitHubCopilotProvider) SetInstanceID(newID string) { p.instanceID = newID }

// CloneForIdentity creates an unpublished provider without refreshing tokens.
// The caller must hold exclusive lifecycle access to the original provider.
func (p *GitHubCopilotProvider) CloneForIdentity(instanceID string) *GitHubCopilotProvider {
	p.mu.RLock()
	clone := &GitHubCopilotProvider{
		id:          p.id,
		instanceID:  instanceID,
		name:        p.name,
		token:       p.token,
		githubToken: p.githubToken,
		accountID:   p.accountID, rejected: p.rejected, login: p.login,
		expiresAt:    p.expiresAt,
		baseURL:      p.baseURL,
		tokenFetcher: p.tokenFetcher,
	}
	clone.shapeCache = maps.Clone(p.shapeCache)
	p.mu.RUnlock()
	return clone
}

// GetBaseURL returns the configured upstream base URL for Copilot API calls.
func (p *GitHubCopilotProvider) GetBaseURL() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.baseURL
}

func (p *GitHubCopilotProvider) publishShapeCache(generation uint64, cache modelShapeCache) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if generation != p.generation || p.rejected {
		return false
	}
	p.shapeCache = cache
	return true
}
