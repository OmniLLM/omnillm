# cli-ops-config Specification

## Purpose
Defines the OmniLLM command-line and operational configuration contracts for starting the gateway, administering it remotely, diagnosing it, and integrating external tools.
## Requirements
### Requirement: CLI command surface
The `omnillm` CLI SHALL group server, provider, administration, and troubleshooting commands and SHALL report one formatted error without automatically printing usage on command failure.

#### Scenario: Command failure
- **WHEN** a subcommand returns an error
- **THEN** the CLI writes `Error: <message>` to standard error and exits with status 1

### Requirement: Server address resolution
The CLI SHALL resolve the admin server from an explicitly supplied non-empty `--server`, then non-empty `OMNILLM_SERVER`, then `http://127.0.0.1:5000`, and SHALL remove trailing slashes. A flag's registered default MUST NOT override the environment.

#### Scenario: Flag overrides environment
- **WHEN** both the flag and environment variable are set
- **THEN** outbound requests use the flag value even if it equals the documented default

#### Scenario: Environment only
- **WHEN** `OMNILLM_SERVER` points to a non-default gateway with a trailing slash and `provider login` runs without `--server`
- **THEN** the login request targets that gateway with a single slash before the admin path

#### Scenario: No override
- **WHEN** neither source supplies a non-empty address
- **THEN** the CLI uses `http://127.0.0.1:5000`

### Requirement: API-key resolution
The CLI SHALL resolve its admin API key from `--api-key` and then `OMNILLM_API_KEY` and SHALL transmit a resolved key as an Authorization bearer token.

#### Scenario: No configured CLI key
- **WHEN** neither source supplies a key
- **THEN** the request is sent without an Authorization header

### Requirement: Output formats
Read operations SHALL support table and JSON output, default to table, and return raw server JSON when JSON is selected, except that the provider and model show commands SHALL return the selected detail object as specified by their inspection requirement.

#### Scenario: JSON output selected
- **WHEN** an operator uses `--output json` with a read operation other than provider or model show
- **THEN** the CLI prints the server JSON without table rendering

### Requirement: Server operation and administration

The `omnillm` CLI SHALL provide commands to start, stop, and restart the server
and administer providers, provider authentication, provider models, virtual
models, settings, status, logs, usage, synchronization, and Redis-backed
exact-response caching. CLI-managed start and restart operations SHALL run the
server in the background by default and SHALL offer an explicit foreground
mode. Managed lifecycle identity MUST remain valid when the running executable
has been replaced in place, while still rejecting PID reuse and unrelated
processes. The canonical provider workflow SHALL place login and model
operations below `omnillm provider`, and the CLI MUST continue accepting the
previous root `auth`, root `model`, and `provider add` forms as deprecated
hidden compatibility shims.

#### Scenario: Login creates a provider
- **WHEN** an operator runs `omnillm provider login <provider-type>` and the argument does not resolve to an existing provider
- **THEN** the CLI starts authentication for a new instance of that provider type and handles immediate or browser/device authorization through one command

#### Scenario: Login re-authenticates an existing provider
- **WHEN** an operator runs `omnillm provider login <reference>` and the argument resolves by provider ID, name, or alias
- **THEN** the CLI refreshes credentials for that same instance without creating a replacement instance

#### Scenario: Explicit new login
- **WHEN** an operator supplies the new-instance option and a supported provider type to `provider login`
- **THEN** the CLI creates a new provider even if the type text could otherwise resolve as an existing provider reference

#### Scenario: Provider model namespace
- **WHEN** an operator invokes `omnillm provider model list <reference>`
- **THEN** the CLI performs the same provider model-list operation previously available through `omnillm model list`

#### Scenario: Legacy command compatibility
- **WHEN** an automation invokes root `auth`, root `model`, or `provider add`
- **THEN** the invocation retains its prior behavior without those deprecated commands being advertised in ordinary root or provider help

#### Scenario: Live log tail
- **WHEN** an operator runs the log-tail command against a reachable server
- **THEN** the CLI subscribes to the authenticated server-sent-event log stream and prints events as they arrive

#### Scenario: Default Redis endpoint
- **WHEN** the operator starts OmniLLM without a response-cache Redis URL flag or environment value
- **THEN** the server attempts the documented local Redis endpoint without making Redis availability a startup requirement

