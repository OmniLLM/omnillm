## 1. Specification and regression coverage

- [x] 1.1 Pass `bun run spec:validate` and obtain human approval of all four artifacts before editing tests or code.
- [x] 1.2 Add Go tests for rejected renewal, temporary failures, stale results, sanitized responses and last-good catalog retention.
- [x] 1.3 Test two-account isolation, legacy identity confirmation, mismatched login, overlapping attempts, cancellation, expiry, commit failure and metadata preservation after reload.
- [x] 1.4 Add console tests for health versus activation, manual entry, device instructions, polling cleanup and exactly one post-login refresh including failure feedback.

## 2. Recovery implementation

- [x] 2.1 Classify token exchange errors, track generation-scoped health and stop expired-token discovery.
- [x] 2.2 Bind device flows to existing instances and attempts, stage identity validation and persist credentials before publishing.
- [x] 2.3 Return safe health and refresh diagnostics while preserving existing API contracts.
- [x] 2.4 Connect the card action, status, confirmation, cancellation, automatic model refresh and retry UI.

## 3. Verification

- [x] 3.1 Run `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test` and `bun run build`.
- [x] 3.2 Run `go vet ./...`, `go build ./...` and `go test -race ./...`.
- [x] 3.3 Verify with two test accounts that only the selected account recovers, settings survive, and transient discovery failure preserves its previous catalog. Record sanitized results before archive.

Verification: OpenSpec gate and strict validation passed. Lint, typecheck, frontend build, Go vet, build and race suite passed. Bun: 383 passed, 23 skipped, 0 failed. `TestCopilotAccountRecovery` used two local instances with mocked GitHub responses. Only the confirmed account changed; reload succeeded, name and alias matched, and a simulated 503 preserved the catalog. No live GitHub authorization performed.
