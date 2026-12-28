# Agent instructions

This repository is spec-driven. Before changing code, tests, dependencies, or build/runtime configuration, read and follow `CLAUDE.md`, `openspec/config.yaml`, and the applicable current-state specs under `openspec/specs/`.

No implementation may begin without a strictly valid, human-approved OpenSpec change containing the required proposal, delta specs, design, and tasks. Do not edit current-state requirement content directly; archive validated deltas into it.

## Coding-agent compatibility

Test client-facing changes against Claude Code, Codex CLI, GitHub Copilot CLI (custom-provider mode), OpenCode, Grok Build CLI, and Droid. Use **only Claude models for Claude Code** and **only GPT models for Codex CLI**.

**If a required CLI is missing from `PATH`, download it and run the same tests.** Use the vendor's official release or package for the host platform and verify its published checksum when available. Install into a temporary directory, use an isolated home and workspace, and clean up afterward. Do not change global installations or project dependencies. A version check alone is not a compatibility test.

For changes to request ingestion, CIF tool calls or results, tool translation, provider transforms, prompt-cache controls, or response streaming, add deterministic regression coverage for every affected API shape. For each installed or downloaded client with a compatible local model configuration, run a bounded live smoke test with five sequential native tool calls. The client must observe each result before issuing the next call, produce a final response after the last result without a sixth call, and exit successfully.

If no compatible authenticated route is available, run the same five-call test through OmniLLM with a simulated provider where supported. Record it as `simulated`, separately from the live skip. Never substitute a different model family.

Record sanitized call and result counts and evidence of the final response in the affected change's [`client-verification.json`](CONTRIBUTING.md#coding-agent-verification). Use `executable-not-found` only if the download attempt could not provide a runnable CLI, and document the blocker in `tasks.md`. Give a concrete reason for every live skip. A failed test is not a skip, and neither simulations nor skips waive deterministic coverage.
