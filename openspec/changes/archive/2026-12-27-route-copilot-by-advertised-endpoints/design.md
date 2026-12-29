## Context

`internal/providers/copilot/models.go` reduces the catalog to Chat or Responses,
matches endpoint suffixes (including `ws:/responses`), and supplies a built-in
model on discovery failure. `shape.go` and `providerdispatch/executor.go` can
override discovery. Payload, buffering and timeout code also inspect names.
The gateway already validates Messages and builds CIF before resolving routes.

## Goals / Non-Goals

Make every Copilot generation attempt use a supported HTTP path and its wire
format, independent of the identifier. Keep CIF for translation, validation,
metering and response handling. Do not add direct vendor endpoints, WebSocket
support, new credentials or a global family-based router.

## Decisions

1. **Discover, do not infer.** Use the existing authenticated `GET /models`
   refresh lifecycle. Publish immutable endpoint sets and relevant capability
   flags per instance and credential generation. Keep the exact catalog ID
   for dispatch. Match known relative paths exactly, never suffixes or
   catalog-supplied URLs. Clear stale account data on identity replacement.
   Persisted names alone cannot establish protocol support.
2. **Select once per candidate.** Intersect advertised paths with implemented
   protocols that can carry required request features. Prefer native Responses
   for Responses-only semantics such as custom tools; otherwise prefer Messages,
   Responses, then Chat. Use this decision for logging, serialization, timeouts,
   streaming and parsing. Remove forced Chat, static exceptions and automatic
   cross-protocol probes. Retain bounded same-protocol transport retries only
   where already permitted. Do not mutate another candidate's extensions.
3. **Match the wire format.** Messages uses `messages`, separate `system` when
   supplied, `max_tokens` and native content blocks. Responses uses `input`,
   `instructions` and `max_output_tokens` when supplied. Chat uses `messages`
   with role-based instructions and its supported limit field. For translated
   Messages without a limit, use the advertised output limit or report the
   missing required limit. Use protocol defaults and verified capabilities
   for sampling and tool controls, never reasoning or family name heuristics.
   Decode JSON and SSE into CIF including indexed tools, usage and stop events.
4. **Preserve native input safely.** Keep the bounded, validated Messages body
   and protocol headers request-local, outside persisted CIF and logs. Reuse
   the body only for Copilot Messages when it agrees with routing and policy;
   otherwise adjust the resolved model and required policy fields without
   dropping unrelated fields. Build other inputs from CIF. Respect existing
   prompt-cache controls and bypass exact caching before lookup and on write
   when the canonical key misses generation semantics.
5. **Separate protocol headers from authentication.** Use Copilot's own headers
   and JSON content type. Preserve supplied `anthropic-version` and all
   `anthropic-beta` values only for Messages; use a verified Messages version
   when absent. Never copy inbound credentials, workspace identity or arbitrary
   headers. [Anthropic's gateway guide](https://code.claude.com/docs/en/llm-gateway-protocol)
   explains native fidelity, not which beta features Copilot accepts. Surface
   upstream rejections rather than retrying with fields stripped.

## Risks / Trade-offs

An empty list may reflect legacy metadata rather than an unusable model. Guessing
Chat or treating a WebSocket advertisement as HTTP risks sending the wrong
request. After bounded discovery and eligible last-good reuse, return a clear
candidate error and allow ordinary pre-output failover. Cancellation and emitted
output remain terminal. Keep `COPILOT_CLAUDE_TIMEOUT` for compatibility, applying
it by Messages capability instead of identifier.

## Migration Plan

Exercise changing catalogs against fake upstreams first, then compare sanitized
advertised paths with actual paths in credential-gated smoke runs. Document
unsupported metadata and changed endpoint priorities before rollout. No storage
migration is required; rollback restores the prior adapter and dispatch together.
