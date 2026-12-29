# routing-failover Specification

## Purpose
Defines how model names become ordered provider attempts and how virtual models, balancing, affinity, candidate isolation, failover, and terminal errors control dispatch.
## Requirements
### Requirement: Provider-prefixed model resolution

A slash-containing model name SHALL first undergo ordinary resolution as a
complete native model identifier. When an active provider advertises that
complete identifier, ordinary provider ordering and failover SHALL take
precedence even if the first segment identifies a provider instance, alias, or
display name. Only when the complete identifier is unavailable SHALL a first
segment that uniquely resolves by exact instance ID, case-insensitive alias, or
case-insensitive display name pin dispatch to that provider and remove only that
recognized qualifier. An ambiguous qualifier MUST fail rather than select a
provider.

#### Scenario: Advertised native identifier collides with provider prefix

- **WHEN** an active provider advertises the complete slash-containing model
  identifier and its first segment also identifies a provider instance, alias,
  or display name
- **THEN** the complete model identifier is resolved through ordinary provider
  selection and retains normal provider ordering and failover

#### Scenario: Instance qualifier fallback

- **WHEN** the complete slash-containing identifier is unavailable and the first
  segment exactly identifies a provider instance
- **THEN** exactly one fallback attempt targets that provider with only the
  recognized qualifier removed from the model name

#### Scenario: Subtitle qualifier fallback

- **WHEN** the complete slash-containing identifier is unavailable and the first
  segment uniquely identifies a provider alias case-insensitively
- **THEN** exactly one fallback attempt targets the resolved provider instance
  with only the recognized qualifier removed from the model name

#### Scenario: Display-name qualifier fallback

- **WHEN** the complete slash-containing identifier is unavailable and the first
  segment uniquely identifies a provider display name case-insensitively
- **THEN** exactly one fallback attempt targets the resolved provider instance
  with only the recognized qualifier removed from the model name

#### Scenario: Ambiguous provider qualifier

- **WHEN** the complete slash-containing identifier is unavailable and the first
  segment ambiguously matches multiple aliases or display names
- **THEN** dispatch fails with an invalid provider-reference error identifying
  the matching instance IDs and no matched provider is called

#### Scenario: Native namespaced model

- **WHEN** a slash-containing model name is advertised by an active provider and
  its first segment does not uniquely identify a provider reference
- **THEN** the complete model name is resolved through ordinary provider
  selection without removing a segment

#### Scenario: Explicit qualifier before namespaced model

- **WHEN** the complete qualified string is unavailable and a recognized
  provider qualifier precedes a native model identifier that itself contains
  one or more slashes
- **THEN** fallback dispatch pins the resolved provider and preserves every
  slash and segment in the native model identifier

### Requirement: Virtual model expansion
An enabled virtual model SHALL expand into one attempt per configured upstream and SHALL fall back to direct resolution when disabled or unroutable.

#### Scenario: No routable upstream
- **WHEN** an enabled virtual model has no usable upstream
- **THEN** the gateway warns and produces a direct-model attempt rather than failing immediately

### Requirement: Virtual model ordering
The gateway SHALL support priority, round-robin, random, and weighted upstream ordering while retaining every upstream as a failover candidate.

#### Scenario: Round robin
- **WHEN** repeated requests use a round-robin virtual model
- **THEN** the leading upstream rotates per virtual model and the remaining order wraps

#### Scenario: Non-positive weight
- **WHEN** a weighted upstream has a weight below one
- **THEN** selection treats its weight as one

### Requirement: Candidate request isolation
Each provider candidate SHALL receive an independent canonical request copy and retain both canonical and provider-remapped model names.

#### Scenario: Provider remapping
- **WHEN** one adapter remaps its model name
- **THEN** no other candidate or the original request is mutated

### Requirement: Channel affinity
The gateway SHALL move the provider that previously served a stable legacy conversation head or explicit cacheable prefix to the front of candidates without removing failover alternatives.

