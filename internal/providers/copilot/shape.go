package copilot

import (
	"strings"

	"omnillm/internal/cif"
	"omnillm/internal/providers/types"
)

// BindRequest freezes a single catalog decision for logging, execution and retries.
func (a *CopilotAdapter) BindRequest(request *cif.CanonicalRequest) types.ProviderAdapter {
	return a.forRequest(request)
}

func (a *CopilotAdapter) forRequest(request *cif.CanonicalRequest) *CopilotAdapter {
	if a.bound {
		return a
	}
	p := a.provider
	p.mu.RLock()
	profile := p.shapeCache[strings.TrimSpace(request.Model)]
	generation := p.generation
	p.mu.RUnlock()
	return &CopilotAdapter{provider: p, profile: profile, shape: profile.selectShape(request), generation: generation, bound: true}
}

func (a *CopilotAdapter) UpstreamAPI(request *cif.CanonicalRequest, _ string) string {
	return string(a.forRequest(request).shape)
}

func (p modelProfile) selectShape(request *cif.CanonicalRequest) copilotAPIShape {
	if requiresResponses(request) {
		if p.responses {
			return shapeResponses
		}
		return ""
	}
	if p.messages {
		return shapeMessages
	}
	if p.responses {
		return shapeResponses
	}
	if p.chat {
		return shapeChat
	}
	return ""
}

func requiresResponses(request *cif.CanonicalRequest) bool {
	if request.PreviousResponseID != nil && *request.PreviousResponseID != "" {
		return true
	}
	for _, tool := range request.Tools {
		if tool.ToolKind == cif.CIFToolKindCustom {
			return true
		}
	}
	for _, message := range request.Messages {
		for _, part := range messageContentParts(message) {
			switch v := part.(type) {
			case cif.CIFToolCallPart:
				if v.ToolKind == cif.CIFToolKindCustom {
					return true
				}
			case cif.CIFToolResultPart:
				if v.ToolKind == cif.CIFToolKindCustom {
					return true
				}
			}
		}
	}
	return false
}
