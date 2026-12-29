## Why

Claude clients use both dashed and dotted minor versions. Exact-only Copilot routing rejects equivalent advertised IDs, and the gateway can make a missing model look like a retryable upstream failure. Discovery failures currently disappear during resolution.

## What Changes

- Resolve equivalent Claude version spellings against each enabled Copilot catalog before binding the advertised protocol.
- Distinguish absent models from incomplete discovery and preserve generation failures during fallback.

## Capabilities

### Modified Capabilities
- `routing-failover`: instance-specific catalog matching and error classification.
- `gateway-api`: actionable errors for generation requests.

## Impact

Generation routing and error handling only. No credentials, persistent data, API keys or provider configuration change.