#### Scenario: Affinity hit
- **WHEN** an unexpired pinned provider exists among multiple candidates
- **THEN** it moves to the front and all other relative ordering is preserved

#### Scenario: Affinity provider fails
- **WHEN** the preferred provider returns a retryable error
- **THEN** dispatch continues through the remaining candidates

#### Scenario: Unmarked legacy request
- **WHEN** a request contains no prompt-cache directive
- **THEN** existing stable-head affinity behavior remains available without requiring cache metadata

### Requirement: Sequential failover
Dispatch SHALL try attempts and their candidates in order, return on first success, and otherwise return the most recent relevant error.

#### Scenario: Candidate succeeds
- **WHEN** a candidate completes successfully
- **THEN** no later candidate or attempt is called

#### Scenario: Attempt has no candidates
- **WHEN** resolution yields no candidates without an error
- **THEN** dispatch records a not-found error and continues to the next attempt

### Requirement: Terminal errors
Errors marked terminal SHALL stop failover immediately while preserving the wrapped error for classification.

#### Scenario: Client disconnect
- **WHEN** a candidate detects a disconnected client and returns a terminal cancellation
- **THEN** no remaining upstream request is issued

### Requirement: Provider-specific dispatch adjustments
Provider-specific retry and shape adjustments SHALL be applied only to the affected candidate. Copilot dispatch SHALL use the resolved instance's negotiated protocol for execution and diagnostics without forcing Chat or probing an alternate protocol after an error.

#### Scenario: Copilot single-upstream mode
- **WHEN** a Copilot candidate is prepared
- **THEN** provider authentication retry and route streaming fallback are disabled for that candidate only

#### Scenario: Same model on two accounts
- **WHEN** a virtual route has two Copilot instances advertising different endpoints for the same identifier and the first candidate fails before output
- **THEN** the next eligible candidate independently selects its own advertised endpoint and reports the protocol actually used

#### Scenario: Unsupported endpoint or stream failure
- **WHEN** a provider rejects the chosen protocol or a stream fails after output starts
- **THEN** the adapter does not replay on another endpoint and dispatch never fails over after output or cancellation

### Requirement: Correlatable provider failure diagnostics
When every candidate has failed and the gateway emits its terminal provider-failure error log, that log SHALL include the request identifier, the failing provider instance, and the upstream model, in addition to the underlying error. Client-disconnect cases SHALL retain their existing informational handling and SHALL NOT be logged as provider failures.

#### Scenario: All providers failed
- **WHEN** the gateway records a terminal provider failure after all candidates are exhausted
- **THEN** the error log carries the request identifier, provider instance, and upstream model so it can be correlated with the gateway request log

#### Scenario: Client canceled
- **WHEN** the terminal failure is a client disconnect
- **THEN** it remains an informational log and no provider-failure error is emitted

### Requirement: Cacheable-prefix channel affinity
When a request contains prompt-cache directives, channel affinity SHALL derive a non-reversible key from the ordered provider-rendered prefix through the last effective cache boundary, including model, selected cache mode, ordered tools and schemas, system blocks, cache-control values, and configured user identity.

#### Scenario: Suffix varies after breakpoint
- **WHEN** two requests have byte-equivalent canonical prefixes through the same final breakpoint and differ only after that breakpoint
- **THEN** they resolve to the same affinity key

#### Scenario: Prefix changes before breakpoint
- **WHEN** content, tool order, cache TTL, model, provider mode, or native cache key changes within the effective cached prefix
- **THEN** the request resolves to a different affinity key

### Requirement: Prompt-cache affinity across virtual and instance routing
An unexpired prompt-cache affinity record SHALL prefer the previously successful eligible virtual upstream and provider instance while preserving every remaining candidate and its relative fallback order.

#### Scenario: Virtual upstream affinity hit
- **WHEN** a virtual model's cached prefix was successfully served by a still-eligible non-leading upstream and provider instance
- **THEN** that upstream and instance are tried first and all alternatives remain available for failover

