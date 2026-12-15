## ADDED Requirements
### Requirement: Portal navigation
The chart SHALL optionally show links to the portal and its sign-out flow without handling user credentials or changing the API routes.

#### Scenario: Portal enabled
- **WHEN** an operator enables portal navigation on a Gateway deployment
- **THEN** the admin document includes accessible Applications and Sign out links on the configured HTTPS hostname

#### Scenario: Standalone
- **WHEN** portal navigation is omitted
- **THEN** no navigation overlay or additional startup steps are rendered
