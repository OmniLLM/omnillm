package copilot

import (
	"errors"
	gh "omnillm/internal/services/github"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryRenewalFailure(t *testing.T) {
	for _, failure := range []error{gh.ErrCredentialsRejected, errors.New("temporary upstream private detail")} {
		p := NewGitHubCopilotProvider("one", "One")
		p.githubToken, p.token, p.expiresAt = "old", "expired", 1
		calls := 0
		p.tokenFetcher = func(string) (*gh.CopilotTokenResponse, error) { calls++; return nil, failure }
		_, err := p.GetModels()
		if err == nil || strings.Contains(err.Error(), "private") || calls != 1 || p.ReauthRequired() != (failure == gh.ErrCredentialsRejected) {
			t.Fatalf("unexpected discovery outcome: %v, %d calls", err, calls)
		}
		p.tokenFetcher = func(string) (*gh.CopilotTokenResponse, error) {
			p.SetGitHubToken("new")
			return nil, gh.ErrCredentialsRejected
		}
		_ = p.RefreshToken()
		if p.ReauthRequired() {
			t.Fatal("old rejection poisoned replacement")
		}
	}
}

func TestRecoveryCommitFailure(t *testing.T) {
	p := NewGitHubCopilotProvider("one", "Original")
	p.githubToken = "before"
	staged := NewGitHubCopilotProvider("one", "Other")
	staged.githubToken, staged.token, staged.expiresAt = "after", "valid", time.Now().Unix()+3600
	staged.login = "one"
	err := p.commitRecovery(staged, 0, func() error { return errors.New("write failed") })
	if err == nil || p.githubToken != "before" || p.name != "Original" {
		t.Fatal("failed commit published credentials")
	}
}