#### Scenario: Redis URL precedence
- **WHEN** both the response-cache Redis URL flag and its environment variable are set
- **THEN** the explicitly supplied flag value is used

#### Scenario: Redis-enabled Make startup
- **WHEN** an operator needs to start OmniLLM with a Redis response-cache endpoint
- **THEN** the operator invokes `omnillm start` with the canonical environment variable or flag rather than a Make lifecycle target

#### Scenario: Redis-enabled Make startup default
- **WHEN** an operator starts OmniLLM directly without a response-cache Redis URL
- **THEN** the CLI uses the documented local Redis endpoint without requiring a Make wrapper

#### Scenario: Redis startup help
- **WHEN** an operator reads current startup documentation
- **THEN** it documents the direct `omnillm` Redis configuration and does not advertise a Redis-specific Make target

#### Scenario: Stop a running server
- **WHEN** an operator invokes `omnillm stop` and lifecycle state identifies a live OmniLLM server started by the same operator
- **THEN** the CLI requests graceful termination, waits for the process to exit within a bounded interval, and removes the lifecycle state

#### Scenario: Restart after executable replacement
- **WHEN** an operator reinstalls or atomically replaces `omnillm` while its managed background server remains running and then invokes `omnillm restart`
- **THEN** the CLI recognizes and terminates that same live process before starting its replacement on the requested address

#### Scenario: Reused PID is not managed
- **WHEN** lifecycle state refers to a PID whose process start ID or normalized executable path differs from the recorded identity
- **THEN** the CLI treats the state as stale and does not signal that process

#### Scenario: Stop without a managed server
- **WHEN** an operator invokes `omnillm stop` and no valid live OmniLLM server is identified
- **THEN** the CLI returns an actionable error and does not signal another process

#### Scenario: Restart a running server
- **WHEN** an operator invokes `omnillm restart` and lifecycle state identifies a live OmniLLM server
- **THEN** the CLI gracefully stops that process, starts a replacement in the background using the startup options supplied to `restart`, waits for readiness, and returns

#### Scenario: Restart without a running server
- **WHEN** an operator invokes `omnillm restart` and no live managed server is identified
- **THEN** the CLI starts the server in the background using the startup options supplied to `restart`, waits for readiness, and returns

#### Scenario: Start records lifecycle state
- **WHEN** the managed server begins serving successfully
- **THEN** it atomically records sufficient operator-local lifecycle identity for a later stop invocation and removes that state when the server exits

#### Scenario: Background start succeeds
- **WHEN** an operator invokes `omnillm start` and the child server successfully binds and registers lifecycle state
- **THEN** the CLI reports the managed server identity and address, exits successfully, and leaves the server running independently in the background

#### Scenario: Background start fails
- **WHEN** the child server fails before readiness or does not become ready within the bounded startup interval
- **THEN** the CLI returns an actionable error, reaps or terminates the child as needed, and leaves no live lifecycle state

#### Scenario: Explicit foreground mode
- **WHEN** an operator invokes `omnillm start --foreground` or `omnillm restart --foreground`
- **THEN** the server runs attached to the invoking process until shutdown

#### Scenario: Existing foreground behavior
- **WHEN** an existing operator workflow requires the prior attached execution behavior
- **THEN** invoking `omnillm start --foreground` preserves that behavior until server shutdown

### Requirement: External tool configuration commands
The CLI SHALL list, read, write, import, and back up known external tool configurations through the admin API, requiring exactly one content source for writes.

#### Scenario: Ambiguous write source
- **WHEN** a config-set invocation supplies both `--file` and `--stdin`, or neither
- **THEN** the CLI fails validation without contacting the server

### Requirement: Runtime settings commands
The CLI SHALL read and update supported runtime log levels and response-cache settings, SHALL leave optional settings unchanged when omitted, SHALL reject explicitly negative `--ttl` values before contacting the server, and SHALL report the response-cache backend and availability without exposing Redis credentials.

#### Scenario: Cache TTL omitted
- **WHEN** an operator updates the cache enabled state without `--ttl`
- **THEN** the existing server TTL is not altered

