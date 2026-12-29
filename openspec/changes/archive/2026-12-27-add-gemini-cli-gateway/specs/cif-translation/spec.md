## ADDED Requirements

### Requirement: Gemini request normalization
The gateway SHALL translate Gemini `systemInstruction`, ordered `contents`, text, inline images, function declarations, tool choice and supported generation controls into CIF without relying on a particular upstream provider.

#### Scenario: Explicit controls
- **WHEN** a caller provides user and model turns, system text, zero temperature, top-p, an output token limit and stop sequences
- **THEN** canonical history retains roles and part order, and generation controls distinguish omitted fields from supplied values

#### Scenario: CLI function declarations
- **WHEN** a tool is declared using `parameters` or `parametersJsonSchema`
- **THEN** its name, description and argument constraints are available to the selected provider in its supported schema form

### Requirement: Gemini function continuations
Gemini translation SHALL preserve ordered `functionCall` and `functionResponse` relationships, object arguments, structured results and error state. It MUST NOT invent results or attach a result to an unrelated call.

#### Scenario: Call IDs supplied
- **WHEN** multiple calls with the same name have distinct IDs and results arrive out of order
- **THEN** each result matches its explicit call ID and name, retaining the response object and a JSON fallback for text-only providers

#### Scenario: Call IDs omitted
- **WHEN** history omits IDs on calls and results
- **THEN** each call receives a distinct deterministic canonical ID and each result consumes the earliest unmatched call of that name in its turn

#### Scenario: Unmatched result
- **WHEN** a result contradicts a supplied call ID or has no matching pending call
- **THEN** the gateway rejects the history before dispatch

### Requirement: Gemini candidate serialization
The gateway SHALL serialize canonical JSON responses and stream events into Gemini `candidates` with ordered model parts, finish state and `usageMetadata` when known.

#### Scenario: Streamed function arguments
- **WHEN** arguments for multiple tool calls arrive in interleaved fragments
- **THEN** the client receives each complete `functionCall` once, in original call order with object arguments, name and available ID, without argument fragments rendered as text

#### Scenario: Terminal reason and usage
- **WHEN** a provider ends normally, requests tools or exhausts the output budget
- **THEN** the candidate reports `STOP` for normal completion or tool use and `MAX_TOKENS` for the output limit, with known prompt, candidate and total token counts
