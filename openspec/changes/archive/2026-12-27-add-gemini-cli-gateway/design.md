## Context

`internal/server/server.go` mounts protected generation handlers at `/` and
`/v1`. `internal/providers/google` implements the opposite direction from the
one required: CIF to Google requests and Google SSE to CIF. The recorded CLI
failure occurred before provider selection, not in Copilot negotiation.

## Goals / Non-Goals

Support the native Gemini CLI API-key generation flow through the same gateway
as other coding clients. Do not proxy Google account services, implement remote
file fetching, add provider credentials, or emulate the entire Google API.
The scope is a single candidate and client-executed function tools.

## Decisions

1. **Protected route, not a URL rewrite.** Mount POST `/v1beta/models/*action`
   under existing authentication and the shared proxy limiter. Match only the
   two exact terminal action suffixes, preserving slashes and colons within
   the model ID. Reject empty identifiers and unknown actions before dispatch.
   Support SSE via `alt=sse`; reject unsupported explicit stream formats.
   Use Gemini CLI's `security.auth.selectedType=gemini-api-key`,
   `GOOGLE_GEMINI_BASE_URL` set to the gateway origin without `/v1`,
   `GEMINI_API_KEY` set to the gateway credential and
   `GEMINI_API_KEY_AUTH_MECHANISM=bearer`. No query keys or global auth changes.
2. **Translate directly through CIF.** Use the bounded request reader and typed
   Gemini content parts rather than converting through an OpenAI HTTP handler.
   Map `model` turns to assistant turns, keep ordered system and user content,
   distinguish omitted controls, and normalize Gemini schema type names without
   changing user data. Handle both forms of declaration schema and supported
   function-calling modes. Reject incompatible required features explicitly.
3. **Keep call state within the supplied conversation.** Match explicit IDs
   first; for ID-less history allocate stable unique IDs by turn and part and
   pair results in outstanding same-name order. Preserve object results and
   their compact JSON fallback, including errors. Never execute tools on the
   gateway. Use existing schema-aware argument normalization before emission.
4. **Reuse generation policy.** Route through existing model resolution,
   provider leases and candidate execution, not the Google provider directly.
   Preserve rate limits, request cancellation, pre-output failover, metering,
   affinity and exact-cache controls. Use canonical cache entries only when
   all semantics are represented and serialize hits back into Gemini format.
5. **One output dialect.** Serialize text and complete calls as Gemini model
   parts. Flush text as available; assemble fragmented arguments by block,
   preserving order and rejecting malformed final JSON. Send one final finish
   reason and known usage. Before commitment use structured HTTP errors;
   after commitment send an SSE error and stop. Never cache partial streams.

## Risks / Trade-offs

- The SDK may add fields or omit IDs. Exercise real CLI traffic and sanitized
  fixtures, including repeated names and parallel calls. Reject ambiguous
  histories rather than guessing across turns.
- Provider-specific features are not interchangeable. Preserve supported
  canonical signatures where applicable, never fabricate reasoning signatures,
  and do not claim full Google feature parity.
- An upstream may retry internally. Verify no replay after output or cancellation
  and log only diagnostic metadata, not request bodies, tool values or keys.

## Migration Plan

The routes are additive. Document the verified client settings and model selection
using `/v1/models`. Verify with isolated loopback fixtures first and opt-in live
models where available. Rollback removes the new dialect; no data migration or
changes to other clients' configuration are needed.
