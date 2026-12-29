# Contributing to OmniLLM

OmniLLM uses OpenSpec for mandatory spec-driven development. Current behavior is defined under `openspec/specs/`; other documentation is explanatory or historical.

## Required workflow

1. Run `bunx openspec new change <change-id>`.
2. Write `proposal.md` and identify every affected capability.
3. Write delta specs with normative requirements and testable scenarios.
4. Write `design.md` for cross-capability work, provider additions, or changes to public APIs, CIF, routing, persistence, or security.
5. Write `tasks.md`, placing specification and test work before implementation.
6. Run `bun run spec:validate` and obtain human approval before changing code.
7. Implement only the approved tasks and check items as they are completed and verified.
8. Run `bun run spec:check` plus all relevant Bun and Go checks.
9. Archive the completed change with `bunx openspec archive <change-id> --yes` so the current-state specs are updated.

Do not directly edit requirement content under `openspec/specs/`. A change to code, tests, dependencies, or build/runtime configuration without a complete active or archived OpenSpec change is rejected by CI.

## Verification

The complete repository checks are:

```sh
bun run spec:check
bun run lint:all
bun run typecheck
bun test
bun run build
go vet ./...
go build ./...
go test -race ./...
```

Run the subset relevant while developing, then the complete suite before archive.

### Coding-agent verification

Changes to ingestion, CIF tool calls/results, tool translation, provider transforms, prompt-cache controls or response streaming need both the deterministic Go matrix and a `client-verification.json` in the affected OpenSpec change. Include the report in the same diff as the code; it moves with the change on archive. `bun run spec:check` checks the records, not the availability of local credentials.

| Client ID | Gateway route | Model |
| --- | --- | --- |
| `claude-code` | `/v1/messages` | Claude only |
| `codex-cli` | `/v1/responses` | GPT only |
| `droid` | `/v1/responses` | Compatible model |
| `github-copilot-cli-custom-provider` | `/v1/chat/completions` | Compatible model |
| `opencode` | `/v1/chat/completions` | OpenAI-compatible Chat |
| `grok-build-cli` | `/v1/chat/completions` | OpenAI-compatible Chat |

Run the installed CLI with a temporary home and workspace, an isolated gateway on a fresh loopback port, a verified authenticated model route and a time limit. Use five distinct read-only inputs. Check that each native call's ID and unique result reach the next request before issuing another call. After result five, require a final assistant answer, no sixth call and exit zero. Also exercise a structured `function_call_output` continuation where supported. An attempted run that fails is a failure, not a skip.

Use a JSON array with exactly one `live` row per client. These are example rows, not a complete report:

```json
[
  {
    "client": "claude-code", "mode": "live", "status": "pass",
    "route": "/v1/messages", "model": "anthropic/claude-sonnet-4-6",
    "nativeCalls": 5, "observedResults": 5,
    "events": ["call:1", "result:1", "call:2", "result:2", "call:3", "result:3", "call:4", "result:4", "call:5", "result:5", "terminal"],
    "exitCode": 0
  },
  {"client": "codex-cli", "mode": "live", "status": "skip", "reason": "executable-not-found"}
]
```

Record the resolved model ID, not an unresolved alias. A provider prefix does not establish the model family. Use `executable-not-found`, `authentication-unavailable`, `isolated-config-unavailable`, `no-authenticated-model-route` (including a missing required family), or `gateway-unavailable` only for a missing prerequisite. Never switch families to obtain a pass.

Use only the fields shown. Event numbers stand for verified call/result pairs, not raw IDs. Omit credentials, URLs, prompts, files, transcripts and tool payloads. A real CLI using a simulated provider can have a separate `mode: "simulated"` pass with the same fields; it never replaces a live disposition. Neither synthetic Go fixtures nor HTTP-only model probes are CLI runs.

## Pull requests

Include the change ID, explain the affected capabilities, show strict validation evidence, and state whether the change is active or archived. The GitHub `spec` status check must be required on the protected `master` branch.

## Emergency exemption

An urgent security fix or revert may include `SPEC-EXEMPT: <substantive reason>` in the HEAD commit message. The reason must be at least 15 characters, is emitted prominently by CI, and does not bypass validation of existing specs. Open a follow-up OpenSpec change in the next pull request. Routine fixes, refactors, dependency updates, and test changes are not eligible.
