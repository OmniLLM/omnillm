## Why

The Kubernetes deployment stores all durable gateway state in an embedded SQLite database. Operators need to move that state to a dedicated database pod without invalidating existing credentials or dropping history.

## What changes

- Add an opt-in PostgreSQL backend for gateway persistence. Keep SQLite as the default for existing installations, including desktop and local CLI use.
- Add an offline SQLite-to-PostgreSQL import with explicit source and destination, transactional validation, and credential-safe reporting.
- Document the migration and rollback procedure. Deploy a dedicated internal PostgreSQL workload for the K3s lab and keep the original SQLite volume as a recovery point.
- Provision an authenticated, dedicated Redis response cache for the lab using the existing opt-in cache behavior and configuration.

## Capabilities

### Modified capabilities

- `persistence`: database backend selection and a verified transfer of existing durable state.
- `cli-ops-config`: server database configuration and an operator migration command.

## Impact

The Go database layer, CLI startup and maintenance paths, and lab manifests change. Existing HTTP interfaces and token formats remain compatible. The live cutover requires downtime while the gateway drains, the final snapshot is imported, and the destination is verified.
