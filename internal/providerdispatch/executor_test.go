package providerdispatch

import (
	"testing"

	"omnillm/internal/cif"
	"omnillm/internal/providers/copilot"
	"omnillm/internal/providers/types"
)

type otherProvider struct{ types.Provider }

func (otherProvider) GetID() string { return "other" }

func TestApplyGitHubCopilotSingleUpstreamMode_NonCopilotProviderUntouched(t *testing.T) {
	req := &cif.CanonicalRequest{Model: "opaque"}
	ApplyGitHubCopilotSingleUpstreamMode(otherProvider{}, req)
	if req.Extensions != nil {
		t.Fatalf("modified another provider's extensions: %+v", req.Extensions)
	}
}

func TestCopilotCandidateDoesNotForceProtocolOrMutateNextAttempt(t *testing.T) {
	executor := NewExecutor(ApplyGitHubCopilotSingleUpstreamMode, DefaultUpstreamAPI)
	for _, inbound := range []string{"anthropic", "responses", "openai"} {
		t.Run(inbound, func(t *testing.T) {
			req := &cif.CanonicalRequest{Model: "opaque", Extensions: &cif.Extensions{InboundAPIShape: &inbound}}
			candidate, err := executor.BuildCandidate(copilot.NewGitHubCopilotProvider("first", ""), req)
			if err != nil {
				t.Fatal(err)
			}
			ext := candidate.Request.Extensions
			if ext.ForceChatCompletions != nil || ext.DisableAuthRetry == nil || !*ext.DisableAuthRetry ||
				ext.DisableStreamingFallback == nil || !*ext.DisableStreamingFallback {
				t.Fatalf("unexpected Copilot flags: %+v", ext)
			}
			if req.Extensions.DisableAuthRetry != nil || req.Extensions.DisableStreamingFallback != nil || req.Extensions.ForceChatCompletions != nil {
				t.Fatalf("flags leaked to another attempt: %+v", req.Extensions)
			}
		})
	}
}
