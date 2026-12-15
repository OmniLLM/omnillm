## 1. Specification and verification plan
- [x] 1.1 Run bun run spec:validate and obtain human approval of all artifacts.
- [x] 1.2 Define default SQLite and external-profile render fixtures and identity checks.

## 2. Package
- [x] 2.1 Add chart, dependency switches and deployment documentation.
- [x] 2.2 Run helm lint and compare rendered resources with the downstream installation.
- [x] 2.3 Run bun run spec:check, bun run lint:all, bun run typecheck, bun test, bun run build, go vet ./..., go build ./... and go test -race ./....
