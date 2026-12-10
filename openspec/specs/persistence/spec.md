# persistence Specification

## Purpose
Defines OmniLLM durable state in embedded SQLite, schema migration, relational ownership, response and model caches, chats, virtual models, access tokens, metering, and asynchronous writes.
## Requirements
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

### Requirement: Forward-only migrations
Applied integer migration versions SHALL be recorded, pending versions SHALL run in ascending order, a version SHALL be recorded only after its statements complete, and a forward migration SHALL remove the obsolete SQLite exact-response cache schema without altering unrelated durable data.

#### Scenario: Migration fails
- **WHEN** a migration statement fails for a reason other than an already-present column
- **THEN** initialization fails and that version is not recorded

#### Scenario: Upgrade with legacy cached responses
- **WHEN** OmniLLM opens a database containing the legacy `response_cache` table and cached rows
- **THEN** the obsolete table and its disposable rows are removed while cache settings and all unrelated durable records remain intact

### Requirement: Provider-owned persistence
Provider instances SHALL own credentials, configuration, per-model state/configuration, and model-list caches, creation SHALL persist the provider-instance parent before any owned child record, and deletion SHALL cascade to those records.

#### Scenario: Provider creation
- **WHEN** a new provider authenticates and persists credentials or configuration
- **THEN** its provider-instance parent exists before those owned records are written

#### Scenario: Provider creation fails
- **WHEN** authentication or owned-record persistence fails after reserving a new provider instance
- **THEN** the reserved provider instance and any cascading child records are removed

#### Scenario: Provider deletion
- **WHEN** an instance is deleted
- **THEN** all of its owned credential, configuration, model, and model-cache records are removed

### Requirement: Chat persistence
Chat sessions SHALL own messages whose roles are constrained to user, assistant, or system and whose deletion cascades with the session.

#### Scenario: Unsupported role
- **WHEN** a message uses another role
- **THEN** the database constraint rejects the write

### Requirement: Virtual model persistence
Virtual models SHALL constrain balancing strategy to round-robin, random, priority, or weighted and SHALL own ordered upstream entries with default weight and priority.

#### Scenario: Virtual model deleted
- **WHEN** a virtual model is deleted
- **THEN** all upstream entries are removed

### Requirement: Access token persistence and validation
Access tokens SHALL have unique SHA-256 hashes, display prefixes, enablement and optional expiry, and validation SHALL return only enabled unexpired matches.

#### Scenario: Expired token
- **WHEN** a token's expiry is in the past
- **THEN** validation returns no token record

### Requirement: Request metering
Completed provider calls and successfully served exact-response cache hits SHALL record request/model/source/client/API shape, aggregate prompt and output token volume when available, latency, streaming, status, errors, and time through a bounded asynchronous writer whose enqueue path remains safe during concurrent worker shutdown or restart. Provider calls SHALL retain optional uncached and provider cache read/write detail. Exact-response hits SHALL use response-cache attribution and SHALL leave provider cache read/write detail unavailable.

#### Scenario: Metering buffer full
- **WHEN** the asynchronous metering queue is full
- **THEN** the record is dropped with a warning and the user request is unaffected

#### Scenario: Metering enqueue races with shutdown
- **WHEN** a metering enqueue occurs concurrently with worker shutdown or restart
- **THEN** the operation completes without panic, data race, or shutdown deadlock

#### Scenario: Provider result metered
- **WHEN** an upstream provider call completes
- **THEN** metering records the provider identity, aggregate usage, and only the provider cache detail that was reported

#### Scenario: Exact-response hit metered
- **WHEN** a canonical cache entry is successfully served without provider execution
- **THEN** metering records response-cache attribution and aggregate served token volume while provider cache-read and cache-write fields remain absent

#### Scenario: Cache read cannot be served
- **WHEN** a cache entry is read but replay conversion fails and provider execution follows
- **THEN** metering does not record a served exact-response hit for the failed replay

