## 1. Before implementation
- [x] 1.1 Validate the OpenSpec change strictly, obtain human approval and capture the baseline gateway render.

## 2. Implement and verify
- [x] 2.1 Add the optional setting and document its contract.
- [x] 2.2 Lint and compare default and SSO renders, checking API match and filter equivalence.
- [x] 2.3 Run bun run spec:check, bun run lint:all, bun run typecheck, bun test, bun run build, go vet ./..., go build ./... and go test -race ./....
