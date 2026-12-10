## 1. Approval and coverage

- [x] Validate the proposal, delta specs, design, and tasks with strict OpenSpec validation, then obtain human approval.
- [x] Add integration coverage for both backends, a populated transfer, credential preservation, destination rejection, and transaction rollback.

## 2. Implementation

- [x] Add PostgreSQL configuration, schema initialization, and portable runtime store operations while retaining SQLite behavior.
- [x] Implement the offline importer with transaction-scoped verification and redacted failure reporting.
- [x] Add TLS-enabled PostgreSQL lab manifests and document a rehearsal, cutover, and recovery procedure.
- [x] Provision, connect, and verify the lab's dedicated Redis response cache.

## 3. Verification and rollout

- [x] Run `bun run spec:check`, `bun run lint:all`, `bun run typecheck`, `bun test`, `bun run build`, `go vet ./...`, `go build ./...`, and `go test -race ./...`, including the PostgreSQL integration suite.
- [x] Rehearse on a consistent snapshot, perform the live cutover, and verify the lab's existing credentials and stored state without exposing them.
