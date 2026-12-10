## Backend selection

Use a PostgreSQL `database/sql` driver and keep backend choice inside `internal/database`. Audit runtime stores for placeholder syntax, timestamp expressions and types, JSON operations, generated IDs, and transaction behavior. Share portable queries and isolate dialect-specific SQL where semantics differ. Maintain independently versioned PostgreSQL schema migrations; existing SQLite migrations and defaults remain compatible. Never silently redirect writes to a different backend after a connection failure.

The database URL is server-side configuration supplied as a Secret. The lab database runs in its own StatefulSet with a persistent volume, an internal Service, a restricted application role, authenticated TLS with hostname verification, and network policy limiting database access to OmniLLM and the import workload. No credentials enter Git, application logs, or migration output.

The lab uses a separate Redis pod with a private Service, authentication, a NetworkPolicy limited to the gateway, and bounded, disposable memory. The gateway uses the existing Secret-backed Redis URL, enables caching through the existing settings API, and preserves the configured TTL. Redis can start cold and failures retain existing fail-open behavior.

## Import and cutover

1. Rehearse against a consistent SQLite backup and an isolated PostgreSQL target. Check source integrity and schema version. Copy application rows in foreign-key order using an explicit table and column mapping. Preserve primary keys, NULL values, timestamps, opaque credential payloads and access-token hashes; initialize PostgreSQL migration bookkeeping separately and advance identity sequences past imported IDs.
2. Import and verify within one PostgreSQL transaction. Enforce destination emptiness during import and compare per-table row counts and canonical row contents, including credential-bearing tables, without exposing values. Reject unsupported schema versions or mismatches instead of skipping records.
3. For cutover, stop writes, drain the gateway and its accepted background work, and take a fresh validated SQLite snapshot. Import into the empty production target and verify before switching the Deployment. Keep the original `omnillm-home` PVC and its file-backed master API key. The Traefik admin token remains in its existing Kubernetes Secret. Neither credential is regenerated.
4. Verify startup, readiness, existing gateway authentication, provider and token inventory, and new durable writes. Before allowing writes on PostgreSQL, the unchanged SQLite source can be used for rollback. After accepting PostgreSQL writes, do not switch back to the old snapshot without recovering those writes; retain the PostgreSQL volume and recover from it instead of discarding new state.
