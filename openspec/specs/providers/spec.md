# providers Specification

## Purpose
Defines supported upstream provider types and instances, credential persistence, model discovery, execution, and provider compatibility behavior exposed through OmniLLM.
## Requirements
### Requirement: Provider type catalog
The system SHALL support distinct provider types for GitHub Copilot, Antigravity, Alibaba, ModelScope, Azure OpenAI, Google, Kimi, OpenAI-compatible endpoints, Codex API keys, OpenAI OAuth accounts, and TypeSafe.

#### Scenario: Distinct OpenAI modes
- **WHEN** provider types are listed
- **THEN** API-key Codex and OAuth OpenAI accounts remain distinct types

#### Scenario: TypeSafe provider type
- **WHEN** provider types are listed
- **THEN** TypeSafe is identified as `typesafe` with API-key authentication

### Requirement: Provider instance registration

Every provider SHALL have a unique canonical instance identifier independent of
provider type, a non-empty display name, and an optional short alias. Registering
the same identifier SHALL replace its previous in-process registration. Provider
references MUST resolve in deterministic order by exact instance ID, unique
case-insensitive alias, then unique case-insensitive display name.

#### Scenario: Resolve exact instance ID

- **WHEN** a reference exactly equals a registered provider instance ID
- **THEN** that instance is returned without consulting alias or name matches

#### Scenario: Resolve unique alias

- **WHEN** no exact ID matches and exactly one provider alias matches the
  reference case-insensitively
- **THEN** that provider's canonical instance ID is returned

#### Scenario: Resolve unique display name

- **WHEN** no ID or alias matches and exactly one provider display name matches
  the reference case-insensitively
- **THEN** that provider's canonical instance ID is returned

#### Scenario: Ambiguous alias or display name

- **WHEN** the highest-precedence matching alias or display name belongs to more
  than one provider instance
- **THEN** resolution fails without selecting an instance and identifies the
  matching canonical instance IDs

#### Scenario: Unknown instance

- **WHEN** no instance ID, alias, or display name matches a provider reference
- **THEN** lookup fails without selecting an instance

#### Scenario: Legacy subtitle persistence

- **WHEN** an existing provider has a persisted `subtitle`
- **THEN** that value is treated as its alias without rewriting its instance ID,
  credentials, or owned records

### Requirement: Active provider selection
The registry SHALL maintain active instances and a primary active provider, promoting another active instance if the primary is removed.

#### Scenario: First activation
- **WHEN** the first instance is activated
- **THEN** it becomes the primary provider

### Requirement: Credential and configuration persistence
Provider authentication SHALL persist per-instance credentials and configuration so providers can be reconstructed after restart.

#### Scenario: OpenAI-compatible setup
- **WHEN** a valid endpoint and optional API key are configured
- **THEN** the normalized base URL, authentication type, display data, and token are stored for that instance

### Requirement: Secure compatible endpoints
OpenAI-compatible endpoints SHALL require an HTTP or HTTPS base URL, reject DashScope misclassification, and pass endpoint security validation before persistence and each model-discovery call.

#### Scenario: Invalid stored endpoint
- **WHEN** a stored endpoint fails security validation before model discovery
- **THEN** no upstream network request is made

### Requirement: Cached model discovery
The persisted model-list view SHALL use a per-instance and provider-type cache
with a 24-hour default TTL. Forced refresh SHALL bypass this view and any
provider-local catalog cache. Generation routing SHALL follow its separate bounded
freshness contract. Degraded discovery MUST NOT overwrite successful catalog data
or advance its successful-fetch timestamp.

#### Scenario: Provider type changes
- **WHEN** an instance identifier is reused for a different provider type
- **THEN** the old provider-type cache is not used

#### Scenario: Forced provider-local refresh
- **WHEN** an operator refreshes OpenAI models while its local successful cache is fresh
- **THEN** discovery attempts a live catalog fetch rather than returning the memoized catalog

#### Scenario: Fallback during discovery
- **WHEN** discovery returns a built-in or unavailable-endpoint fallback
- **THEN** callers can identify it as degraded and do not save it as new successful discovery

### Requirement: Model state overlay and degradation
Persisted enablement SHALL be applied to cached and fresh models, unknown states SHALL default enabled, duplicates SHALL collapse, and discovery failure SHALL fall back to persisted states when available.

#### Scenario: Discovery fails with stored states
- **WHEN** upstream discovery fails and model states exist
- **THEN** a model list is built from those stored identifiers and enablement values

### Requirement: Tool failures remain visible
A provider or proxy failure for a request containing tools SHALL return the underlying error and SHALL NOT retry the request after silently removing tools.

#### Scenario: Tool request fails
- **WHEN** upstream tool execution fails
- **THEN** the client receives the actual failure and no plain-chat retry is issued

### Requirement: Provider compatibility transforms
Provider adapters SHALL preserve gateway contracts while applying verified provider-specific execution, discovery, and serialization rules.

