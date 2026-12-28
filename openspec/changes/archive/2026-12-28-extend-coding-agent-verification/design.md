## Context

The existing client fixture manifest drives gateway tool-turn, cache, provider
and catalog tests. Live model-matrix HTTP requests do not launch coding clients.
The two forms of evidence must not be conflated.

## Goals / Non-Goals

**Goals:** Verify the six named clients in CI and make live outcomes reviewable
without requiring installed clients or credentials on a pull-request runner.

**Non-Goals:** No production model allowlist, new provider, model substitution,
automatic installation of agents or external inference in untrusted CI.

## Decisions

- Extend the existing manifest and turn-by-turn tests, not a separate matrix.
  Give OpenCode and Grok Build CLI distinct OpenAI-compatible tool histories.
  Exercise real serialization and replay, not just a count of fixture names.
  Keep the separate Gemini coverage.
- Use Claude and GPT family identifiers respectively in Claude Code and Codex
  verification. Validate the selected model, not the provider prefix. For live
  runs require a known compatible route; skip unresolved routes rather than
  guessing from an alias. Never classify an arbitrary fixture model as a live
  inference result.
- Reuse the CI change-file comparison to check a sanitized `client-verification.json`
  alongside the affected active or archived OpenSpec change. For changes to
  ingestion, CIF, provider transforms, tool translation or streaming, require
  one live result or concrete prerequisite skip per client. Check model family,
  route, ordered call/result evidence, terminal response and exit status.
  Report simulated runs separately. Test missing, duplicate, incompatible and
  failed rows. Do not change the gate for documentation-only or unrelated changes.
- Run available clients in isolated temporary workspaces against a fresh-port
  gateway with a bounded five-step read-only task. Check each distinct result
  before the next call, then one final answer. Never store the files, raw
  transcript, credentials or tool data in the report.

## Risks / Trade-offs

CI can check the completeness and consistency of recorded live evidence, not
attest to an external run. Require deterministic regressions regardless of
skips. Document the format with the contributor instructions and apply it to
new affected diffs, without retrofitting historical archives.