#### Scenario: Negative cache TTL rejected
- **WHEN** an operator invokes `settings set response-cache` with a negative `--ttl` value
- **THEN** the CLI fails validation without sending an update request to the server

#### Scenario: Redis unavailable
- **WHEN** the settings endpoint reports degraded Redis availability
- **THEN** human-readable CLI output identifies the Redis response-cache backend as unavailable while preserving enabled, TTL, entry, and hit output

#### Scenario: Credential-bearing Redis URL
- **WHEN** a configured Redis URL contains authentication information
- **THEN** CLI output, diagnostics, and logs do not expose the username or password

### Requirement: Diagnostics and completion
The CLI SHALL provide configuration/server diagnostics, including non-fatal response-cache backend availability, SHALL direct unconfigured operators to canonical provider login rather than deprecated auth commands, SHALL inspect local diagnostics without creating a database when none exists, and SHALL generate shell completion scripts for supported shells on the command's output stream.

#### Scenario: Diagnostics run
- **WHEN** an operator runs `omnillm doctor`
- **THEN** the CLI checks local configuration, server reachability, and response-cache backend availability and reports actionable findings using canonical CLI commands

#### Scenario: Degraded cache backend
- **WHEN** the gateway is reachable and serving but Redis is unavailable
- **THEN** diagnostics report the response cache as degraded without reporting the gateway itself as unhealthy

#### Scenario: Debug without database
- **WHEN** an operator runs `omnillm debug` before a local SQLite database exists
- **THEN** the CLI reports the missing database without creating a database file on disk

#### Scenario: Shell completion output
- **WHEN** an operator runs `omnillm completion` with one supported shell name
- **THEN** the CLI writes the completion script to its configured output writer and requires the shell argument

### Requirement: CLI prompt-cache usage output
The CLI usage command SHALL display provider prompt-cache hit, miss, and unknown counts and cache read/write token totals in human-readable table output while JSON output SHALL retain the complete raw server response. The usage command SHALL validate `--since` and `--until` as RFC3339 timestamps before querying the server and SHALL advertise `responses` alongside `openai` and `anthropic` for `--api-shape`.

#### Scenario: Usage table with cache data
- **WHEN** an operator requests usage in table format
- **THEN** summary and breakdown output include provider prompt-cache status counts and cache token totals alongside existing request and token totals

#### Scenario: Unknown cache detail
- **WHEN** the server reports unknown prompt-cache status
- **THEN** CLI table output labels it unknown rather than miss

#### Scenario: JSON usage output
- **WHEN** an operator selects JSON output
- **THEN** the CLI prints the server response including cache fields without applying table-only transformations

#### Scenario: Invalid usage time filter
- **WHEN** an operator supplies a non-RFC3339 value to `--since` or `--until`
- **THEN** the CLI fails validation without querying the metering endpoint

### Requirement: Interactive provider rename

The CLI SHALL prompt for provider rename metadata when invoked interactively
without rename fields and MUST retain non-interactive flag validation for
automation.

#### Scenario: Interactive provider rename without metadata flags

- **WHEN** an operator invokes `omnillm provider rename` from an interactive
  terminal, selects or supplies a provider, and supplies neither `--name` nor
  `--alias`
- **THEN** the CLI prompts for a new display name and alias and submits the
  non-empty values after at least one value is provided

#### Scenario: Interactive provider rename leaves both fields empty

- **WHEN** the interactive rename prompts produce neither a display name nor an
  alias
- **THEN** the CLI returns an actionable validation error without sending a
  rename request

#### Scenario: Flag-driven provider rename

- **WHEN** an operator supplies `--name`, `--alias`, or its compatible hidden
  spelling to `provider rename`
- **THEN** the CLI uses the supplied fields without prompting and preserves the
  existing conflict validation

#### Scenario: Non-interactive provider rename without metadata flags

- **WHEN** automation invokes `provider rename` without `--name` or `--alias`
- **THEN** the CLI fails validation without prompting or sending a rename
  request

### Requirement: Canonical command binary

Repository build, installation, and documentation workflows MUST produce and
advertise `omnillm` as the sole supported Go command binary and MUST NOT build,
install, or advertise an `omniproxy` command binary.

#### Scenario: Build and install commands

- **WHEN** an operator runs a supported repository Go build or installation workflow
- **THEN** the workflow produces or installs `omnillm` without producing or installing `omniproxy`

