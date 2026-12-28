## Why

The gateway returned `A` instead of `AB` when the last Chat Completions chunk
contained both `B` and `finish_reason`. The same ordering lost a complete tool
call, and a provider error followed by `[DONE]` looked like a successful answer.

## What Changes

- Process the final text, reasoning or tool delta before interpreting its finish
  reason. Keep usage reported separately after the choice.
- Complete once on `[DONE]` or clean EOF with a pending finish reason. Report
  upstream errors and premature EOF instead of silently completing or closing.
- Preserve the caller's streaming dialect, cancellation and no-replay behavior.
  Failed generations must not populate the exact-response cache.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `providers`: Define completion and failure for OpenAI-compatible Chat streams.
- `gateway-api`: Require one unambiguous in-band outcome for a connected caller.

## Impact

The affected paths are the OpenAI-compatible, shared and Copilot Chat parsers,
the downstream serializers and their regression tests. Existing CIF events,
provider selection, cache policy, non-streaming APIs and dependencies stay intact.
