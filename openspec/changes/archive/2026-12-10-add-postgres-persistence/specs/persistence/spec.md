## MODIFIED Requirements

### Requirement: Embedded database
When no external database is configured, the system SHALL store durable state, including response-cache enabled and TTL settings, in `database.sqlite` under the configured directory; SHALL create that directory with owner-only permissions when absent; and SHALL exclude disposable exact-response payloads and hit counters from SQLite.

#### Scenario: First initialization
- **WHEN** no external database is configured and the configuration directory does not exist
- **THEN** it is securely created and the fixed database filename is opened within it

#### Scenario: Response-cache configuration
- **WHEN** an operator enables the exact-response cache or changes its TTL on SQLite
- **THEN** those settings remain durable in SQLite while response payloads are stored only in Redis

### Requirement: SQLite connection policy
The SQLite connection SHALL enable write-ahead logging, foreign keys, a 5000 millisecond busy timeout, and one open and idle connection. These settings SHALL be effective on every OmniLLM runtime or maintenance connection that opens the active SQLite database. The offline importer SHALL open only a standalone snapshot, without write access.

#### Scenario: Connection initialization
- **WHEN** OmniLLM initializes or a maintenance tool opens the active SQLite database
- **THEN** the effective connection reports write-ahead logging, foreign keys enabled, and a 5000 millisecond busy timeout

#### Scenario: Concurrent write contention
- **WHEN** another SQLite connection temporarily holds a conflicting lock for less than the busy timeout
- **THEN** a metering writer waits and persists the record after the lock is released

#### Scenario: Snapshot requires WAL replay
- **WHEN** an operator points the importer at a SQLite file that has a WAL sidecar
- **THEN** the importer rejects it and requires a standalone snapshot

## ADDED Requirements

### Requirement: PostgreSQL durability
When explicitly configured, the gateway SHALL use PostgreSQL for all durable database operations and SHALL preserve the persistence contract for provider and model configuration, credentials, access tokens, chat, routing, metering, and cache settings. The gateway SHALL fail initialization without falling back to SQLite when PostgreSQL cannot be used.

#### Scenario: PostgreSQL connectivity fails
- **WHEN** the configured PostgreSQL endpoint cannot be reached or initialized
- **THEN** the gateway does not become ready and does not initialize a local SQLite database as a fallback

#### Scenario: Restart after PostgreSQL writes
- **WHEN** the gateway restarts after saving a provider, model configuration, access token, and metering record to PostgreSQL
- **THEN** those records remain available and existing credentials retain their prior behavior

### Requirement: Credential-preserving SQLite import
The importer SHALL preserve all supported durable application data, including identifiers, timestamps, provider credential payloads, access-token hashes and attributes, and relational ownership. It SHALL reject an unsupported schema or populated destination, commit only after verification succeeds, leave the SQLite source unchanged, and never emit credential values or database connection secrets.

#### Scenario: Import a populated database
- **WHEN** a valid SQLite snapshot is imported into an empty, initialized PostgreSQL target
- **THEN** stored access tokens, provider credentials, and related application records retain their values and referenced identities, and newly inserted records cannot reuse imported numeric IDs

#### Scenario: Import fails validation
- **WHEN** source validation, row import, constraint enforcement, or destination verification fails
- **THEN** no partially imported application records become visible and the source remains usable

#### Scenario: Import would overwrite live records
- **WHEN** the destination already contains application data
- **THEN** the command rejects the import without replacing those records
