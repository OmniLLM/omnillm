## MODIFIED Requirements

### Requirement: Coding-agent client tool-loop verification
Changes affecting ingestion, canonical tool calls or results, provider transforms, response streaming, or prompt-cache controls SHALL retain deterministic multi-turn tool-loop coverage for Claude Code, Codex CLI, Droid, GitHub Copilot CLI custom-provider mode, OpenCode and Grok Build CLI. They SHALL run bounded live client smoke tests when the corresponding local client and compatible model configuration are available. Verification MUST use only Claude models for Claude Code and only GPT models for Codex CLI. When an affected client shape supports structured function-result content, verification SHALL include a standards-compliant non-string output continuation in addition to the ordinary string-result loop.

#### Scenario: Deterministic client-shape coverage
- **WHEN** a prompt-cache, streaming or tool-call compatibility change is verified
- **THEN** automated tests exercise all six client histories across the affected Anthropic, Chat Completions and Responses shapes with five sequential calls, five correctly associated results, preserved cache semantics and a terminal continuation without a sixth call

#### Scenario: OpenCode and Grok Build custom endpoints
- **WHEN** the compatibility suite runs OpenCode and Grok Build CLI in OpenAI-compatible Chat Completions mode
- **THEN** each named case exercises its tool definitions, distinct call IDs, argument and result history through the gateway and verifies terminal text

#### Scenario: Deterministic structured function output
- **WHEN** Responses function-result ingestion or replay is verified
- **THEN** automated tests exercise string, empty, text-list, mixed multimodal-list, and malformed-list outputs through ingestion, canonical preservation, native Responses replay, textual provider fallback, and route dispatch

#### Scenario: Configured local clients
- **WHEN** any of the six clients and a compatible local OmniLLM model route are available
- **THEN** verification runs a bounded live smoke on an isolated fresh-port gateway that performs at least five sequential native tool calls, observes each result before issuing the next call, reaches a terminal assistant response, and exits successfully

#### Scenario: Required model family is unavailable
- **WHEN** Claude Code has no verified Claude route or Codex CLI has no verified GPT route
- **THEN** verification records the unavailable family as a skip and does not substitute another model

#### Scenario: Configured structured-output client
- **WHEN** a locally available coding client can deterministically emit a standards-compliant structured `function_call_output`
- **THEN** verification additionally observes successful continuation after that non-string result and a terminal response

#### Scenario: Live client unavailable
- **WHEN** a live smoke cannot run because its executable, authentication, safe temporary custom-provider configuration, model route, gateway, or deterministic structured-output mechanism is unavailable
- **THEN** verification records the concrete skip reason while deterministic client-shape regression coverage remains required

#### Scenario: Live client produces incomplete loop
- **WHEN** a configured live client produces fewer than five calls, duplicate or missing markers, an association error, an unexpected sixth call, no terminal response, or a non-zero exit
- **THEN** verification reports failure rather than skip

## ADDED Requirements

### Requirement: Auditable client verification
CI SHALL check the six-client deterministic matrix and validate sanitized client verification records for affected changes. It MUST distinguish real inference from synthetic fixtures and real clients using a simulated provider. It MUST NOT require credentials for ordinary CI runs.

#### Scenario: Invalid evidence
- **WHEN** a required client is missing, a reported pass uses an incompatible model family or incomplete loop, or a skip has no concrete reason
- **THEN** verification fails and identifies the client and invalid condition

#### Scenario: Live evidence
- **WHEN** verification reports a successful live client run
- **THEN** the record identifies the client, model, route, execution mode, ordered call and observed result counts, terminal continuation and successful exit without credentials, prompts or tool payloads