#### Scenario: Alibaba client streaming
- **WHEN** a streaming request routes to Alibaba
- **THEN** the upstream call executes non-streaming and the canonical result is re-streamed locally

#### Scenario: Alibaba Qwen 3.6 thinking flag
- **WHEN** an Alibaba Qwen 3.6 Plus request is constructed for plain chat, tool use, or a locally re-streamed response
- **THEN** its upstream thinking flag matches the supported Alibaba contract consistently across provider and server execution paths

#### Scenario: Alibaba live model metadata
- **WHEN** Alibaba live model discovery returns a known model identifier
- **THEN** provider model output applies the available metadata-enriched display name consistently

#### Scenario: Alibaba namespaced model identifier
- **WHEN** a request routes to Alibaba with a native upstream model identifier containing one or more slashes
- **THEN** Alibaba forwards the complete native model identifier without removing namespace segments

#### Scenario: DeepSeek V4 tool turn
- **WHEN** an Alibaba DeepSeek V4 request includes tools
- **THEN** upstream thinking is disabled and upstream `tool_choice` is omitted

#### Scenario: OpenAI-compatible tool history
- **WHEN** an assistant history message contains only tool calls
- **THEN** OpenAI-compatible serialization emits empty-string content with the tool calls

#### Scenario: Copilot GPT-5 family
- **WHEN** a model name matches a former family-based routing exception
- **THEN** the same advertised endpoint and request compatibility rules apply as for any other model, without forcing Chat

#### Scenario: Copilot protocol-specific fields
- **WHEN** Copilot receives a request with a maximum output length
- **THEN** the adapter selects the limit field by protocol and verified capabilities, never by model name, and uses `max_output_tokens` for Responses

#### Scenario: Copilot tool-call stream
- **WHEN** Copilot interleaves indexed tool-call arguments or supplies first-chunk arguments
- **THEN** identifiers and arguments are accumulated by provider index and terminal stop is upgraded to tool use

#### Scenario: User identifier cap
- **WHEN** an OpenAI-compatible user identifier is oversized, including after extras merge
- **THEN** it is trimmed and capped before the upstream request

### Requirement: Copilot timeout diagnostics
A Copilot upstream timeout SHALL emit one structured warning containing the provider instance, request identifier when available, canonical model, upstream endpoint, configured timeout budget, and elapsed duration, without including credentials or request content.

#### Scenario: Response-header timeout logged
- **WHEN** a Copilot request fails while awaiting response headers
- **THEN** the warning contains enough request, provider, endpoint, model, budget, and elapsed context to correlate the failure with the gateway request log

### Requirement: Copilot transient transport retry
GitHub Copilot chat-completions requests SHALL retry exactly once when the upstream attempt fails with a transient transport failure before any stream event has been emitted to the caller. A transient transport failure SHALL mean a connection-lost, connection-reset, or unexpected-EOF transport error, an HTTP/2 `INTERNAL_ERROR` stream reset, or an upstream response status of 502, 503, or 504. The retry SHALL be delayed by a short randomized interval. Timeout failures SHALL NOT be treated as transient transport failures, and no failure class SHALL be retried more than once.

#### Scenario: Connection lost before first event
- **WHEN** a Copilot streaming chat-completions request fails with a lost or reset connection before any stream event is emitted
- **THEN** the request is re-issued once after a randomized delay and the caller receives the successful retry result as a single uninterrupted stream

#### Scenario: Upstream service unavailable
- **WHEN** a Copilot chat-completions request receives upstream status 503 before any stream event is emitted
- **THEN** the request is re-issued once rather than failing the caller immediately

#### Scenario: Failure after first event
- **WHEN** a Copilot streaming request fails after at least one stream event has been emitted
- **THEN** no retry is attempted and the error surfaces to the caller, so already-delivered output is never duplicated

#### Scenario: Timeout is not retried
- **WHEN** a Copilot request fails by exceeding its configured response-header budget
- **THEN** the attempt fails once with no automatic duplicate request, preserving the existing timeout contract

#### Scenario: Retry also fails
- **WHEN** both the initial attempt and its single retry fail
- **THEN** the error from the final attempt is returned to provider dispatch, which may proceed to its next candidate

#### Scenario: Non-transient error
- **WHEN** a Copilot request fails with a non-transient error such as status 400 or an authentication failure
- **THEN** no transport retry is attempted and existing error handling applies unchanged

### Requirement: Copilot transport retry diagnostics
A Copilot transient transport retry SHALL emit one structured warning containing the provider instance, upstream endpoint, canonical model, attempt number, and the classification reason that triggered the retry, without including credentials or request content.

#### Scenario: Retry logged
- **WHEN** a Copilot request is retried after a transient transport failure
- **THEN** a single warning records the provider, endpoint, model, attempt number, and why the failure was classified as transient

### Requirement: Non-mutating diagnostic truncation
Truncating a request or response payload for diagnostic logging SHALL NOT modify or alias the caller's buffer. The truncated value SHALL be produced in newly allocated storage so that the payload subsequently transmitted upstream is byte-identical to the payload that was marshalled.

