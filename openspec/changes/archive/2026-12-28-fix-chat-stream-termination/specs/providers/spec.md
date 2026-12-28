## ADDED Requirements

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
