## 1. Validate and approve

- [x] 1.1 Run `bun run spec:validate` (19 passed, 0 failed).
- [x] 1.2 Human approved the validated proposal, spec, design and tasks on 2026-12-28 before implementation.

## 2. Specify coverage in tests

- [x] 2.1 Require all six named fixtures and verify ordered five-turn histories, cache replay and a terminal continuation with no extra tool call.
- [x] 2.2 Test verification records for valid runs and skips, missing or duplicate clients, model-family mismatches, incomplete loops, simulated runs and failed exits. Cover active and archived changes and unrelated diffs.

## 3. Extend verification

- [x] 3.1 Add OpenCode and Grok Build Chat Completions fixtures and apply the Claude Code and Codex CLI family restrictions to client verification, not gateway routing.
- [x] 3.2 Validate sanitized client records in CI for affected diffs and document the evidence format, compatible routes and live prerequisites in contributor guidance.

## 4. Verify

- [x] 4.1 Run deterministic client, gateway and evidence tests. Run bounded isolated live five-call sessions where configured or record the concrete prerequisite missing for each skipped client.
- [x] 4.2 Pass `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`.

After all tasks pass, run `bunx openspec archive extend-coding-agent-verification --yes` and recheck `bun run spec:check`.

All six client histories passed the five-turn, terminal, cache replay and provider checks. The [verification report](../2026-12-28-fix-chat-stream-termination/client-verification.json) records six real CLI passes against a simulated provider (five ordered reads and observed results, terminal answer, exit zero) and six live skips for lack of an authenticated model route.

Bun: 387 passed, 21 skipped, 0 failed. All 40 Go test packages passed with race detection, including a fresh `-count=1` run. An intermittent provider subtitle fixture failure on the first run also reproduced on the unchanged baseline (3 of 140 paired runs with `TestProviderPrefixRouting_NoPrefixUnaffected`).