#### Scenario: Oversized payload is trace-logged
- **WHEN** a payload larger than the trace body limit is truncated for logging and the same buffer is then sent upstream
- **THEN** the transmitted bytes are unchanged and contain no truncation marker

#### Scenario: Payload within limit
- **WHEN** a payload at or below the trace body limit is truncated for logging
- **THEN** the value is returned unchanged and the caller's buffer is untouched

#### Scenario: Repeated truncation
- **WHEN** the same buffer is truncated for logging more than once
- **THEN** each result is identical and the source buffer remains unmodified

### Requirement: OAuth authorization-code provider compatibility
OpenAI and Antigravity OAuth authorization-code flows SHALL preserve their provider-specific authorization parameters, redirect URI behavior, token request encoding, refresh semantics, callback handling, and token processing when using shared protocol primitives.

#### Scenario: OpenAI authorization initiation
- **WHEN** an OpenAI OAuth authorization flow is started
- **THEN** the authorization request uses the fixed loopback redirect URI, S256 PKCE, the existing OpenAI scopes, and the existing OpenAI-specific authorization parameters

#### Scenario: OpenAI code exchange
- **WHEN** a validated OpenAI callback code is exchanged
- **THEN** the token request uses JSON encoding, the same fixed redirect URI, and the matching PKCE verifier

#### Scenario: Antigravity authorization initiation
- **WHEN** an Antigravity OAuth authorization flow is started
- **THEN** the authorization request uses the caller-derived callback URI, the existing Google scopes, offline access, consent prompting, and the generated state

#### Scenario: Antigravity code exchange
- **WHEN** a validated Antigravity callback code is exchanged
- **THEN** the token request uses form encoding and the exact redirect URI stored when authorization began

#### Scenario: Provider refresh compatibility
- **WHEN** OpenAI or Antigravity refreshes an access token
- **THEN** each provider preserves its existing request parameters, response handling, and refresh-token retention behavior

### Requirement: Concurrent Copilot shape metadata
GitHub Copilot SHALL publish complete, account-local snapshots of advertised endpoints and capabilities atomically. It MUST NOT use model names, families, or built-in model lists to replace missing discovery data.

#### Scenario: Model discovery overlaps request routing
- **WHEN** a successful Copilot model-list refresh publishes shape metadata while requests concurrently select an upstream API shape
- **THEN** each request observes either the previous complete snapshot or the new complete snapshot and shape selection remains valid

#### Scenario: Shape metadata is unavailable
- **WHEN** the existing bounded discovery process cannot establish usable endpoints for the requested model
- **THEN** the candidate returns a capability error without a generation request or a fabricated model

#### Scenario: Discovery fails after success
- **WHEN** a temporary refresh fails
- **THEN** only a still-eligible last-good snapshot for the same account may be reused under existing freshness and authentication rules

### Requirement: Copilot Responses custom-tool fidelity
The Copilot Responses adapter SHALL preserve native custom tool definitions, call history, results, provider output, raw input streaming, names, ordering, and call identifiers without coercing custom tools to function calls.

#### Scenario: Custom definition and history request
- **WHEN** a canonical request contains a custom tool or prior custom call/result
- **THEN** Copilot receives native custom tool definitions and custom call/output items with the preserved format, raw values, name, and `call_id`

#### Scenario: Non-streaming provider custom call
- **WHEN** Copilot returns a `custom_tool_call`
- **THEN** canonical output preserves the custom kind, name, identifier, namespace, exact raw input, and tool-use stop reason

#### Scenario: Streaming provider custom call
- **WHEN** Copilot streams custom output items and interleaved custom-input deltas
- **THEN** canonical stream events retain each call's index, identity, order, and raw input without duplicate done content or cross-association

#### Scenario: Non-Responses provider fallback
- **WHEN** a custom tool request is handled by a provider path without native custom-tool support
- **THEN** the adapter may use the retained function-compatible schema, arguments, and result text without changing existing function-tool behavior

### Requirement: Copilot advertised-model execution contract
GitHub Copilot models SHALL be discovered from the authenticated Copilot catalog and SHALL execute through a supported upstream API shape advertised for that model while preserving compatible generation, streaming, system-instruction, and tool-use semantics.

#### Scenario: Grok catalog discovery
- **WHEN** the authenticated Copilot catalog advertises a Grok model with capabilities and supported endpoints
- **THEN** OmniLLM exposes that exact model identifier and capability metadata and selects one of its advertised upstream API shapes

#### Scenario: Grok request through supported gateway shapes
- **WHEN** Chat Completions, Messages, or Responses input routes to an advertised Copilot Grok model
- **THEN** the Copilot adapter preserves the request's system instructions, conversation and tool history, and returns the requested gateway envelope with a valid terminal result