### Requirement: Access-token usage stamping
Successful access-token use SHALL enqueue last-used timestamp updates without blocking, MAY silently drop an update when its bounded queue is full, and SHALL remain safe during concurrent worker shutdown or restart.

#### Scenario: Full stamp queue
- **WHEN** no queue capacity remains
- **THEN** authentication still succeeds without waiting

#### Scenario: Stamp enqueue races with shutdown
- **WHEN** a token-stamp enqueue occurs concurrently with worker shutdown or restart
- **THEN** the operation completes without panic, data race, or shutdown deadlock

### Requirement: Background worker lifecycle
Database initialization SHALL start metering and token-stamp workers, and shutdown or restart SHALL prevent new enqueue operations from targeting closing queues before draining accepted work.

#### Scenario: Worker restart
- **WHEN** worker startup is requested while workers run
- **THEN** previous workers reject or accept concurrent enqueues safely, stop, and drain accepted work before replacements begin

### Requirement: Initialization required
Access to the global database before successful initialization SHALL fail loudly rather than return an unusable handle.

#### Scenario: Premature database access
- **WHEN** code requests the global database before initialization
- **THEN** the process panics with an initialization directive

### Requirement: Complete database collection reads
Collection-reading persistence operations SHALL return a database iteration or scan error instead of reporting a partial collection as a successful complete result.

#### Scenario: Row iteration fails after valid rows
- **WHEN** a database collection query yields one or more valid rows and then reports an iteration error
- **THEN** the persistence operation returns an error and does not report the partial collection as success

### Requirement: Complete cache snapshot publication
Routing and model-state caches SHALL mark a snapshot loaded and replace the prior published snapshot only after every query, row scan, and iteration for that snapshot completes successfully.

#### Scenario: Virtual-model snapshot load fails
- **WHEN** virtual-model or upstream loading fails before the complete snapshot is available
- **THEN** no partial virtual-model snapshot is published and a later access retries loading

#### Scenario: Provider-instance snapshot load fails
- **WHEN** provider-instance loading fails before the complete snapshot is available
- **THEN** no partial provider-instance snapshot is published and a later access retries loading

#### Scenario: Model-state snapshot load fails
- **WHEN** model-state loading fails before the complete snapshot is available
- **THEN** no partial model-state snapshot is published and a later access retries loading

### Requirement: Prompt-cache metering detail
Completed provider calls SHALL persist optional uncached-input, cache-read-input, cache-write-input, five-minute-write, and one-hour-write counters alongside the existing aggregate token fields.

#### Scenario: Detailed cache usage recorded
- **WHEN** a successful provider call reports cache-read and cache-write detail
- **THEN** the request log stores those counters while `input_tokens` remains total prompt input and `total_tokens` remains total prompt input plus output

#### Scenario: Provider omits cache usage
- **WHEN** a provider reports only aggregate input and output tokens
- **THEN** aggregate metering remains correct and unavailable cache detail is not inferred

### Requirement: Backward-compatible cache usage migration
The database migration SHALL add prompt-cache metering fields without losing existing request logs, changing existing aggregate values, or preventing an older database from opening after upgrade.

#### Scenario: Upgrade populated database
- **WHEN** OmniLLM opens a database created before prompt-cache metering fields existed
- **THEN** all prior request-log rows remain queryable with their original aggregate token values and neutral cache-detail defaults

### Requirement: Prompt-cache status derivation
Metering output SHALL derive provider prompt-cache status as `hit` when a completed provider call reported cache-read input tokens greater than zero, `miss` when a completed provider call explicitly reported zero cache-read input tokens, and `unknown` when no provider cache-read counter was reported, including exact-response cache hits that performed no provider call.

#### Scenario: Positive cache read
- **WHEN** a provider request log contains a positive `cache_read_input_tokens` value
- **THEN** its prompt-cache status is `hit`

#### Scenario: Explicit zero cache read
- **WHEN** a provider request log contains a reported zero `cache_read_input_tokens` value
- **THEN** its prompt-cache status is `miss`

