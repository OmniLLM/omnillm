## 1. Validate and approve

- [x] 1.1 Run `bun run spec:validate` (19 passed, 0 failed).
- [x] 1.2 Human approved the validated proposal, spec, design and tasks on 2026-12-28 before implementation.

## 2. Reproduce and isolate the fixture

- [x] 2.1 Reproduce the fixture failure with inherited signing enabled and an unavailable signer, then cover setup failure reporting.
- [x] 2.2 Disable signing only for the disposable commit, check each Git operation and clean up each temporary repository even on failure.

## 3. Verify

- [x] 3.1 Run `bun test tests/spec-gate.test.ts` with signing required and with normal settings. Confirm real Git configuration is unchanged.
- [x] 3.2 Pass `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`.

After all tasks pass, run `bunx openspec archive isolate-spec-gate-fixtures --yes` and recheck `bun run spec:check`.
