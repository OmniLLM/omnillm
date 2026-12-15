## ADDED Requirements

### Requirement: Copilot discovery authentication health
Copilot SHALL distinguish rejection of the current GitHub credential from ordinary IDE token expiry and temporary service errors. Discovery MUST NOT send a known-expired token after failed renewal or replace a successful catalog with fallback data.

#### Scenario: Renewal rejected
- **WHEN** GitHub returns 401 during renewal for the current account
- **THEN** discovery reports reauthorization required for that instance without sending the expired token to the models endpoint

#### Scenario: Temporary outage
- **WHEN** renewal times out or returns a server error without evidence of credential rejection
- **THEN** discovery reports a temporary failure and does not mark the account as requiring sign-in

#### Scenario: Recovery supersedes an old failure
- **WHEN** new credentials are validated and committed and a previous renewal later fails
- **THEN** the old result cannot restore the rejection state or replace the new credentials