#### Scenario: Current command documentation

- **WHEN** an operator reads current repository usage or architecture documentation
- **THEN** command examples and entrypoint descriptions identify `omnillm` and do not offer `omniproxy`

#### Scenario: Go package discovery

- **WHEN** Go tooling enumerates buildable packages in the repository
- **THEN** no `cmd/omniproxy` command package is present

### Requirement: Canonical Go toolchain

Current repository module, container, continuous-integration, and
documentation configuration MUST consistently require Go 1.27 or newer.

#### Scenario: Repository Go build

- **WHEN** a contributor, CI job, or container build resolves the repository Go toolchain
- **THEN** it uses the Go 1.27 module requirement rather than an older Go release

#### Scenario: Current development documentation

- **WHEN** a contributor reads the current setup or architecture documentation
- **THEN** Go 1.27 or newer is identified as the supported toolchain

### Requirement: Minimal Make orchestration

The repository Makefile MUST be limited to building, installing, and
uninstalling the canonical `omnillm` binary and orchestrating desktop sidecar
workflows, and MUST NOT wrap OmniLLM lifecycle, Bun development, validation,
release, or container commands.

#### Scenario: Server lifecycle

- **WHEN** an operator starts, stops, restarts, inspects, or follows logs for the packaged gateway
- **THEN** current documentation directs the operator to `omnillm` rather than a Make target

#### Scenario: Canonical binary build

- **WHEN** a contributor runs `make build`
- **THEN** the root Go package is compiled as `omnillm` under `.build/bin` for the host platform

#### Scenario: Canonical binary installation

- **WHEN** a contributor runs `make install`
- **THEN** the root Go package is installed through `go install .` using the configured Go installation path

#### Scenario: Canonical binary uninstallation

- **WHEN** a contributor runs `make uninstall`
- **THEN** only the installed `omnillm` executable and any stale legacy `omniproxy` executable are removed from Go's effective binary installation directory and absent executables are treated as success

#### Scenario: Retained Make surface

- **WHEN** a contributor inspects public Make targets
- **THEN** only `build`, `install`, `uninstall`, `build-desktop-sidecar`, `build-desktop`, and `desktop-dev` are available

#### Scenario: Desktop workflows

- **WHEN** a contributor invokes a retained desktop Make target
- **THEN** `build-desktop-sidecar`, `build-desktop`, and `desktop-dev` continue to provide cross-platform desktop orchestration

#### Scenario: Direct development tools

- **WHEN** a contributor tests, lints, releases, or runs a container outside desktop packaging
- **THEN** current documentation uses the direct Bun, release-script, or Docker command

### Requirement: Exact-response cache statistics command
The CLI SHALL provide `omnillm cache stats` as an administration command for the local exact-response cache. Table output SHALL identify configuration and backend availability and display live entry count, payload usage in bytes with a human-readable equivalent, lookup hits, lookup misses, lookup hit rate, and statistics-window start. JSON output SHALL return the complete unmodified response-cache settings response. The command MUST distinguish these local exact-response lookup statistics from provider prompt-cache usage reported by `omnillm usage`.

#### Scenario: Statistics table
- **WHEN** an operator runs `omnillm cache stats` using the default table output
- **THEN** the CLI renders response-cache enabled state, TTL, backend availability, entries, payload usage, lookup hits, lookup misses, hit rate, and statistics-window start

#### Scenario: Statistics JSON
- **WHEN** an operator runs `omnillm cache stats --output json`
- **THEN** the CLI prints the raw authenticated response-cache settings JSON without table transformation

#### Scenario: No observed lookups
- **WHEN** the server reports no current statistics window or calculable hit rate
- **THEN** table output labels those values as unavailable rather than displaying a zero rate or fabricated timestamp

#### Scenario: Degraded backend
- **WHEN** the server reports that Redis statistics are unavailable
- **THEN** table output identifies the Redis backend as unavailable and displays neutral numeric statistics without failing the command

### Requirement: Cross-platform managed lifecycle identity

Managed lifecycle operations MUST use native process identity on Linux and
macOS, MUST reject PID reuse and unrelated processes, and MUST retain a valid
identity when the running executable is replaced in place.

