package copilot

import (
	"context"
	"errors"
	"fmt"
	"omnillm/internal/lib/catalogstate"
	"time"

	"omnillm/internal/providers/types"
	ghservice "omnillm/internal/services/github"

	"github.com/rs/zerolog/log"
)

// SetupAuth configures the provider using provided auth options. If a GitHub
// token is supplied, it will be exchanged for a Copilot token immediately.
func (p *GitHubCopilotProvider) SetupAuth(options *types.AuthOptions) error {
	// If a GitHub token is provided directly, use it
	if options != nil && options.GithubToken != "" {
		p.mu.Lock()
		p.githubToken = options.GithubToken
		p.mu.Unlock()
		// Exchange GitHub OAuth token for Copilot token
		if err := p.RefreshToken(); err != nil {
			log.Warn().Err(err).Str("provider", p.instanceID).Msg("Failed to get initial Copilot token from GitHub OAuth")
			return err
		}

		// Fetch user info to get the login
		user, err := ghservice.GetUser(options.GithubToken)
		if err == nil {
			name := ghservice.CopilotProviderName(user)
			p.mu.Lock()
			p.name = name
			p.recordIdentity(user)
			p.mu.Unlock()
			log.Info().Str("provider", p.instanceID).Str("name", name).Msg("GitHub Copilot authenticated")
		}

		return nil
	}

	// If no token provided, device code OAuth is needed but not supported in this blocking context
	// Return error instructing to use InitiateDeviceCodeFlow instead
	return fmt.Errorf("GitHub token required. Use InitiateDeviceCodeFlow endpoint for OAuth")
}

// InitiateDeviceCodeFlow starts the GitHub OAuth device code flow
func (p *GitHubCopilotProvider) InitiateDeviceCodeFlow() (*ghservice.DeviceCodeResponse, error) {
	log.Info().Str("provider", p.instanceID).Msg("Initiating GitHub OAuth device code flow")

	deviceCode, err := ghservice.GetDeviceCode()
	if err != nil {
		return nil, fmt.Errorf("failed to get device code: %w", err)
	}

	log.Info().
		Str("verification_uri", deviceCode.VerificationURI).
		Msg("GitHub OAuth device code generated")

	return deviceCode, nil
}

// PollAndCompleteDeviceCodeFlow polls for the access token after user authorizes
func (p *GitHubCopilotProvider) PollAndCompleteDeviceCodeFlow(deviceCode *ghservice.DeviceCodeResponse) error {
	return p.PollAndCompleteDeviceCodeFlowContext(context.Background(), deviceCode)
}

// PollAndCompleteDeviceCodeFlowContext stops polling when the flow is canceled.
func (p *GitHubCopilotProvider) PollAndCompleteDeviceCodeFlowContext(ctx context.Context, deviceCode *ghservice.DeviceCodeResponse) error {
	log.Info().Str("provider", p.instanceID).Msg("Polling for GitHub access token")

	accessToken, err := ghservice.PollAccessTokenContext(ctx, deviceCode)
	if err != nil {
		return fmt.Errorf("failed to poll access token: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	p.githubToken = accessToken
	p.mu.Unlock()
	log.Info().Str("provider", p.instanceID).Msg("GitHub access token received")

	// Get user info to update the provider name
	user, err := ghservice.GetUser(accessToken)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		log.Warn().Err(err).Msg("Failed to get user info after OAuth")
	} else {
		name := ghservice.CopilotProviderName(user)
		p.mu.Lock()
		p.name = name
		p.recordIdentity(user)
		p.mu.Unlock()
		log.Info().
			Str("instance_id", p.instanceID).
			Str("name", name).
			Msg("GitHub Copilot authenticated via device code")
	}

	// Exchange GitHub token for Copilot token
	if err := p.RefreshToken(); err != nil {
		log.Warn().Err(err).Str("provider", p.instanceID).Msg("Failed to get Copilot token")
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	return nil
}

func (p *GitHubCopilotProvider) recordIdentity(user map[string]any) {
	p.login, _ = user["login"].(string)
	if id, ok := user["id"].(float64); ok && id > 0 {
		p.accountID = fmt.Sprintf("%.0f", id)
	}
}

func (p *GitHubCopilotProvider) CredentialGeneration() uint64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.generation
}

// RecoveryIdentity checks an unpublished candidate without using editable names as identity.
func (p *GitHubCopilotProvider) RecoveryIdentity(candidate *GitHubCopilotProvider) (string, bool, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if candidate.login == "" || candidate.accountID == "" || (p.accountID != "" && p.accountID != candidate.accountID) {
		return "", false, errors.New("GitHub account could not be verified for this provider")
	}
	return candidate.login, p.accountID == "", nil
}

func (p *GitHubCopilotProvider) CommitRecovery(candidate *GitHubCopilotProvider, generation uint64) error {
	return p.commitRecovery(candidate, generation, candidate.SaveToDB)
}

// The caller owns candidate exclusively. Publish only after the durable write succeeds.
func (p *GitHubCopilotProvider) commitRecovery(candidate *GitHubCopilotProvider, generation uint64, save func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if generation != p.generation || candidate.instanceID != p.instanceID || candidate.token == "" || candidate.expiresAt <= time.Now().Unix() || (p.accountID != "" && candidate.accountID != p.accountID) {
		return errors.New("Copilot account changed or expired; start again")
	}
	candidate.name = p.name
	if err := save(); err != nil {
		return errors.New("Failed to save Copilot credentials")
	}
	p.generation++
	p.githubToken, p.token, p.expiresAt, p.baseURL = candidate.githubToken, candidate.token, candidate.expiresAt, candidate.baseURL
	p.rejected, p.accountID, p.login = false, candidate.accountID, candidate.login
	p.publishShapeCache(nil)
	catalogstate.Refresh(p.instanceID)
	return nil
}
