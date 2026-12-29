package copilot

import (
	"context"
	"io"

	"omnillm/internal/cif"
	"omnillm/internal/providers/shared"
)

func (a *CopilotAdapter) parseOpenAISSE(ctx context.Context, body io.ReadCloser, eventCh chan cif.CIFStreamEvent, toolNameMapper *copilotToolNameMapper) {
	shared.ParseOpenAISSEWithToolNames(ctx, body, eventCh, toolNameMapper.fromUpstream)
}