#### Scenario: Provider-pinned Grok request
- **WHEN** a Copilot Grok request is pinned through a provider-qualified or virtual-model route
- **THEN** endpoint selection remains consistent with the authenticated model catalog rather than falling back solely from the model name

#### Scenario: Grok stream cancellation
- **WHEN** the caller cancels a streaming Copilot Grok request
- **THEN** the in-flight upstream request is cancelled without a second upstream execution or duplicate downstream output

### Requirement: OpenAI-compatible prompt-cache modes
An OpenAI-compatible provider instance SHALL support persisted prompt-cache modes `auto`, `disabled`, `openai_native`, and `anthropic_inline`; `auto` SHALL resolve official `api.openai.com` endpoints to `openai_native` and all other endpoints to `disabled`.

#### Scenario: Existing custom endpoint
- **WHEN** an existing custom OpenAI-compatible provider has no prompt-cache mode configured
- **THEN** it remains usable and omits prompt-cache request metadata by default

#### Scenario: Official OpenAI safety
- **WHEN** an operator attempts to configure `anthropic_inline` for an official OpenAI endpoint
- **THEN** configuration is rejected before a request can send unsupported fields upstream

### Requirement: Native OpenAI request controls
Official OpenAI-compatible Chat Completions and Responses requests in native mode SHALL omit Anthropic-style `cache_control` fields and SHALL forward supplied native prompt cache key and retention values on supported upstream shapes.

#### Scenario: Anthropic inbound request reaches official OpenAI
- **WHEN** an Anthropic Messages request carrying explicit breakpoints routes to official OpenAI without native OpenAI hints
- **THEN** the OpenAI payload omits the markers and retains the same prompt content and tool history

#### Scenario: Native cache hints reach official OpenAI
- **WHEN** a Chat Completions or Responses request supplies native cache key or retention values and routes to official OpenAI
- **THEN** the matching upstream request includes those values unchanged

### Requirement: Opt-in compatible inline controls
A custom OpenAI-compatible instance configured for `anthropic_inline` SHALL preserve cache controls at their canonical system, message-content, tool-result, tool-definition, and top-level placements without reordering prompt content or adding breakpoints.

#### Scenario: Compatible inline payload
- **WHEN** a marked request routes to an explicitly inline-compatible custom instance
- **THEN** the upstream payload contains the same number, TTLs, relative placements, and ordering of cache controls represented by CIF

### Requirement: Unsupported-provider omission
Providers without a verified request-control contract SHALL omit prompt-cache directives while preserving all generation-affecting content and SHALL NOT retry after removing cache controls in response to an upstream error.

#### Scenario: Unsupported provider rejects request for another reason
- **WHEN** a provider receives a prompt whose cache metadata was intentionally omitted and the upstream returns an error
- **THEN** existing error and failover behavior applies without a second cache-stripped retry

### Requirement: Provider cache usage parsing
Provider adapters SHALL normalize standard cached-input counters from Chat Completions, Responses, and Gemini usage metadata when those counters are present in non-streaming or final streaming usage.

#### Scenario: Implicit Gemini cache read
- **WHEN** a Gemini response reports `cachedContentTokenCount`
- **THEN** canonical usage records that value as cache-read input without claiming that OmniLLM created a managed cached-content resource

#### Scenario: Missing cache detail
- **WHEN** a provider reports aggregate input usage without a cache counter
- **THEN** the adapter preserves aggregate input and leaves cache detail unknown rather than reporting a zero-valued hit

### Requirement: Deferred provider cache protocols
The system SHALL NOT claim native Anthropic, Bedrock cache-point, or Gemini managed cached-content request support until the corresponding upstream provider protocol and lifecycle are implemented and tested.

#### Scenario: Provider catalog lacks deferred protocol
- **WHEN** provider capabilities are reported for the current release
- **THEN** native Anthropic, Bedrock, and Gemini managed-cache request support are absent rather than inferred from inbound dialect compatibility

### Requirement: OpenAI refresh-token rotation recovery

The OpenAI ChatGPT-OAuth provider SHALL decode standard and nested token
endpoint errors without logging raw credential-response bodies, SHALL recover a
rejected single-use refresh token by retrying at most once with a different
newer token from provider-owned durable state, and MUST stop automatically
retrying a rejected token when no newer durable token exists.

#### Scenario: Newer durable refresh token

- **WHEN** an OpenAI refresh token is rejected as already used and the durable
  provider record contains a different non-empty refresh token
- **THEN** the provider adopts that token, retries the exchange once, and
  persists the successful rotated token set

#### Scenario: No newer durable refresh token

- **WHEN** an OpenAI refresh token is rejected as already used and durable state
  contains no different refresh token
- **THEN** the provider retains its existing access token, durably retires the
  rejected refresh token, returns browser sign-in guidance, and makes no
  automatic refresh request with that rejected token later

#### Scenario: Nested token endpoint error

- **WHEN** OpenAI returns a nested JSON error object from the token endpoint
- **THEN** the provider returns a sanitized error containing actionable type,
  code, and message fields without including a raw response-body preview

