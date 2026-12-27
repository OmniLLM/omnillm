## 1. Specification and approval

Human approval received on 2026-12-26 for the proposal, three delta specs,
design and tasks as drafted. Strict validation remains a prerequisite to
implementation. Material changes require renewed approval.

- [x] 1.1 Run `bun run spec:validate` and resolve all strict validation errors.
- [x] 1.2 Record human approval of the proposal, three delta specs, design and tasks before editing code or tests.

## 2. Reproduce and specify wire behavior

- [x] 2.1 Use synthetic IDs and fake catalogs to cover each endpoint, permutations, unknown and WebSocket-only paths, absent metadata, refresh races, identity changes and independent provider failover.
- [x] 2.2 Capture HTTP paths, headers and JSON for the three gateway dialects against each negotiated protocol, streaming and non-streaming. Check raw Messages fidelity, credential isolation, cache safety, token limits and tool history.
- [x] 2.3 Cover timeout budgets, cancellation, transport retries, protocol rejection, single terminal events, and absence of cross-protocol replay. Add deterministic five-call tool continuations for Claude Code, Codex CLI, Droid and GitHub Copilot CLI custom-provider mode, including structured results where supported.

## 3. Implement Copilot negotiation

- [x] 3.1 Publish authenticated endpoint and capability snapshots through existing discovery. Remove fabricated models and name-based fallback paths.
- [x] 3.2 Negotiate once per candidate for dispatch, diagnostics and execution. Remove forced Chat, protocol probes and identifier-based payload, buffering and timeout decisions.
- [x] 3.3 Implement Copilot Messages JSON and SSE execution, validated native request preservation, guarded headers and cache handling, and CIF translation for other inputs and outputs.
- [x] 3.4 Verify Responses and Chat encoders against their respective wire contracts. Document capability selection, unsupported metadata and compatibility changes.

## 4. Verify and archive

- [x] 4.1 Run `go test -race ./internal/providers/copilot ./internal/providerdispatch ./internal/server` and verify captured requests match the negotiated protocol for every route.
- [x] 4.2 Run bounded live checks with available clients and configured models selected from the authenticated catalog. Record sanitized endpoint, at least five sequential native calls with each result observed before the next call, terminal continuation and successful exit, or a concrete skip reason per unavailable client.
- [x] 4.3 Run `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`. Resolve regressions and confirm no Copilot generation decision relies on model identifiers.

After all checks pass and all tasks are checked, run `bunx openspec archive route-copilot-by-advertised-endpoints --yes`.

## Client evidence

Real clients ran against OmniLLM with a synthetic catalog and a loopback Copilot upstream. Each result was observed before the next native call. No authenticated Copilot account or live model route was configured, so these are not live inference results.

| Client | Upstream path | Calls / results | Terminal continuation | Exit |
| --- | --- | --- | --- | --- |
| Claude Code | `/v1/messages` | 5 / 5 | 1 | 0 |
| Codex CLI | `/responses` | 5 / 5 | 1 | 0 |
| GitHub Copilot CLI custom provider | `/chat/completions` | 5 / 5 | 1 | 0 |

Droid's executable was unavailable. Its deterministic five-call fixture ran alongside the other three clients in the streaming and non-streaming gateway matrix.
