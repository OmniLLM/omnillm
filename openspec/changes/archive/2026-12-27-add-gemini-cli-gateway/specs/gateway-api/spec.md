## ADDED Requirements

### Requirement: Gemini CLI generation routes
The gateway SHALL accept POST requests at `/v1beta/models/{model}:generateContent` for JSON and `/v1beta/models/{model}:streamGenerateContent?alt=sse` for SSE. The path model MUST use normal generation resolution, including native identifiers, provider qualifiers, virtual models and failover, without forcing a Google provider or inferring a protocol from a model name.

#### Scenario: Native CLI stream
- **WHEN** Gemini CLI requests streaming generation for an available model
- **THEN** the gateway flushes Gemini `data:` JSON events with one successful finish reason, no `[DONE]` sentinel and no duplicate final content

#### Scenario: Provider-qualified model
- **WHEN** the requested path contains a provider qualifier and a slash-containing model ID
- **THEN** the same full-ID-first lookup and qualifier fallback as other generation routes applies, and the model's provider selects its upstream protocol

#### Scenario: JSON with an eligible cached response
- **WHEN** a JSON generation request matches a complete cached canonical generation
- **THEN** the gateway returns Gemini JSON with the same candidate parts and finish reason without another provider call

### Requirement: Gemini gateway safeguards
Gemini requests SHALL use existing proxy authentication, concurrency, body limits, cancellation, cache policy, usage accounting and payload-free diagnostics. The gateway MUST NOT forward client credentials to providers.

#### Scenario: Gateway authentication
- **WHEN** a protected Gemini request supplies only a query key or no credentials
- **THEN** the gateway returns HTTP 401 before dispatch, while a valid gateway bearer token permits the request

#### Scenario: Invalid input
- **WHEN** a recognized generation action receives malformed JSON, missing contents or an oversized body
- **THEN** the gateway returns a structured error with HTTP 400 for invalid input or 413 for excess size without provider execution

#### Scenario: Stream interrupted
- **WHEN** an upstream fails after stream output begins
- **THEN** the gateway emits a terminal in-band error without retry, failover or a successful finish reason

#### Scenario: Client disconnect
- **WHEN** the client cancels during generation
- **THEN** upstream work is cancelled and no further candidate is started
