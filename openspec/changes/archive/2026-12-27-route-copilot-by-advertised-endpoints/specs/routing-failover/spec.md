## MODIFIED Requirements

### Requirement: Provider-specific dispatch adjustments
Provider-specific retry and shape adjustments SHALL be applied only to the affected candidate. Copilot dispatch SHALL use the resolved instance's negotiated protocol for execution and diagnostics without forcing Chat or probing an alternate protocol after an error.

#### Scenario: Copilot single-upstream mode
- **WHEN** a Copilot candidate is prepared
- **THEN** provider authentication retry and route streaming fallback are disabled for that candidate only

#### Scenario: Same model on two accounts
- **WHEN** a virtual route has two Copilot instances advertising different endpoints for the same identifier and the first candidate fails before output
- **THEN** the next eligible candidate independently selects its own advertised endpoint and reports the protocol actually used

#### Scenario: Unsupported endpoint or stream failure
- **WHEN** a provider rejects the chosen protocol or a stream fails after output starts
- **THEN** the adapter does not replay on another endpoint and dispatch never fails over after output or cancellation
