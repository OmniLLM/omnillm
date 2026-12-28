## ADDED Requirements

### Requirement: Isolated comparison-base fixtures
The specification gate tests SHALL establish a real, disposable comparison commit without depending on a contributor's commit signing setup. They MUST report failed setup operations before evaluating the gate and MUST NOT change signing policy outside the fixture.

#### Scenario: Signing enabled without a local signer
- **WHEN** the test process inherits automatic commit signing but no signing service is available
- **THEN** the fixture has a reachable `HEAD` and gate assertions run without changing the contributor's Git settings

#### Scenario: Fixture setup fails
- **WHEN** a required Git setup operation fails
- **THEN** the test reports the failed operation rather than a later comparison-base error and releases its disposable directory