#### Scenario: Concurrent refresh callers

- **WHEN** concurrent requests on one provider instance require refresh
- **THEN** they share the bounded refresh operation and do not independently
  consume the same single-use token

### Requirement: Bounded OpenAI last-good catalog recovery
OpenAI OAuth SHALL reuse its last successful catalog for at most one hour from
the original successful fetch during transient network, HTTP 429, or HTTP 5xx
discovery failures. Stale reuse SHALL NOT reset successful-fetch time. Authentication
failure or account/configuration invalidation MUST prevent reuse of obsolete
authorization-scoped data. Built-in fallback SHALL remain explicitly degraded.

#### Scenario: Expired catalog and temporary outage
- **WHEN** a 15-minute-old OpenAI catalog contains Astra and refresh returns HTTP 503
- **THEN** Astra remains discoverable from the bounded last-good snapshot and a later request retries after backoff

#### Scenario: Maximum stale age exceeded
- **WHEN** no successful OpenAI catalog fetch has occurred for more than one hour
- **THEN** the expired snapshot is no longer offered as last-good availability

#### Scenario: Different account
- **WHEN** OpenAI re-authentication changes the account behind an instance
- **THEN** discovery cannot reuse the previous account's catalog

### Requirement: Exact OpenAI model preservation during catalog degradation
The OpenAI adapter SHALL preserve explicitly routed model identifiers when absent
from a degraded catalog. Compatibility remapping SHALL be limited to explicit
legacy mappings and MUST NOT substitute a catalog default for arbitrary unknown
GPT-family model identifiers.

#### Scenario: New model absent from fallback
- **WHEN** a selected or pinned OpenAI request names `gpt-6-astra` and discovery degrades to an older built-in list
- **THEN** upstream generation receives `gpt-6-astra` unchanged

#### Scenario: Unsupported explicit model
- **WHEN** a pinned request uses an unknown identifier without an explicit compatibility mapping
- **THEN** the identifier reaches upstream unchanged and an upstream rejection remains visible

#### Scenario: Explicit legacy mapping
- **WHEN** a model matches an explicitly retained legacy compatibility mapping
- **THEN** the adapter applies that mapping consistently regardless of catalog ordering

### Requirement: TypeSafe credential lifecycle
The TypeSafe provider SHALL authenticate using a non-empty API key, validate it
through authenticated model discovery before successful setup, persist it per
instance using existing credential storage, and reconstruct that instance after
restart. The key MUST NOT appear in identifiers, public metadata, errors, or logs.

#### Scenario: Successful setup and restart
- **WHEN** a TypeSafe key successfully fetches the upstream catalog and the gateway restarts
- **THEN** the same instance remains available with its persisted key and metadata

#### Scenario: Failed authentication
- **WHEN** upstream model discovery rejects a newly supplied key
- **THEN** setup fails without retaining a partially created provider or replacing an existing instance's working credentials

### Requirement: TypeSafe native model discovery
TypeSafe discovery SHALL call `GET https://api.typesafe.ai/v1/models` using bearer
authentication and map the upstream `models[].name` and description into provider
models. Each model SHALL declare System One evaluation support and explicitly
exclude text generation, streaming, tools, vision, and embeddings. Discovery MUST
retain the existing cache, enablement, forced-refresh, and degradation contracts.

#### Scenario: Alias catalog
- **WHEN** discovery returns `jev-latest` and `jev-preview`
- **THEN** both aliases appear with their descriptions and evaluation-only capabilities

#### Scenario: Catalog failure
- **WHEN** discovery fails after a successful catalog has been cached
- **THEN** existing degraded display behavior may use prior data without recording the failure as fresh successful discovery

### Requirement: TypeSafe native execution
TypeSafe evaluation SHALL send model, state, and questions to
`https://api.typesafe.ai/v1/systemone`, preserving structured instructions,
criteria, question identifiers, and JSON values. It SHALL return upstream answers,
resolved model, and usage without converting probabilities to booleans, dropping
confidence or distributions, or inventing generated text. Execution MUST respect
caller cancellation and a finite request timeout.

#### Scenario: Mixed primitive batch
- **WHEN** a request includes Noul, Choice, and Score questions over the same state
- **THEN** one upstream evaluation receives all questions and all typed answers remain associated with their original identifiers

#### Scenario: Unsupported legacy operation
- **WHEN** a TypeSafe provider is invoked through a chat, streaming, or embedding execution method
- **THEN** it returns an explicit unsupported-operation error without calling an upstream generation endpoint

#### Scenario: Caller cancellation
- **WHEN** the caller cancels an in-flight evaluation
- **THEN** upstream work is canceled and no subsequent provider attempt starts

### Requirement: Fixed-length provider instance IDs
The system SHALL assign a cryptographically random UUID version 4 in canonical 36-character form to every newly created provider instance, independently of provider type, account, endpoint, and credentials. It SHALL reserve IDs uniquely without replacing existing instances and SHALL preserve the assigned ID throughout authentication, re-authentication, refresh, and restart.

