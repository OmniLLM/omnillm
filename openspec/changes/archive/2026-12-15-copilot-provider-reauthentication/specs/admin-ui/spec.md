## ADDED Requirements

### Requirement: Recover an existing Copilot account
The Providers page SHALL offer Re-authorize on existing Copilot cards, retain manual token entry, and display Re-auth required in preference to a healthy Active badge on confirmed rejection while preserving activation controls.

#### Scenario: Device sign-in
- **WHEN** the operator starts Re-authorize
- **THEN** the page identifies the selected account, displays the GitHub verification link and user code, and offers cancellation while awaiting that attempt

#### Scenario: Unsuccessful attempt
- **WHEN** the attempt expires, fails or is cancelled
- **THEN** polling stops, the outcome is visible and the operator can retry without recreating the account

#### Scenario: Successful sign-in
- **WHEN** the selected attempt completes successfully
- **THEN** the page automatically requests one fresh catalog for that instance and updates its health and model counts

#### Scenario: Discovery outage after successful login
- **WHEN** the follow-up refresh fails temporarily
- **THEN** the page distinguishes successful login from failed discovery, retains previous successful model data when available and offers refresh retry
