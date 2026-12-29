## 1. Validate and approve

- [x] 1.1 Run `bun run spec:validate` and resolve all strict validation errors.
- [x] 1.2 Record human approval of the validated proposal, three delta specs, design and tasks before changing code or tests. Approved on 2026-12-27 after strict validation (16/16).

## 2. Reproduce and specify behavior in tests

- [x] 2.1 Reproduce the Gemini CLI 404 and add protected-route tests for both actions, namespaced and virtual models, authentication, limits, errors, cancellation, pre-output failover and cache replay.
- [x] 2.2 Add ingestion and serialization fixtures for ordered content, controls, schemas, explicit and missing call IDs, structured results, streamed arguments, usage and terminal events.
- [x] 2.3 Add deterministic five-call Gemini continuations in JSON and SSE with fake Copilot catalogs for each upstream protocol. Retain coverage for Claude Code, Codex CLI, Droid and Copilot CLI custom-provider mode.

## 3. Implement native Gemini generation

- [x] 3.1 Translate validated Gemini requests and tool histories to CIF with deterministic call/result pairing and explicit errors for inconsistent input.
- [x] 3.2 Serialize canonical output and streamed events to Gemini candidates, including complete function calls, final usage and error handling.
- [x] 3.3 Mount the protected generation routes and reuse provider selection, request limits, cancellation, cache, metering and diagnostics without hardcoding models.
- [x] 3.4 Document Gemini CLI API-key mode, gateway origin, bearer header, model selection and supported scope in both READMEs.

## 4. Verify and archive

- [x] 4.1 Run `go test -race ./internal/ingestion ./internal/serialization ./internal/routes ./internal/server` and confirm no output replay or credential leakage.
- [x] 4.2 Run the actual Gemini CLI against OmniLLM with a loopback upstream. Confirm five distinct native file reads, each result observed before the next call, a terminal continuation and exit zero. Repeat with available existing coding clients.
- [x] 4.3 Run bounded live checks for Gemini CLI, Claude Code, Codex CLI, Droid and Copilot CLI where configured. Record sanitized counts, terminal and exit evidence separately from loopback runs, or concrete skip reasons.
- [x] 4.4 Run `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`. Resolve regressions.

After all checks pass and tasks are complete, run `bunx openspec archive add-gemini-cli-gateway --yes` and verify `bun run spec:check` again.

## Verification evidence

The original Gemini CLI 0.74.1 request returned HTTP 404 without dispatch.
After implementation each real CLI sent six generation requests to OmniLLM
using an isolated workspace and simulated Copilot upstream. The fixture checked
each file marker and call ID before issuing the next read, then verified the
terminal answer appeared in the CLI output.

| Client | Inbound path | Calls / observed results | Terminal answers | Exit |
| --- | --- | --- | --- | --- |
| Gemini CLI | `/v1beta/models/{model}:streamGenerateContent` | 5 / 5 | 1 | 0 |
| Claude Code | `/v1/messages` | 5 / 5 | 1 | 0 |
| Codex CLI | `/v1/responses` | 5 / 5 | 1 | 0 |
| GitHub Copilot CLI custom provider | `/v1/chat/completions` | 5 / 5 | 1 | 0 |

Droid was not installed; its deterministic fixtures ran in the Go suite.
Live inference was skipped for all clients because no authenticated upstream
model was configured. All commands in 4.1 and 4.4 passed (40 Go packages;
383 Bun tests passed, 21 skipped). The Bun fixture repositories used a
process-local signing override.