#### Scenario: Managed background lifecycle on macOS

- **WHEN** a macOS operator starts OmniLLM in the background and subsequently
  invokes status and stop operations
- **THEN** the CLI records native process identity without relying on Linux
  `/proc`, reports the server as reachable, gracefully terminates that same
  process, and removes its lifecycle state

#### Scenario: Managed foreground lifecycle on macOS

- **WHEN** a macOS operator invokes `omnillm start --foreground`
- **THEN** lifecycle registration succeeds without relying on Linux `/proc` and
  the server remains attached until shutdown

#### Scenario: Restart after executable replacement on macOS

- **WHEN** a macOS operator atomically replaces the `omnillm` executable while
  its managed server remains running and then invokes `omnillm restart`
- **THEN** the CLI recognizes and terminates that same live process before
  starting its replacement

#### Scenario: Reused PID is not managed on macOS

- **WHEN** macOS lifecycle state refers to a PID whose native process start ID
  or normalized executable path differs from the recorded identity
- **THEN** the CLI treats the state as stale and does not signal that process

#### Scenario: Existing Linux lifecycle behavior

- **WHEN** a Linux operator starts, stops, or restarts a managed OmniLLM server
- **THEN** the CLI preserves the existing `/proc`-backed lifecycle identity and
  safety behavior

#### Scenario: Unsupported process identity platform

- **WHEN** lifecycle registration runs on a platform without a native process
  identity implementation
- **THEN** the CLI returns an explicit unsupported-platform error and does not
  create lifecycle state

### Requirement: TypeSafe CLI authentication
The CLI SHALL offer `typesafe` in provider-add, auth, help, completion, and
interactive provider selection. A non-empty explicit `--api-key` SHALL take
precedence over `TYPESAFE_API_KEY` from the CLI process environment. When neither
is available, interactive setup SHALL prompt securely and non-interactive setup
SHALL fail with an actionable missing-key error. The CLI MUST NOT automatically
source shell files or print the key.

#### Scenario: Environment key
- **WHEN** the operator sources their credential file, exports TYPESAFE_API_KEY, and invokes `omnillm provider add typesafe`
- **THEN** the CLI uses the environment key through the existing authenticated provider setup API

#### Scenario: Explicit key overrides environment
- **WHEN** an explicit non-empty API-key flag and environment key are both supplied
- **THEN** the explicit value is used

#### Scenario: Missing key without terminal
- **WHEN** non-interactive TypeSafe setup has no explicit or environment key
- **THEN** the CLI exits with a missing-key error without creating a provider

### Requirement: HTTP outcome visibility in log tails
The server-formatted log stream consumed by `omnillm logs` and the console SHALL
retain HTTP method, query-free path, status, request identifier, and latency when
those fields exist in the source event. Ordinary CLI output SHALL display them
unless the operator explicitly requests hidden fields.

#### Scenario: Rejected upload in log tail
- **WHEN** an HTTP access event for a rejected Responses upload contains POST, `/v1/responses`, status 400, a request identifier, and latency
- **THEN** server stream formatting and ordinary CLI rendering preserve all five fields for correlation with the body-read diagnostic

#### Scenario: Successful request in log tail
- **WHEN** an HTTP access event contains status 200
- **THEN** the formatted output retains status 200 alongside its method and path

#### Scenario: Existing response-summary formatting
- **WHEN** a response-summary event has model and token metadata without HTTP method, path, or status
- **THEN** formatting preserves existing model aliases and redundant-field suppression without inventing HTTP fields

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

### Requirement: Provider and model detail inspection
The CLI SHALL provide `omnillm provider show <reference>` and `omnillm provider model show <reference> <model-id>` to inspect one configured provider or one of its catalog models. Provider references SHALL use exact instance ID, then unique case-insensitive alias, then unique case-insensitive display name, consistent with provider reference resolution. Model IDs SHALL match exactly, including embedded slashes. Both commands SHALL support table and JSON output. Provider details SHALL include the available ID, type, name, alias, authentication status, activation status, and model counts, together with available allowlisted non-secret authentication and provider metadata, such as a stable authorization endpoint and OAuth client ID. Model details SHALL include available ID, name, enablement, description, token limits, and capabilities. The provider show command MUST omit raw configuration, unknown fields, credentials, and temporary authorization material from both output formats.