#### Scenario: Immediate and interactive provider creation
- **WHEN** an operator successfully creates any supported provider using immediate or interactive authentication
- **THEN** its canonical ID is a unique 36-character UUID and all successful authentication results identify the same instance

#### Scenario: Concurrent creation or collision
- **WHEN** simultaneous creations request an ID or a generated ID already exists
- **THEN** each successful creation has a distinct ID and no existing instance is overwritten

#### Scenario: Existing instance re-authentication
- **WHEN** an existing provider is re-authenticated or refreshes credentials
- **THEN** its canonical ID remains unchanged regardless of whether it is a UUID or a legacy ID

#### Scenario: Existing database upgrade
- **WHEN** a database with legacy provider IDs is opened after upgrade
- **THEN** those IDs remain unchanged and continue to resolve

### Requirement: Provider identity change
The system SHALL allow an operator to change an existing canonical instance ID without changing its provider type, name, alias, priority, activation, credentials, or model configuration. It SHALL reject an invalid or conflicting ID and SHALL NOT leave a partially changed provider on failure.

#### Scenario: Successful identity change
- **WHEN** a valid unused ID is assigned to an existing provider
- **THEN** the same provider is available under the new ID with its existing state and remains usable after restart

#### Scenario: Rename during conflicting work
- **WHEN** an instance cannot be safely renamed because authentication or other provider work is in progress
- **THEN** the system rejects the rename without modifying the instance and provides a retryable explanation

### Requirement: Antigravity automatic credential refresh
Antigravity SHALL refresh OAuth access tokens before generation when expiry is within 60 seconds, and SHALL recover legacy credentials with unknown expiry when refresh credentials are available. Concurrent callers MUST coordinate refresh and reuse renewed credentials. Explicit refresh SHALL use the same safe refresh mechanism.

#### Scenario: Expiring access token
- **WHEN** generation starts with an expiring access token and valid refresh credentials
- **THEN** the provider refreshes and persists credentials before issuing generation with the renewed token

#### Scenario: Legacy OAuth record
- **WHEN** a stored OAuth record has refresh credentials but no expiry
- **THEN** generation obtains renewed credentials without requiring an additional interactive login

#### Scenario: Concurrent generation
- **WHEN** multiple requests encounter the same expired credential snapshot
- **THEN** they coordinate renewal and reuse the resulting credentials instead of exchanging the same snapshot independently

#### Scenario: Refresh unavailable or rejected
- **WHEN** authentication recovery requires missing refresh credentials or the refresh grant is rejected
- **THEN** the request returns a sanitized re-authentication error without exposing tokens or overwriting valid newer credentials

#### Scenario: Cancellation or storage failure
- **WHEN** refresh is cancelled or reading or persisting credentials fails
- **THEN** execution returns an error without issuing generation using stale or unpersisted refreshed credentials

### Requirement: Antigravity bounded authentication retry
Antigravity SHALL retry generation at most once after an upstream HTTP 401 received before stream delivery, using refreshed or concurrently renewed credentials. It MUST preserve the original tools and history and MUST NOT retry after output delivery, on cancellation, on other HTTP failures, or after a second 401.

#### Scenario: Rejected access token
- **WHEN** upstream rejects a generation request with HTTP 401 before streaming begins
- **THEN** the provider renews credentials or reuses a newer token and retries the same request once

#### Scenario: Retry rejected
- **WHEN** the retried request also returns HTTP 401
- **THEN** that failure is returned without another refresh-and-retry cycle

#### Scenario: Stream already started
- **WHEN** a failure occurs after stream delivery starts
- **THEN** the error is surfaced without replaying generation or duplicating events

#### Scenario: Non-authentication failure
- **WHEN** upstream returns HTTP 403 or a non-authentication error
- **THEN** no authentication retry occurs

### Requirement: Consistent Antigravity generation client identity
Antigravity generation SHALL use one maintained client identity consistently in the HTTP User-Agent header and JSON userAgent field for both streaming and collected responses. Updating that identity MUST preserve the existing model, project, tools, message history, and authentication behavior.

#### Scenario: Generation request metadata
- **WHEN** an Antigravity generation request is constructed
- **THEN** the HTTP User-Agent and JSON userAgent both contain antigravity/2.6.0 rather than the retired antigravity/1.19.6 identity

#### Scenario: Streaming and collected requests
- **WHEN** either streaming or collected generation is selected
- **THEN** both paths use the same maintained identity and retain the original model, project, tools, and history

### Requirement: Antigravity daily generation endpoint
Antigravity SHALL default generation to https://daily-cloudcode-pa.googleapis.com and SHALL attempt project discovery there before the existing fallback endpoints. Explicitly supplied generation base URLs MUST remain usable. Endpoint selection MUST NOT rewrite provider identity, stored credentials, or an existing project ID.

