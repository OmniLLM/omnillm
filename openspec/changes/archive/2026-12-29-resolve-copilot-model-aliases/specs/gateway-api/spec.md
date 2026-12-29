## ADDED Requirements

### Requirement: Generation model resolution errors
Chat Completions, Messages, Responses and Gemini generation SHALL return HTTP 404 with `model_not_found` when healthy catalogs confirm no eligible model. They SHALL return HTTP 503 for unresolved discovery failures. Public errors MUST NOT expose provider diagnostics or hidden virtual route details.

#### Scenario: Unavailable Claude version
- **WHEN** the requested version and equivalent spelling are absent from all eligible healthy catalogs
- **THEN** the gateway returns a 404 with guidance to check `/v1/models` without starting generation

#### Scenario: Incomplete discovery
- **WHEN** discovery fails or returns degraded data and no route succeeds or attempts generation
- **THEN** the gateway returns a retryable 503 without revealing the discovery error