#### Scenario: Show provider by alias
- **WHEN** an operator invokes `omnillm provider show` with a unique alias
- **THEN** the CLI displays the matching provider's safe identity and status fields

#### Scenario: Reference precedence
- **WHEN** an exact instance ID and another provider's alias or name match the supplied reference
- **THEN** the exact instance is shown

#### Scenario: Ambiguous provider reference
- **WHEN** the highest-precedence matching alias or display name belongs to multiple providers
- **THEN** the command fails without choosing a provider and identifies the matching instance IDs

#### Scenario: Show a namespaced model
- **WHEN** an operator invokes `omnillm provider model show` with a provider reference and an exact model ID containing slashes
- **THEN** the CLI displays that model's available catalog details without interpreting the slash as a provider boundary

#### Scenario: Show JSON
- **WHEN** an operator selects `--output json` for either show command
- **THEN** the CLI prints one selected detail object rather than the list response; provider output contains only the approved safe fields

#### Scenario: Missing provider or model
- **WHEN** the requested provider or exact model ID does not exist
- **THEN** the command returns a non-success result and an actionable not-found error

#### Scenario: Provider configuration contains secrets
- **WHEN** a provider list entry contains credential material in configuration or unknown fields
- **THEN** neither table nor JSON provider show output contains those fields or their values

#### Scenario: Existing model command compatibility
- **WHEN** an operator invokes the hidden legacy root form `omnillm model show <reference> <model-id>`
- **THEN** it performs the same inspection as `omnillm provider model show`

#### Scenario: Authentication metadata is available
- **WHEN** an operator shows a provider for which a stable OAuth authorization endpoint and public client ID are available
- **THEN** the CLI displays those fields in table and JSON output without displaying a temporary authorization URL

#### Scenario: Metadata unavailable on an older server
- **WHEN** provider inspection succeeds against an older server that does not expose the metadata endpoint
- **THEN** the CLI retains the existing safe details and reports that additional metadata is unavailable without inventing fields

### Requirement: Provider enable and disable commands

The CLI SHALL advertise `omnillm provider enable` and `omnillm provider disable` as the canonical commands for adding and removing providers from the active set. It MUST NOT accept `provider activate` or `provider deactivate` as command aliases. The canonical commands SHALL preserve provider reference handling, validation, completion, output formats, and existing server-side activation semantics.

#### Scenario: Provider help

- **WHEN** an operator views ordinary provider command help
- **THEN** the CLI lists `enable` and `disable` as the active-set management commands rather than listing `activate` and `deactivate` as separate commands

#### Scenario: Enable a provider

- **WHEN** an operator invokes `provider enable` with a valid provider reference
- **THEN** the CLI requests the same active-set operation as the prior `provider activate` command

#### Scenario: Disable a provider

- **WHEN** an operator invokes `provider disable` with a valid provider reference
- **THEN** the CLI requests the same active-set operation as the prior `provider deactivate` command

#### Scenario: Legacy commands rejected

- **WHEN** an operator or automation invokes `provider activate` or `provider deactivate`
- **THEN** the CLI rejects the unknown command without requesting a provider state change

### Requirement: Startup flags reflect active server behavior
The `start` and `restart` commands MUST expose only startup flags backed by active server behavior, SHALL NOT expose dead no-op `--account-type`, `--proxy-env`, `--provider`, or `--console` flags, SHALL apply `--allow-local-endpoints` to server endpoint validation opt-in, and SHALL emit usable client instructions for `--claude-code` in both foreground and background startup modes without emitting placeholder `dummy` credentials.

#### Scenario: Removed no-op startup flags rejected
- **WHEN** an operator passes `--account-type`, `--proxy-env`, `--provider`, or `--console` to `omnillm start` or `omnillm restart`
- **THEN** Cobra rejects the unknown flag rather than silently accepting a no-op option

#### Scenario: Server local-endpoint opt-in
- **WHEN** the server is started with `--allow-local-endpoints`
- **THEN** local or private OpenAI-compatible provider endpoints configured through provider onboarding are permitted while keeping them rejected by default when omitted

