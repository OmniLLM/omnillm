## 1. Validate and approve

- [x] 1.1 Run `bun run spec:validate` (19 passed, 0 failed).
- [x] 1.2 Human approved the validated proposal, spec, design and tasks on 2026-12-28 before implementation.

## 2. Reproduce and fix address selection

- [x] 2.1 Add regression tests using the production root default, an environment-only login with trailing slashes, explicit flag overrides including the default address, and no configured address.
- [x] 2.2 Resolve the server once with explicit flag precedence, environment fallback and the existing default. Keep CLI help, key resolution and bind flags intact.

## 3. Verify

- [x] 3.1 Run `go test -race . ./internal/commands` and verify the environment-only login reaches the intended loopback endpoint.
- [x] 3.2 Pass `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...` and `go test -race ./...`.

After all tasks pass, run `bunx openspec archive fix-cli-server-precedence --yes` and recheck `bun run spec:check`.
