## Context

The OpenAI-compatible parser skips the delta on a terminating choice. The
shared and Copilot Chat parsers return at that point, also losing trailing
usage. None treats a top-level Chat error as a terminal failure. Responses
serialization currently has no branch for a canonical stream error.

## Goals / Non-Goals

**Goals:** Give the three Chat paths the same terminal semantics without
buffering generated content. Preserve indexed arguments, reasoning signatures,
Copilot tool-name restoration, usage, cancellation and existing retry limits.

**Non-Goals:** No new CIF variant, public option, endpoint selection rule,
cache format or rewrite of native Messages, Responses or Gemini upstreams.

## Decisions

- Share the Chat frame handling where the parsers overlap. Handle non-null
  errors before ordinary choices, including usage-only frames. Send deltas
  immediately, then retain the normalized stop reason and latest supplied
  usage. Do not infer success just because a channel closed.
- Emit one end on `[DONE]` or clean EOF after a finish reason. A provider error,
  failed read or premature EOF terminates with one `CIFStreamError` instead.
  A cancelled consumer must not block the producer or trigger a retry. Keep
  diagnostics free of raw frames, secrets and tool payloads.
- Reuse the existing in-band error paths. Map a canonical error to one
  `response.failed` with failed status and available response identity for
  Responses. Do not close pending items as successful or emit a second terminal
  event. Only successful ends qualify for cache population.

## Risks / Trade-offs

- Waiting for `[DONE]` or EOF allows a late error or usage frame to arrive, but
  a provider can stall. Preserve request cancellation rather than adding a
  total timeout to long generations.
- Provider-specific transformations could drift. Compare combined and separate
  frames at each parser and use a loopback upstream through the real routes.

## Migration Plan

Deploy as a gateway correction after regression and compatibility checks.
Rollback is a binary revert; no persistent state changes.
