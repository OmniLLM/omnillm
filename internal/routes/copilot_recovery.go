package routes

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"omnillm/internal/providers/copilot"
	"omnillm/internal/registry"
)

// Guarded by activeAuthFlowMu. Legacy status consumers must not consume this attempt.
var currentRecovery *copilotRecovery

type copilotRecovery struct {
	target, candidate      *copilot.GitHubCopilotProvider
	generation             uint64
	status, login, message string
	deadline               time.Time
	cancel                 context.CancelFunc
	release                func()
}

func deviceBusy() bool {
	return currentRecovery != nil || (activeAuthFlow != nil && (activeAuthFlow.Status == "pending" || activeAuthFlow.Status == "awaiting_user"))
}

func (r *copilotRecovery) finish(status, message string) {
	if currentRecovery != r {
		return
	}
	r.status, r.message = status, message
	currentRecovery = nil
	r.cancel()
	r.release()
	r.target, r.candidate = nil, nil
}

func (r *copilotRecovery) commit() {
	if currentRecovery != r {
		return
	}
	if !time.Now().Before(r.deadline) {
		r.finish("expired", "GitHub login expired. Try again.")
		return
	}
	if err := r.target.CommitRecovery(r.candidate, r.generation); err != nil {
		r.finish("error", err.Error())
		return
	}
	r.finish("complete", "")
}

func startCopilotRecovery(c *gin.Context, id string) {
	provider, release, err := registry.GetProviderRegistry().BorrowProvider(id)
	if err != nil {
		c.JSON(409, gin.H{"error": "Provider unavailable. Try again."})
		return
	}
	target, ok := provider.(*copilot.GitHubCopilotProvider)
	activeAuthFlowMu.Lock()
	if !ok || deviceBusy() {
		activeAuthFlowMu.Unlock()
		release()
		c.JSON(409, gin.H{"error": "Another device login is in progress. Finish or cancel it first."})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	candidate := copilot.NewGitHubCopilotProvider(id, "")
	r := &copilotRecovery{target: target, candidate: candidate, generation: target.CredentialGeneration(), status: "pending", cancel: cancel, release: release}
	currentRecovery = r
	activeAuthFlowMu.Unlock()
	code, err := candidate.InitiateDeviceCodeFlow()
	activeAuthFlowMu.Lock()
	defer activeAuthFlowMu.Unlock()
	if err != nil || code.ExpiresIn <= 0 || code.UserCode == "" || code.DeviceCode == "" || code.VerificationURI != "https://github.com/login/device" {
		r.finish("error", "GitHub device login unavailable")
		c.JSON(502, gin.H{"error": r.message})
		return
	}
	ttl := min(time.Duration(code.ExpiresIn)*time.Second, 10*time.Minute)
	r.deadline = time.Now().Add(ttl)
	flowID, err := newProviderLoginFlow(providerLoginFlow{Kind: "copilot-recovery", ProviderID: id, Recovery: r})
	if err != nil {
		r.finish("error", "Cannot start login")
		c.JSON(500, gin.H{"error": r.message})
		return
	}
	time.AfterFunc(ttl, func() {
		activeAuthFlowMu.Lock()
		r.finish("expired", "GitHub login expired. Try again.")
		activeAuthFlowMu.Unlock()
		providerLoginFlows.Lock()
		delete(providerLoginFlows.values, flowID)
		providerLoginFlows.Unlock()
	})
	go func() {
		err := candidate.PollAndCompleteDeviceCodeFlowContext(ctx, code)
		activeAuthFlowMu.Lock()
		defer activeAuthFlowMu.Unlock()
		if currentRecovery != r {
			return
		}
		if err != nil {
			r.finish("error", "GitHub authorization failed or expired. Try again.")
			return
		}
		login, confirm, err := target.RecoveryIdentity(candidate)
		if err != nil {
			r.finish("error", err.Error())
			return
		}
		if confirm {
			r.status, r.login = "confirm", login
			return
		}
		r.commit()
	}()
	c.JSON(http.StatusAccepted, gin.H{"status": "pending", "provider_id": id, "is_new": false, "flow_id": flowID, "authorization_url": code.VerificationURI, "user_code": code.UserCode})
}

func handleCopilotRecoveryConfirm(c *gin.Context) {
	id := c.Param("flow_id")
	providerLoginFlows.Lock()
	flow := providerLoginFlows.values[id]
	providerLoginFlows.Unlock()
	activeAuthFlowMu.Lock()
	defer activeAuthFlowMu.Unlock()
	r := flow.Recovery
	if r == nil || currentRecovery != r || r.status != "confirm" || time.Now().After(flow.ExpiresAt) {
		c.JSON(409, gin.H{"error": "Login no longer awaiting confirmation"})
		return
	}
	r.commit()
	c.JSON(200, gin.H{"status": r.status, "provider_id": flow.ProviderID, "is_new": false, "error": r.message})
}
