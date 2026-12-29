## MODIFIED Requirements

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

## REMOVED Requirements

### Requirement: Copilot Claude response-header budget
**Reason**: Model-name matching cannot identify the protocol or its required timeout.
**Migration**: Retain the existing timeout setting for Messages-capable models under the capability-based budget below.

#### Scenario: Existing timeout configuration
- **WHEN** an operator has configured the extended response-header timeout
- **THEN** the gateway SHALL apply that setting by Messages capability rather than model identifier

## ADDED Requirements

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
