## ADDED Requirements

### Requirement: Copilot thinking history replay
Native Copilot Messages forwarding SHALL omit empty unsigned assistant thinking placeholders when other content remains and preserve signed thinking, text, tool data and block order.

#### Scenario: Claude Code continues a tool turn
- **WHEN** an assistant thinking placeholder with empty thinking and signature precedes tool use and the user supplies its result
- **THEN** Copilot receives the original call and result without the placeholder

#### Scenario: Protected content
- **WHEN** the history has a signed thinking block or a thinking-shaped object inside tool arguments
- **THEN** those values survive forwarding unchanged
