## Why

Claude Code can replay empty unsigned thinking blocks after a tool call. Copilot rejects the history, and the gateway masks the validation failure as a retryable 502. The Messages stream also loses upstream signatures.

## What Changes

- Preserve signatures in Messages output and remove unusable empty placeholders from Copilot assistant history alongside real content.
- Report terminal native Messages invalid requests as sanitized HTTP 400 responses.

## Capabilities

### Modified Capabilities
- `providers`: Copilot native Messages continuation.
- `gateway-api`: Anthropic thinking output and validation status.

## Impact

Claude Code continuations, Copilot Messages forwarding and Anthropic serialization. No configuration or storage migrations.
