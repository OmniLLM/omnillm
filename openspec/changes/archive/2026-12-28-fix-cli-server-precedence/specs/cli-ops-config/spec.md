## MODIFIED Requirements

### Requirement: Server address resolution
The CLI SHALL resolve the admin server from an explicitly supplied non-empty `--server`, then non-empty `OMNILLM_SERVER`, then `http://127.0.0.1:5000`, and SHALL remove trailing slashes. A flag's registered default MUST NOT override the environment.

#### Scenario: Flag overrides environment
- **WHEN** both the flag and environment variable are set
- **THEN** outbound requests use the flag value even if it equals the documented default

#### Scenario: Environment only
- **WHEN** `OMNILLM_SERVER` points to a non-default gateway with a trailing slash and `provider login` runs without `--server`
- **THEN** the login request targets that gateway with a single slash before the admin path

#### Scenario: No override
- **WHEN** neither source supplies a non-empty address
- **THEN** the CLI uses `http://127.0.0.1:5000`
