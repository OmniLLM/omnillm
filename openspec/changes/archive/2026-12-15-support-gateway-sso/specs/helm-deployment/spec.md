## ADDED Requirements
### Requirement: Externally managed browser authentication
The chart SHALL select an operator-provided authentication middleware for the UI only when configured and SHALL retain the existing API routes and UI response headers.

#### Scenario: Shared sign-in
- **WHEN** the operator sets the UI middleware name
- **THEN** the UI references that namespace-local middleware instead of Basic auth and API routes retain their existing filters

#### Scenario: Default installation
- **WHEN** the setting is empty
- **THEN** the original Basic auth middleware protects the UI
