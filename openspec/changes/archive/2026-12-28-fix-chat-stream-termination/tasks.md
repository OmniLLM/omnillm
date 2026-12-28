## 1. Validate and approve

- [x] 1.1 Run `bun run spec:validate` with both capability deltas (19 passed, 0 failed).
- [x] 1.2 Human approved the validated proposal, specs, design and tasks on 2026-12-28 before implementation.

## 2. Reproduce stream defects

- [x] 2.1 Add parser regressions for combined final text, reasoning and indexed tool arguments, separate usage, sentinel-only termination, clean EOF after finish, premature EOF, explicit errors, read failure and cancellation.
- [x] 2.2 Exercise Chat Completions, Messages, Responses and Gemini through a loopback Chat upstream. Assert exact output, one terminal outcome, no retry after output and no cached partial answer.

## 3. Correct Chat stream handling

- [x] 3.1 Process deltas before finish reasons and retain terminal usage across OpenAI-compatible, shared and Copilot Chat parsing while retaining provider-specific mappings.
- [x] 3.2 Distinguish successful ends, terminal failures and caller cancellation. Serialize Responses failures without completing pending output or replaying the stream.

## 4. Verify

- [x] 4.1 Run affected provider, serializer and gateway tests with `-race` and compare the original loopback failure cases with separate-frame controls.
- [x] 4.2 Run deterministic five-call continuations for all six clients. Record sanitized live results or concrete skips per client, with Claude-only Claude Code and GPT-only Codex CLI routes.
- [x] 4.3 Pass `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`.

After all tasks pass, run `bunx openspec archive fix-chat-stream-termination --yes` and recheck `bun run spec:check`.

## Client evidence

The six deterministic histories each completed five calls and five associated results, a terminal answer and cache replay. The Claude Code and Codex CLI fixtures used `claude-sonnet-4-6` and `gpt-5.4`, respectively.

Only Copilot CLI was preinstalled. For the follow-up verification, the other five CLIs were downloaded from their official npm distributions into a temporary directory and verified against the published SHA-512 digests.

All six real CLIs ran with isolated homes and workspaces through fresh loopback gateways and a simulated Chat upstream. Each run completed five sequential file reads. The upstream checked the preceding call IDs, arguments and distinct file markers before each next call and the final answer. Each CLI displayed the answer once and exited zero. Grok Build's separate title and summary requests did not issue file reads.

No authenticated inference route was configured. See [client-verification.json](client-verification.json) for the six simulated passes and separate live skips.
