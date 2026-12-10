## ADDED Requirements

### Requirement: External database configuration and migration
The gateway and maintenance commands that open the durable store SHALL accept an explicit PostgreSQL connection through `OMNILLM_DATABASE_URL`. The import command SHALL require an explicit SQLite source path and the configured PostgreSQL target. Reports SHALL contain only non-secret validation and progress information.

#### Scenario: Configure a Kubernetes gateway
- **WHEN** `OMNILLM_DATABASE_URL` is supplied to the gateway from a Kubernetes Secret
- **THEN** it uses that external database without printing the connection URL

#### Scenario: No external database configured
- **WHEN** an existing installation starts without `OMNILLM_DATABASE_URL`
- **THEN** it continues using its original SQLite store

#### Scenario: Operator runs an import
- **WHEN** the operator invokes the migration command with a verified SQLite snapshot and an empty PostgreSQL target
- **THEN** the command reports a verified migration or a non-secret failure and exits nonzero on failure
