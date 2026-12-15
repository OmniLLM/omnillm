# helm-deployment Specification

## Purpose
Define portable Kubernetes packaging for the gateway and its optional supporting services.
## Requirements
### Requirement: Environment independent chart
The chart SHALL use operator values for placement, image, storage, proxy and gateway integration and reference existing Secrets.

#### Scenario: Existing deployment
- **WHEN** the operator renders the chart with the existing release name, namespace and complete overrides
- **THEN** resource identities, access restrictions, routes and volume bindings match the original deployment

#### Scenario: Default persistence
- **WHEN** the operator does not opt into a compatible external database image configuration
- **THEN** the chart preserves SQLite storage and does not start PostgreSQL or migrate data

### Requirement: Externally managed browser authentication
The chart SHALL select an operator-provided authentication middleware for the UI only when configured and SHALL retain the existing API routes and UI response headers.

#### Scenario: Shared sign-in
- **WHEN** the operator sets the UI middleware name
- **THEN** the UI references that namespace-local middleware instead of Basic auth and API routes retain their existing filters

#### Scenario: Default installation
- **WHEN** the setting is empty
- **THEN** the original Basic auth middleware protects the UI

### Requirement: Portal navigation
The chart SHALL optionally show links to the portal and its sign-out flow without handling user credentials or changing the API routes.

#### Scenario: Portal enabled
- **WHEN** an operator enables portal navigation on a Gateway deployment
- **THEN** the admin document includes accessible Applications and Sign out links on the configured HTTPS hostname

#### Scenario: Standalone
- **WHEN** portal navigation is omitted
- **THEN** no navigation overlay or additional startup steps are rendered

