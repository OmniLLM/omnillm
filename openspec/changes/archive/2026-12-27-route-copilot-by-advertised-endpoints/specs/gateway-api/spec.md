## ADDED Requirements

### Requirement: Native Copilot Messages request fidelity
For validated Messages input routed to Copilot Messages, the gateway SHALL preserve compatible body fields, `anthropic-version` and `anthropic-beta` values without bypassing gateway validation, model resolution, or provider policy. It MUST NOT forward inbound credentials, arbitrary headers or native request data to another protocol.

#### Scenario: Native request
- **WHEN** a valid Messages request includes ordered content blocks, additional compatible fields and multiple beta values
- **THEN** Copilot receives the original body when unchanged, or only required model and policy adjustments, with the version and beta values intact and Copilot's own authentication

#### Scenario: Incompatible protocol or provider
- **WHEN** another candidate handles the same request outside the Copilot Messages path
- **THEN** it receives its normal canonical translation without Copilot-specific raw input or forwarded headers

#### Scenario: Unrepresented request semantics
- **WHEN** native request fields or protocol options affect generation but the canonical cache key cannot distinguish them
- **THEN** the gateway bypasses exact-cache lookup and storage rather than replaying an incompatible response