#### Scenario: Missing cache detail
- **WHEN** a request log has no `cache_read_input_tokens` value
- **THEN** its prompt-cache status is `unknown` and it is not counted as a miss

#### Scenario: Exact-response traffic
- **WHEN** a request is served from the exact-response cache
- **THEN** its provider prompt-cache status is `unknown` regardless of cache detail retained inside the replayed canonical payload

### Requirement: Prompt-cache usage aggregates
Metering aggregates SHALL report cache-read, cache-write, five-minute-write, one-hour-write, hit, miss, and unknown totals while preserving existing aggregate input, output, and total token semantics.

#### Scenario: Mixed reporting population
- **WHEN** a filtered usage window contains hits, explicit misses, and requests whose provider omitted cache detail
- **THEN** each category is counted independently and the category counts sum to the filtered request count

#### Scenario: Cache token aggregation
- **WHEN** matching request logs contain reported cache-read or cache-write token values
- **THEN** usage aggregates sum those values without replacing unavailable values with inferred tokens

### Requirement: Rejected provider refresh-token retirement

Provider-owned credential persistence SHALL durably remove a refresh token
that its authoritative OAuth endpoint identifies as already consumed when no
different newer token is available, while preserving the provider's remaining
credential and identity fields.

#### Scenario: Consumed token remains current

- **WHEN** an OAuth refresh token is rejected as already consumed and the same
  token remains in the provider's durable credential record
- **THEN** persistence removes that refresh token without deleting the access
  token, account identity, or provider instance

#### Scenario: Newer token won the race

- **WHEN** an OAuth refresh token is rejected as already consumed and a
  different refresh token is already durable
- **THEN** the newer token is preserved and is not overwritten by retirement
  of the rejected token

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

### Requirement: Atomic provider identity transfer
A successful provider ID change SHALL atomically transfer the provider instance, credentials, provider configuration, model states, model configurations, model-list cache, and exact canonical-ID references in virtual-model upstream provider fields to the new ID. It SHALL preserve name, alias, priority, activation, timestamps other than update timestamps, and unrelated records. A failed transfer MUST leave the prior durable state intact. Historical request-log attribution SHALL remain unchanged.

#### Scenario: Provider with dependent records
- **WHEN** an instance with credentials, model settings, and a virtual-model upstream is renamed
- **THEN** those records belong to or refer to the new ID and remain usable after restart

#### Scenario: Transaction fails
- **WHEN** a dependent record cannot be transferred
- **THEN** the transaction rolls back and the original provider and all of its records remain available under the old ID

#### Scenario: Historical metering
- **WHEN** a provider is renamed after serving requests
- **THEN** existing request-log rows retain the provider ID recorded at the time of those requests

### Requirement: Durable Antigravity OAuth renewal
Antigravity OAuth completion and refresh SHALL persist absolute expiry when the token response supplies a positive lifetime. Refresh MUST preserve provider metadata and an existing refresh token when no replacement is returned. Credential updates MUST NOT overwrite a newer credential snapshot persisted concurrently.

#### Scenario: OAuth completion and restart
- **WHEN** OAuth supplies a token lifetime and the service restarts after saving credentials
- **THEN** the provider uses the persisted expiry to determine renewal needs

#### Scenario: Refresh token omitted
- **WHEN** a successful refresh returns only a new access token and expiry
- **THEN** the existing refresh token, OAuth client credentials, project, email, and unrelated metadata remain stored

#### Scenario: Rotated refresh token
- **WHEN** a successful refresh supplies a replacement refresh token
- **THEN** the new access token, refresh token, and expiry are persisted together

#### Scenario: Concurrent re-authentication
- **WHEN** OAuth completion replaces credentials while an older refresh is in flight
- **THEN** the older refresh cannot overwrite the newer credentials and execution reloads the current record

#### Scenario: Save failure
- **WHEN** persisting refreshed credentials fails
- **THEN** the provider reports failure without publishing the refreshed snapshot as successfully saved