#### Scenario: Default generation
- **WHEN** an Antigravity instance generates without an explicit endpoint override
- **THEN** streaming and collected generation use the daily endpoint

#### Scenario: Explicit endpoint
- **WHEN** a generation call supplies a base URL
- **THEN** execution uses that URL rather than substituting the daily default

#### Scenario: Project discovery
- **WHEN** OAuth project discovery runs
- **THEN** it attempts the daily endpoint first and retains the existing fallback behavior if discovery fails

### Requirement: Gemini 3.8 Flash effort catalog
Antigravity SHALL advertise gemini-3.8-flash-low, gemini-3.8-flash-medium, and gemini-3.8-flash-high with their corresponding effort labels and SHALL preserve those complete identifiers in generation requests.

#### Scenario: Model listing
- **WHEN** an Antigravity model catalog is freshly retrieved
- **THEN** all three Gemini 3.8 Flash effort variants are available alongside the existing catalog entries

#### Scenario: Explicit effort selection
- **WHEN** a request selects gemini-3.8-flash-low
- **THEN** the upstream model remains gemini-3.8-flash-low without silently switching effort tiers

### Requirement: Antigravity Claude JSON Schema fidelity
Antigravity Claude generation SHALL transmit canonical tool parameter schemas through its full JSON Schema representation, preserving nested composition, discriminator constants, references, required properties, and constraints without mutating the canonical request. It MUST retain tool names, descriptions, ordering, and call/result history and MUST NOT remove tools to recover a schema rejection. Antigravity models outside the Claude family SHALL retain their existing tool representation.

#### Scenario: Nested SendMessage union
- **WHEN** a Claude request declares a tool whose parameter accepts a string or nested object alternatives with discriminator constants
- **THEN** the complete schema reaches the upstream JSON Schema field without conversion to the restricted OpenAPI schema field or loss of the alternatives and constants

#### Scenario: Provider-pinned Claude models and ingestion dialects
- **WHEN** Messages, Chat Completions, or Responses input routes to Antigravity Opus or Sonnet
- **THEN** the canonical tool schema uses the same full-schema transport for streaming and collected generation

#### Scenario: Missing schema and non-Claude models
- **WHEN** a tool has no parameter schema or an Antigravity request selects a Gemini model
- **THEN** existing missing-schema omission and Gemini tool representation behavior remain unchanged

#### Scenario: Multi-turn coding client
- **WHEN** a coding client supplies tool definitions and completes five sequential tool calls with observed results through Antigravity Claude
- **THEN** each call and result remains associated in order and the client receives a terminal continuation without an unintended extra tool call

### Requirement: Antigravity tool-call identity and continuation
Antigravity SHALL preserve upstream tool-call identifiers when supplied and SHALL generate non-empty distinct identifiers only when upstream omits them. Replayed calls and results MUST retain their canonical identifiers and association. A result without a tool name SHALL use the name of its matching earlier call when available. Responses that emit tool calls SHALL terminate with tool-use semantics, including when upstream reports ordinary completion or ends after a complete tool call.

#### Scenario: Native upstream identifier
- **WHEN** an Antigravity tool-call event includes an identifier
- **THEN** canonical output retains that identifier and the client continuation replays the corresponding call and result identifiers

#### Scenario: Missing upstream identifier
- **WHEN** upstream emits complete tool calls without identifiers
- **THEN** each call receives a distinct non-empty identifier that remains usable for its result continuation

#### Scenario: Unnamed tool result
- **WHEN** a result has a call identifier but omits its tool name
- **THEN** Antigravity resolves the name from the matching prior call rather than sending an empty result name or associating it with another call

#### Scenario: Upstream stop after a tool call
- **WHEN** a response emits a tool call followed by STOP or a clean stream end
- **THEN** its canonical stop reason is tool use and a subsequent result can continue the conversation

#### Scenario: Ordinary text completion
- **WHEN** a response emits only text and completes normally
- **THEN** its ordinary end-turn stop reason remains unchanged

### Requirement: Copilot discovery authentication health
Copilot SHALL distinguish rejection of the current GitHub credential from ordinary IDE token expiry and temporary service errors. Discovery MUST NOT send a known-expired token after failed renewal or replace a successful catalog with fallback data.

#### Scenario: Renewal rejected
- **WHEN** GitHub returns 401 during renewal for the current account
- **THEN** discovery reports reauthorization required for that instance without sending the expired token to the models endpoint

#### Scenario: Temporary outage
- **WHEN** renewal times out or returns a server error without evidence of credential rejection
- **THEN** discovery reports a temporary failure and does not mark the account as requiring sign-in

#### Scenario: Recovery supersedes an old failure
- **WHEN** new credentials are validated and committed and a previous renewal later fails
- **THEN** the old result cannot restore the rejection state or replace the new credentials

### Requirement: Copilot capability-based response-header budget
Copilot Messages calls and Chat Completions calls for Messages-capable models SHALL use the existing extended configurable header budget. Streaming bodies SHALL have no total timeout after headers. Other Chat calls, discovery, embeddings and Responses SHALL retain their respective budgets.

