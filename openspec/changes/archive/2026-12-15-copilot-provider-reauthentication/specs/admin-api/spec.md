## ADDED Requirements

### Requirement: Existing Copilot device login isolation
The authenticated admin API SHALL bind device login to the selected existing Copilot instance and attempt. It MUST preserve instance ID, alias, name, activation, priority, routing references, model choices and usage history.

#### Scenario: Two configured accounts
- **WHEN** an operator completes device login for one existing account
- **THEN** only that instance receives validated credentials and the completed result identifies the original ID with `is_new` false

#### Scenario: Unsafe or incomplete replacement
- **WHEN** a login is cancelled, expires, fails validation or persistence, conflicts with a known account identity, or completes after supersession
- **THEN** no existing instance is deleted and neither account's effective or durable credentials are overwritten by that attempt

### Requirement: Actionable Copilot admin status
Provider listing and explicit model refresh SHALL expose a sanitized `reauth_required` indication for confirmed credential rejection independently of activation.

#### Scenario: Rejected renewal during manual refresh
- **WHEN** an enabled account cannot renew because GitHub rejected its credential
- **THEN** refresh gives a sign-in instruction and listing shows the condition for that account without exposing credentials or raw upstream responses
