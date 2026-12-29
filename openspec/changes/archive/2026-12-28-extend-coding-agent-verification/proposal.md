## Why

The maintained fixture list and compatibility spec cover four coding clients,
but `AGENTS.md` also requires OpenCode and Grok Build CLI. A generic HTTP
fixture or a model named Grok is not evidence that a Grok Build session worked.

## What Changes

- Exercise all six client shapes in deterministic CI, retaining Claude Code,
  Codex CLI, GitHub Copilot CLI custom-provider mode and Droid.
- Require Claude models for Claude Code and GPT models for Codex CLI in
  verification. Do not silently switch model families.
- Check sanitized per-client evidence for five ordered tool calls, observed
  results, final continuation and exit status, or a specific prerequisite skip.
  Distinguish fixture, real CLI with a simulated provider, and live inference.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `model-compatibility-testing`: Expand the client matrix and verify its
  model-family, tool-loop and reporting rules.

## Impact

This affects compatibility tests, their verification evidence and contributor
instructions only. It has no runtime behavior impact, does not restrict gateway
model routing, and does not require inference credentials in ordinary CI.
