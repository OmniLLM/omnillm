## Why

Gemini CLI 0.74.1 reached OmniLLM but received HTTP 404 on its first
`POST /v1beta/models/{model}:streamGenerateContent`. The existing Google
provider sends requests to Google; it does not accept Gemini clients.

## What Changes

- Accept Gemini CLI generation directly at `/v1beta/models/{model}:generateContent`
  (JSON) and `/v1beta/models/{model}:streamGenerateContent?alt=sse` (SSE).
- Translate instructions, conversation, generation controls, function declarations,
  calls and results through CIF. Return Gemini candidates, usage and finish reasons.
- Use normal gateway authentication, routing, caching and accounting. Document
  Gemini CLI API-key mode with bearer authentication and the gateway base URL.
  Keep model names dynamic and upstream protocol selection provider-owned.
- Verify the original failing CLI request and five sequential native tool reads
  through the proxy, alongside the existing coding clients.

## Capabilities

### New Capabilities

None. Gemini is another client dialect of the existing generation gateway.

### Modified Capabilities

- `gateway-api`: Add protected Gemini JSON and SSE generation routes.
- `cif-translation`: Map Gemini inputs and outputs, including tool continuations.
- `model-compatibility-testing`: Include Gemini in deterministic client coverage.

## Impact

Changes the Go router, generation handlers, ingestion, serialization, compatibility
fixtures and English/Chinese setup documentation. No new provider, dependency,
credential store, model list or external bridge. This targets API-key generation,
not Google account login, Vertex AI or a complete Google API mirror.