#### Scenario: Preferred provider fails
- **WHEN** the affinity-preferred provider returns a retryable failure
- **THEN** dispatch continues through the unchanged remaining candidates

### Requirement: Successful prompt-cache affinity recording
Prompt-cache affinity SHALL be recorded only for a successful non-streaming execution or a streaming execution that begins successfully, and SHALL NOT be recorded for failed, canceled, or pre-response attempts.

#### Scenario: Canceled stream
- **WHEN** an upstream stream is canceled before successful response start
- **THEN** no prompt-cache affinity record is written for that candidate

### Requirement: Independent affinity lifetime
Prompt-cache affinity expiry SHALL be configured independently of provider cache TTL and SHALL default to five minutes.

#### Scenario: One-hour provider control
- **WHEN** a request uses a one-hour provider cache TTL
- **THEN** the affinity record still uses its configured lifetime rather than silently extending to one hour

### Requirement: Bounded generation catalog freshness
Generation routing SHALL reuse ordinary provider catalog snapshots for at most
five minutes and SHALL delegate OpenAI OAuth catalog freshness to its 15-minute
provider-owned cache without adding an outer cache lifetime. Degraded, nil, or
empty discovery SHALL NOT be stored as a successful routing catalog. Concurrent
fetches for one provider lifecycle SHALL coalesce, and unsuccessful discovery
SHALL be retried on later requests after a 30-second backoff.

#### Scenario: Catalog gains a model
- **WHEN** a successful provider catalog changes and the applicable freshness interval expires
- **THEN** a subsequent successful discovery makes the new model routable without restart

#### Scenario: Initial discovery returns fallback
- **WHEN** initial discovery degrades and upstream recovers with the requested model
- **THEN** the first request after failure backoff can discover and route that model without restart

#### Scenario: Concurrent discovery failure
- **WHEN** concurrent requests require the same provider catalog during an outage
- **THEN** they share one fetch and further fetches wait until the retry interval expires

#### Scenario: Independent provider
- **WHEN** one provider catalog fetch is blocked
- **THEN** an unrelated provider's fresh catalog remains accessible without waiting for that fetch

### Requirement: Catalog lifecycle isolation
Cached generation catalogs SHALL be isolated by provider instance, type, and
current lifecycle generation. Replacement, relevant configuration or account
change, rename, and deletion SHALL invalidate obsolete ownership. A fetch begun
before invalidation MUST NOT publish into the new generation.

#### Scenario: Instance replacement
- **WHEN** a provider is replaced under the same instance ID with another type or configuration
- **THEN** subsequent routing does not reuse the previous provider's catalog

#### Scenario: Fetch races account change
- **WHEN** a catalog fetch completes after the provider is re-authenticated as another account
- **THEN** the old fetch cannot repopulate the new account's catalog cache

#### Scenario: Deleted identifier reused
- **WHEN** a provider is deleted or renamed and its old identifier is subsequently reused
- **THEN** the new owner cannot inherit the previous owner's routing catalog

### Requirement: Catalog recovery preserves routing policy
Catalog recovery SHALL preserve active-provider selection, ordinary model
enablement filtering, priority, affinity ordering, native model identifiers,
virtual-model behavior, explicit pinning, and failover alternatives.

#### Scenario: Disabled model reappears upstream
- **WHEN** refreshed discovery advertises a model disabled for ordinary routing
- **THEN** refresh does not make that provider an ordinary candidate for the disabled model

#### Scenario: Recovery across generation dialects
- **WHEN** equivalent Chat Completions, Messages, and Responses requests run after catalog recovery
- **THEN** all three resolve the same eligible model/provider set and preserve tool history

### Requirement: Evaluation capability routing
System One requests SHALL resolve only active TypeSafe instances using existing
model enablement, provider identity resolution, priority, virtual model ordering,
and explicit pinning rules. Ordinary discovery SHALL resolve advertised aliases.
An explicitly provider-qualified versioned identifier MAY reach that TypeSafe
instance even when omitted from its catalog, subject to existing explicit-routing
policy. Provider qualification SHALL remove only the recognized qualifier.

