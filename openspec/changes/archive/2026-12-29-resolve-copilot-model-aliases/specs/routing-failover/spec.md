## ADDED Requirements

### Requirement: Equivalent Claude version spellings on Copilot
Generation routing SHALL prefer the exact enabled Copilot ID per instance, then accept an advertised equivalent `claude-{family}-{major}.{minor}` or `claude-{family}-{major}-{minor}` for opus, sonnet or haiku. It MUST preserve version digits and bind the selected instance's advertised ID and protocol. It MUST NOT infer a newer model or rewrite namespaced, dated or suffixed identifiers through this rule.

#### Scenario: Qualified alias
- **WHEN** a recognized Copilot qualifier selects an account listing only `claude-opus-4.7` and the requested bare model is `claude-opus-4-7`
- **THEN** that account alone receives `claude-opus-4.7` using its discovered endpoint

#### Scenario: Exact ID takes precedence
- **WHEN** one account advertises both spellings of the same version
- **THEN** that account receives the exact requested ID regardless of catalog order

### Requirement: Discovery failure isolation
Incomplete discovery SHALL allow other eligible candidates to execute. An unsuccessful lookup with incomplete discovery MUST remain distinguishable from a confirmed model miss. A later missing model MUST NOT mask an attempted generation failure.

#### Scenario: One provider is unavailable
- **WHEN** one catalog fails and another advertises the requested model
- **THEN** the healthy provider remains eligible