#### Scenario: Claude Code guidance in background start
- **WHEN** an operator runs `omnillm start --claude-code` in default background mode
- **THEN** the CLI outputs client base URLs using a reachable loopback address when bound to `0.0.0.0` and does not print `OPENAI_API_KEY=dummy`

### Requirement: Strict CLI argument and parameter validation
Zero-argument CLI commands SHALL reject unexpected positional arguments, `provider priorities --set` SHALL require integer priorities without trailing characters, `virtualmodel` and `config` commands SHALL URL-escape identifier path segments, `virtualmodel update` SHALL distinguish explicitly cleared `--description` flags from omitted flags, and `logs` / `logs tail` SHALL honor `--output json` identically to `--json`.

#### Scenario: Unexpected positional arguments rejected
- **WHEN** an operator passes extra positional arguments to `status`, `status auth`, `usage`, `doctor`, `debug`, `sync-names`, `provider list`, `provider priorities`, `virtualmodel list`, `config list`, `settings get log-level`, `settings get response-cache`, or `settings clear-response-cache`
- **THEN** the CLI exits with an argument validation error before making server calls

#### Scenario: Virtual model description cleared
- **WHEN** an operator runs `omnillm virtualmodel update <id> --description ""`
- **THEN** the CLI sends an empty description rather than preserving the prior description

#### Scenario: Logs honor global JSON output flag
- **WHEN** an operator runs `omnillm logs -o json` or `omnillm logs tail -o json`
- **THEN** the CLI streams one JSON object per log line identically to `--json`

#### Scenario: Provider model and login parameter hygiene
- **WHEN** an operator inspects help or completes arguments for `provider login`, `provider model`, `virtualmodel rename`, `usage`, or `config`
- **THEN** help text matches supported provider behaviors (`--region` for Alibaba, `--endpoint` for endpoint-based providers, integer `<version>` for `model version set`, and `--enable-config-edit` noted on `config set`/`import`) and relevant IDs/flags offer shell completions

### Requirement: Readable interactive entity selection

When an interactive CLI command presents a list of existing entities identified
by IDs, the CLI SHALL display each full ID together with available human-readable
identity metadata. Provider choices SHALL include the display name and alias when
available, using the legacy subtitle as the alias fallback. Virtual-model choices
SHALL include the display name when available. Search SHALL match the displayed
identity fields case-insensitively. Selection MUST resolve to the original
canonical ID, not to the rendered label, name, or alias.

#### Scenario: Choose a provider instance
- **WHEN** an operator invokes `provider show`, `provider enable`, or another
  command with an interactive provider-instance picker and several providers exist
- **THEN** each choice shows its full ID and available display name and alias,
  and selecting a choice uses that provider's original ID

#### Scenario: Choose a virtual model
- **WHEN** an operator invokes `virtualmodel get`, `update`, or `delete` with an
  interactive virtual-model picker and several models exist
- **THEN** each choice shows its full ID and available display name, and selecting
  a choice uses that virtual model's original ID

#### Scenario: Search identity fields
- **WHEN** an operator searches an interactive entity picker by a case-insensitive
  substring of an ID, displayed name, or displayed alias
- **THEN** matching choices remain selectable and retain their original IDs

#### Scenario: Duplicate or missing descriptive metadata
- **WHEN** entities have the same display name or lack a name or alias
- **THEN** their full IDs remain visible and distinguishable, and a choice with no
  descriptive metadata remains selectable by ID

#### Scenario: Legacy provider alias
- **WHEN** a provider response has no non-empty alias but has a legacy subtitle
- **THEN** its interactive choice displays and searches that subtitle as its alias

#### Scenario: Explicit arguments and automation
- **WHEN** a command receives an explicit entity reference or is invoked without
  a reference in a non-interactive context
- **THEN** existing argument resolution and non-interactive validation are
  preserved without introducing a prompt

#### Scenario: Empty, single, and cancelled selections
- **WHEN** an entity list is empty, contains one valid entry, or selection is
  cancelled
- **THEN** the CLI preserves the existing error, automatic single-item selection,
  or cancellation behavior respectively

#### Scenario: Untrusted metadata
- **WHEN** entity metadata contains control characters or unrelated fields such
  as credentials
- **THEN** rendered choices cannot execute terminal control sequences or expose
  unrelated fields, and selected IDs are not altered

