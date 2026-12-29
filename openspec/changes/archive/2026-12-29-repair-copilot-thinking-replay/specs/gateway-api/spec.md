## ADDED Requirements

### Requirement: Messages signature fidelity
Anthropic Messages output SHALL preserve thinking signatures on visible blocks and SHALL retain an explicit thinking string for signed blocks even when empty.

#### Scenario: Streamed thinking ends with a signature
- **WHEN** an opted-in client receives a signed thinking block
- **THEN** its signature delta reaches the corresponding block before that block closes

### Requirement: Copilot Messages validation status
The gateway SHALL map a terminal native Copilot Messages HTTP 400 invalid_request_error to a sanitized HTTP 400 invalid_request_error without replaying the stream as non-streaming.

#### Scenario: Invalid conversation history
- **WHEN** the native Messages provider rejects a request with a structured invalid_request_error before streaming
- **THEN** the client receives HTTP 400 with no raw upstream payload and no transient failure indication