#### Scenario: Slow response headers
- **WHEN** a Messages-capable model responds after the ordinary timeout but within the extended budget
- **THEN** the request continues even if its identifier is unfamiliar

#### Scenario: Extended budget exhausted
- **WHEN** the extended header timeout expires
- **THEN** the attempt fails once and dispatch may proceed to the next eligible candidate without duplicating the request

#### Scenario: Ordinary Chat endpoint
- **WHEN** a model only advertises Chat Completions
- **THEN** it uses the ordinary Chat budget regardless of its name

### Requirement: Copilot HTTP protocol negotiation
For streaming and non-streaming generation Copilot SHALL select the first compatible HTTP endpoint in the order `/v1/messages`, `/responses`, `/chat/completions` from the resolved model's `supported_endpoints`. Copilot MUST NOT use name-based exceptions for payloads, buffering or endpoint choice, or treat WebSocket or arbitrary URLs as supported HTTP paths.

#### Scenario: Native and compatibility formats coexist
- **WHEN** an unfamiliar model advertises Messages and Chat, or Responses and Chat, in either order
- **THEN** an ordinary generation request uses Messages or Responses respectively, not Chat

#### Scenario: Native tool semantics
- **WHEN** a request needs native Responses custom tools and Responses is advertised alongside Messages
- **THEN** the adapter chooses Responses and preserves native calls and results

#### Scenario: Only Chat is supported
- **WHEN** a catalog entry declares only `/chat/completions`
- **THEN** all supported gateway inputs use Chat with `messages`, never a vendor endpoint inferred from the identifier

#### Scenario: No executable HTTP protocol
- **WHEN** the advertised list is absent, empty, WebSocket-only, unknown, or incompatible with required request semantics
- **THEN** the candidate fails explicitly without sending generation traffic

#### Scenario: Messages tool continuation
- **WHEN** any gateway dialect uses a Messages-only upstream for a tool conversation
- **THEN** the adapter preserves system instructions, ordered `tool_use` and `tool_result` blocks, identifiers, usage and stop reasons and returns the requested dialect with one terminal result

### Requirement: Chat Completions final delta fidelity
Adapters consuming OpenAI-compatible Chat Completions streams SHALL process a choice's supported deltas exactly once before applying its non-empty `finish_reason`. They SHALL retain reported usage, including a trailing usage-only chunk.

#### Scenario: Final text and finish reason share a choice
- **WHEN** a choice emits `A` and the next emits `B` with `finish_reason: stop`
- **THEN** the ordered text is `AB` before the single normal completion

#### Scenario: Final chunk supplies a tool call or its remaining arguments
- **WHEN** a terminating choice announces a tool call or finishes an earlier indexed call
- **THEN** its identifier, mapped name and complete arguments are preserved once and an ordinary stop is upgraded to tool use

#### Scenario: Usage follows the finish reason
- **WHEN** a choice finishes and a usage-only chunk precedes the stream terminator
- **THEN** the single terminal result includes that usage and any supported cache counters

### Requirement: Chat Completions terminal outcome
For an active caller, a Chat Completions adapter SHALL distinguish successful termination from provider errors and incomplete input. An explicit upstream error MUST take precedence over pending success. Caller cancellation MUST stop processing without fabricating a provider outcome.

#### Scenario: Sentinel without a finish reason
- **WHEN** the provider sends content followed by `[DONE]` with no explicit finish reason
- **THEN** the stream completes once with tool use if a tool call was observed and ordinary completion otherwise

#### Scenario: Clean EOF after finish
- **WHEN** the provider sends a non-empty finish reason and closes cleanly without `[DONE]`
- **THEN** the stream completes once with the normalized reason and available usage

#### Scenario: Premature close
- **WHEN** the upstream closes without a finish reason or `[DONE]` while the caller is still connected
- **THEN** the adapter reports a stream error and does not treat partial content as a completed answer

#### Scenario: Error followed by a sentinel
- **WHEN** a non-null upstream `error` arrives before `[DONE]`, even after a pending finish reason
- **THEN** the adapter reports one failure and never emits successful completion for that stream

#### Scenario: Read failure or cancellation
- **WHEN** the body read fails rather than reaching clean EOF
- **THEN** a genuine upstream failure is reported as an error, while caller cancellation terminates promptly without reporting a provider failure

### Requirement: Copilot thinking history replay
Native Copilot Messages forwarding SHALL omit empty unsigned assistant thinking placeholders when other content remains and preserve signed thinking, text, tool data and block order.

#### Scenario: Claude Code continues a tool turn
- **WHEN** an assistant thinking placeholder with empty thinking and signature precedes tool use and the user supplies its result
- **THEN** Copilot receives the original call and result without the placeholder

#### Scenario: Protected content
- **WHEN** the history has a signed thinking block or a thinking-shaped object inside tool arguments
- **THEN** those values survive forwarding unchanged
