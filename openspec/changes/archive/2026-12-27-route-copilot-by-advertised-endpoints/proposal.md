## Why

OmniLLM reads Copilot's `supported_endpoints` but collapses it to two formats,
ignores Messages, and overrides discovery with model-name checks. That can send
the wrong payload when a new model appears or an account's capabilities change.
GitHub's [model reference](https://docs.github.com/en/copilot/reference/ai-models/supported-models)
describes availability, not a fixed per-model HTTP contract.

## What Changes

- Select a supported HTTP protocol from the authenticated Copilot instance's
  catalog, preferring Messages, then Responses, then Chat Completions among
  formats that can represent the request. This priority is OmniLLM policy.
- Add native Copilot Messages execution. Preserve validated Messages input and
  protocol headers where compatible; keep Copilot authentication separate.
- Remove Copilot model lists, name and family exceptions, inferred request
  fields, and speculative cross-protocol retries. Report missing capabilities
  explicitly instead of inventing a model or endpoint.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `providers`: Discover supported endpoints and execute the matching protocol,
  including streaming, tool calls, and capability-based timeout selection.
- `routing-failover`: Keep selection and failure local to each provider attempt.
- `gateway-api`: Preserve compatible native Messages inputs without forwarding
  gateway credentials or reusing incompatible cached responses.

## Impact

Only Copilot generation and discovery change. A missing or unusable endpoint
list can now make a candidate unavailable instead of sending an unverified
request. Other providers, public URLs, authentication configuration, and
persistence formats remain unchanged. This proposal alone changes no runtime code.
