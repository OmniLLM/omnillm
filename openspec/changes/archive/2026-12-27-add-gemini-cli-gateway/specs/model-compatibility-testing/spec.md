## ADDED Requirements

### Requirement: Gemini CLI compatibility evidence
Deterministic compatibility coverage SHALL exercise Gemini generation through the gateway in JSON and SSE modes, including native function continuations. Real-client results MUST distinguish simulated upstreams from live inference.

#### Scenario: Five native tool cycles
- **WHEN** a Gemini fixture runs against a compatible provider
- **THEN** five distinct native calls each receive their corresponding result before the next call, followed by one final text response without a sixth call

#### Scenario: Copilot protocol independence
- **WHEN** synthetic Copilot catalogs advertise Messages, Responses or Chat Completions independently for an opaque model
- **THEN** the gateway uses the advertised HTTP protocol and returns Gemini-shaped content to the caller in every case

#### Scenario: Real client evidence
- **WHEN** CLI verification is reported
- **THEN** it identifies the inbound route, upstream type, call and result counts, terminal continuation and exit status, or a concrete reason for each skipped client
