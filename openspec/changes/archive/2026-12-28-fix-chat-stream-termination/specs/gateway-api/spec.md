## MODIFIED Requirements

### Requirement: Dialect-specific streaming
The gateway SHALL stream server-sent events in the vocabulary of the requested API dialect and SHALL flush events as produced. For a connected caller a Chat Completions upstream failure after output begins MUST produce one in-band failure, never a successful terminal event, a retry, or an exact-response cache entry.

#### Scenario: OpenAI completion
- **WHEN** an OpenAI stream completes
- **THEN** it emits final chunks, optional usage, and literal `data: [DONE]`

#### Scenario: Anthropic completion
- **WHEN** an Anthropic stream completes
- **THEN** it emits named message and content events ending in `message_stop` without a DONE sentinel

#### Scenario: Mid-stream error
- **WHEN** upstream failure occurs after response headers are committed
- **THEN** an in-band dialect error event is emitted instead of changing HTTP status

#### Scenario: Chat upstream failure through multiple dialects
- **WHEN** a Chat Completions provider sends an error or truncates an answer after output has started
- **THEN** Chat Completions emits an error object without `[DONE]`, Messages emits `error` without `message_stop`, Responses emits `response.failed` without `response.completed`, and Gemini emits an error without a successful finish reason

#### Scenario: Partial answer cannot be replayed
- **WHEN** a caller repeats an otherwise cacheable request after an upstream stream failed with partial content
- **THEN** the failed stream has not populated the response cache and the new request can execute upstream