#### Scenario: Alias evaluation
- **WHEN** an unqualified `jev-latest` request matches multiple eligible TypeSafe instances
- **THEN** evaluation candidates follow existing provider ordering

#### Scenario: Version-pinned evaluation
- **WHEN** a request explicitly selects a TypeSafe instance and `jev-1.13.0`
- **THEN** that unchanged version identifier reaches only the selected instance even if discovery lists aliases alone

#### Scenario: Disabled alias
- **WHEN** a TypeSafe alias is disabled for ordinary routing
- **THEN** an unqualified request does not select that disabled model

#### Scenario: Evaluation failover
- **WHEN** an unpinned evaluation has multiple eligible candidates and the first fails with an existing retryable failure classification
- **THEN** dispatch may continue to the next eligible TypeSafe candidate while terminal cancellation stops dispatch

### Requirement: Evaluation and generation isolation
Generation dispatch SHALL exclude evaluation-only providers before upstream
execution. Explicitly selecting a TypeSafe provider for Chat Completions, Messages,
Responses, or embeddings SHALL produce a client-visible unsupported-capability
error without an upstream request. System One dispatch MUST exclude providers
that do not implement native evaluation.

#### Scenario: TypeSafe selected for chat
- **WHEN** a Chat Completions, Messages, Responses, or embeddings request explicitly selects TypeSafe
- **THEN** the gateway returns an unsupported-capability error without contacting TypeSafe

#### Scenario: Virtual model contains incompatible candidates
- **WHEN** a virtual model contains both evaluation-only and generation providers
- **THEN** each endpoint considers only candidates that support its operation and preserves the remaining candidates' relative order

### Requirement: Routing after provider identity change
After a successful provider ID change, routing SHALL use the new ID for active and primary provider selection and for virtual-model upstreams that explicitly referenced the old canonical ID. It SHALL invalidate obsolete provider-owned routing caches and SHALL NOT change native model identifiers merely because they begin with the old ID. The old ID SHALL NOT be retained as an automatic redirect; existing alias and display-name resolution remains unchanged.

#### Scenario: Active virtual-model upstream
- **WHEN** an active provider referenced by canonical ID in a virtual-model upstream is renamed
- **THEN** the upstream continues to route to the same provider under its new ID without a restart

#### Scenario: Native model identifier resembles an old prefix
- **WHEN** a stored or requested native model ID starts with the old provider ID followed by a slash
- **THEN** the rename does not blindly rewrite the native model ID

#### Scenario: Old external explicit reference
- **WHEN** an external client uses the old ID as a provider reference after rename
- **THEN** it is not automatically redirected to the renamed provider, although existing alias or display-name resolution still applies

### Requirement: Equivalent Claude version spellings on Copilot
Generation routing SHALL prefer the exact enabled Copilot ID per instance, then accept an advertised equivalent `claude-{family}-{major}.{minor}` or `claude-{family}-{major}-{minor}` for opus, sonnet or haiku. It MUST preserve version digits and bind the selected instance's advertised ID and protocol. It MUST NOT infer a newer model or rewrite namespaced, dated or suffixed identifiers through this rule.

#### Scenario: Qualified alias
- **WHEN** a recognized Copilot qualifier selects an account listing only `claude-opus-4.7` and the requested bare model is `claude-opus-4-7`
- **THEN** that account alone receives `claude-opus-4.7` using its discovered endpoint

#### Scenario: Exact ID takes precedence
- **WHEN** one account advertises both spellings of the same version
- **THEN** that account receives the exact requested ID regardless of catalog order

### Requirement: Discovery failure isolation
Incomplete discovery SHALL allow other eligible candidates to execute. An unsuccessful lookup with incomplete discovery MUST remain distinguishable from a confirmed model miss. A later missing model MUST NOT mask an attempted generation failure.

#### Scenario: One provider is unavailable
- **WHEN** one catalog fails and another advertises the requested model
- **THEN** the healthy provider remains eligible
