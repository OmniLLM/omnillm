import { describe, expect, onTestFinished, test } from "bun:test"
import { mkdtempSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { GATE_ERRORS, evaluateGate, isCodePath } from "../scripts/spec-gate"

function fixture(branch = "master"): string {
  const root = mkdtempSync(join(tmpdir(), "omnillm-spec-gate-"))
  onTestFinished(() => rmSync(root, { recursive: true, force: true }))
  function git(operation: string, ...args: string[]): void {
    const result = Bun.spawnSync(["git", operation, ...args], { cwd: root })
    if (result.exitCode !== 0) {
      throw new Error(`Fixture git ${operation} failed (exit ${result.exitCode})`)
    }
  }
  git("init", "-b", branch)
  git("config", "user.email", "test@example.com")
  git("config", "user.name", "Test")
  writeFileSync(join(root, "README.md"), "fixture\n")
  git("add", ".")
  git("commit", "--no-gpg-sign", "-m", "fixture")
  return root
}

function activeChange(root: string, id = "change-one", capabilities = ["gateway-api"]): string[] {
  const changeRoot = join(root, "openspec", "changes", id)
  mkdirSync(changeRoot, { recursive: true })
  writeFileSync(join(changeRoot, "proposal.md"), "## Why\nFixture\n")
  writeFileSync(join(changeRoot, "tasks.md"), "- [ ] implement\n")
  if (capabilities.length > 1) writeFileSync(join(changeRoot, "design.md"), "## Context\nFixture\n")
  const paths = [`openspec/changes/${id}/proposal.md`, `openspec/changes/${id}/tasks.md`]
  for (const capability of capabilities) {
    const specRoot = join(changeRoot, "specs", capability)
    mkdirSync(specRoot, { recursive: true })
    writeFileSync(join(specRoot, "spec.md"), `## Purpose\nA fixture purpose long enough for strict validation behavior.\n\n## ADDED Requirements\n\n### Requirement: Fixture\nThe system SHALL work.\n\n#### Scenario: Works\n- **WHEN** invoked\n- **THEN** it works\n`)
    paths.push(`openspec/changes/${id}/specs/${capability}/spec.md`)
  }
  if (capabilities.length > 1) paths.push(`openspec/changes/${id}/design.md`)
  return paths
}

describe("spec gate path classification", () => {
  test("classifies behavior-affecting paths", () => {
    expect(isCodePath("internal/server/server.go")).toBe(true)
    expect(isCodePath("frontend/src/App.tsx")).toBe(true)
    expect(isCodePath("package.json")).toBe(true)
    expect(isCodePath(".github/workflows/ci.yml")).toBe(true)
    expect(isCodePath("pkg/new-feature/feature.go")).toBe(true)
    expect(isCodePath("server.ts")).toBe(true)
    expect(isCodePath(".github/actions/build/action.yml")).toBe(true)
  })

  test("exempts specs, governance, and documentation", () => {
    expect(isCodePath("openspec/changes/x/proposal.md")).toBe(false)
    expect(isCodePath("docs/README.md")).toBe(false)
    expect(isCodePath("CLAUDE.md")).toBe(false)
  })
})

describe("mandatory OpenSpec gate", () => {
  test("reports the failed Git setup operation before evaluating a comparison base", () => {
    expect(() => fixture("invalid branch")).toThrow(/git init failed \(exit [1-9]\d*\)/)
  })

  test("rejects a code-only change", () => {
    const root = fixture()
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: ["internal/server/server.go"], repoRoot: root })
    expect(result.errors).toContain(GATE_ERRORS.codeWithoutChange)
  })

  test("accepts code with a complete active change", () => {
    const root = fixture()
    const changeFiles = activeChange(root)
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: ["internal/server/server.go", ...changeFiles], repoRoot: root })
    expect(result.errors).toEqual([])
  })

  test("accepts docs-only and spec-only diffs", () => {
    const root = fixture()
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: ["docs/README.md", "openspec/config.yaml"], repoRoot: root })
    expect(result.errors).toEqual([])
    expect(result.messages.join("\n")).toContain("No code changes")
  })

  test("requires design.md when a change spans multiple capabilities", () => {
    const root = fixture()
    const changeFiles = activeChange(root, "change-multi", ["gateway-api", "routing"])
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: changeFiles, repoRoot: root })
    expect(result.errors).toEqual([])

    rmSync(join(root, "openspec", "changes", "change-multi", "design.md"))
    const withoutDesign = evaluateGate({ baseRef: "HEAD", changedFiles: changeFiles, repoRoot: root })
    expect(withoutDesign.errors).toContain(
      "change-multi: design.md is required for changes touching multiple capabilities",
    )
  })

  test("rejects direct current-state spec edits", () => {
    const root = fixture()
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: ["openspec/specs/gateway-api/spec.md"], repoRoot: root })
    expect(result.errors).toContain(GATE_ERRORS.specsWithoutArchive)
  })

  test("rejects archived changes with unchecked tasks", () => {
    const root = fixture()
    const archive = join(root, "openspec", "changes", "archive", "change-one")
    const archiveSpec = join(archive, "specs", "x")
    mkdirSync(archiveSpec, { recursive: true })
    writeFileSync(join(archive, "proposal.md"), "## Why\nFixture\n")
    writeFileSync(join(archive, "tasks.md"), "- [ ] incomplete\n")
    writeFileSync(join(archiveSpec, "spec.md"), "## ADDED Requirements\n")
    const result = evaluateGate({ baseRef: "HEAD", changedFiles: [
      "openspec/changes/archive/change-one/proposal.md",
      "openspec/changes/archive/change-one/tasks.md",
      "openspec/changes/archive/change-one/specs/x/spec.md",
      "openspec/specs/x/spec.md",
    ], repoRoot: root })
    expect(result.errors).toContain("change-one: archived change contains unchecked tasks")
  })

  test("rejects a fake archive and archive without current-state updates", () => {
    const root = fixture()
    const fakeArchive = join(root, "openspec", "changes", "archive", "fake")
    mkdirSync(fakeArchive, { recursive: true })
    writeFileSync(join(fakeArchive, "tasks.md"), "- [x] done\n")
    const fake = evaluateGate({ baseRef: "HEAD", changedFiles: [
      "openspec/changes/archive/fake/tasks.md",
      "openspec/specs/x/spec.md",
    ], repoRoot: root })
    expect(fake.errors).toContain("fake: archived change is missing proposal.md")
    expect(fake.errors).toContain("fake: archived change is missing delta specs")

    const archiveFiles = activeChange(root, "real")
    const activeRoot = join(root, "openspec", "changes", "real")
    const archiveRoot = join(root, "openspec", "changes", "archive", "real")
    mkdirSync(join(archiveRoot, "specs", "gateway-api"), { recursive: true })
    for (const name of ["proposal.md", "tasks.md"]) {
      writeFileSync(join(archiveRoot, name), readFileSync(join(activeRoot, name), "utf8").replace("- [ ]", "- [x]"))
    }
    writeFileSync(join(archiveRoot, "specs", "gateway-api", "spec.md"), readFileSync(join(activeRoot, "specs", "gateway-api", "spec.md"), "utf8"))
    const archivedOnly = evaluateGate({ baseRef: "HEAD", changedFiles: archiveFiles.map((path) => path.replace("openspec/changes/real/", "openspec/changes/archive/real/")), repoRoot: root })
    expect(archivedOnly.errors).toContain("archived change did not update current-state specs")
  })

  test("allows a substantive emergency exemption and warns", () => {
    const root = fixture()
    const result = evaluateGate({
      baseRef: "HEAD",
      changedFiles: ["internal/server/server.go"],
      commitMessage: "fix: revert\n\nSPEC-EXEMPT: urgent security rollback required",
      repoRoot: root,
    })
    expect(result.errors).toEqual([])
    expect(result.exemption).toBe("urgent security rollback required")
    expect(result.messages.join("\n")).toContain("WARNING")
  })

  test("ignores an exemption reason that is too short to justify the bypass", () => {
    const root = fixture()
    const result = evaluateGate({
      baseRef: "HEAD",
      changedFiles: ["internal/server/server.go"],
      commitMessage: "fix: revert\n\nSPEC-EXEMPT: oops",
      repoRoot: root,
    })
    expect(result.exemption).toBeUndefined()
    expect(result.errors).toContain(GATE_ERRORS.codeWithoutChange)
  })
})

describe("coding-agent verification", () => {
  const events = ["call:1", "result:1", "call:2", "result:2", "call:3", "result:3", "call:4", "result:4", "call:5", "result:5", "terminal"]
  const claude = {
    client: "claude-code", mode: "live", status: "pass", route: "/v1/messages", model: "provider/claude-sonnet-4-6",
    nativeCalls: 5, observedResults: 5, events, exitCode: 0,
  }
  const codex = { ...claude, client: "codex-cli", route: "/v1/responses", model: "openai/gpt-5.4" }
  const skips = ["github-copilot-cli-custom-provider", "droid", "opencode", "grok-build-cli"].map((client) => ({
    client, mode: "live", status: "skip", reason: "executable-not-found",
  }))
  const report = [claude, codex, ...skips]
  const evidence = "openspec/changes/change-one/client-verification.json"

  test("requires a changed report for affected paths only", () => {
    const root = fixture()
    const files = activeChange(root)
    writeFileSync(join(root, evidence), JSON.stringify(report))
    const errorsFor = (path: string) =>
      evaluateGate({ repoRoot: root, baseRef: "HEAD", changedFiles: [...files, path] }).errors
    for (const path of [
      "internal/ingestion/from_chat_completion.go", "internal/cif/types.go", "internal/cif/prompt_cache.go",
      "internal/providers/copilot/payload.go", "internal/serialization/to_responses.go", "internal/routes/messages.go",
      "internal/translation/toolarguments/toolarguments.go", "internal/lib/responsecache/stream.go",
    ]) {
      expect(errorsFor(path).join("\n")).toContain("client-verification.json")
    }
    for (const path of ["docs/guide.md", "internal/commands/client.go", "internal/providers/copilot/auth.go", "internal/routes/admin_status.go", "internal/serialization/serialization_test.go"]) {
      expect(errorsFor(path)).toEqual([])
    }
  })

  test("accepts live passes, prerequisite skips and separately identified simulations before and after archive", () => {
    const root = fixture()
    const files = activeChange(root)
    const path = "internal/providers/shared/openai_sse.go"
    const simulation = { ...claude, client: "opencode", mode: "simulated", route: "/v1/chat/completions", model: "compatibility-model" }
    writeFileSync(join(root, evidence), JSON.stringify([...report, simulation]))
    const changed = [...files, evidence]
    expect(evaluateGate({ repoRoot: root, baseRef: "HEAD", changedFiles: [path, ...changed] }).errors).toEqual([])

    const archive = "openspec/changes/archive/2026-12-28-change-one"
    mkdirSync(join(root, "openspec/changes/archive"))
    renameSync(join(root, "openspec/changes/change-one"), join(root, archive))
    writeFileSync(join(root, archive, "tasks.md"), "- [x] done\n")
    const archived = changed.map((file) => file.replace("openspec/changes/change-one", archive))
    const input = { repoRoot: root, baseRef: "HEAD", changedFiles: [path, "openspec/specs/gateway-api/spec.md", ...archived] }
    expect(evaluateGate(input).errors).toEqual([])
    writeFileSync(join(root, archive, "client-verification.json"), JSON.stringify(report.slice(1)))
    expect(evaluateGate(input).errors.join("\n")).toContain("claude-code")
  })

  test("rejects incomplete, incompatible or unsanitized evidence without echoing payloads", () => {
    const root = fixture()
    const changedFiles = [...activeChange(root), "internal/routes/chat.go", evidence]
    function check(records: unknown[]): string {
      writeFileSync(join(root, evidence), JSON.stringify(records))
      return evaluateGate({ repoRoot: root, baseRef: "HEAD", changedFiles }).errors.join("\n")
    }
    expect(check(report.slice(1))).toContain("claude-code")
    expect(check([...report, codex])).toContain("duplicate")
    expect(check([{ ...claude, mode: "simulated" }, codex, ...skips])).toContain("claude-code")
    expect(check([claude, { ...codex, model: "gpt-5/claude-sonnet-4-6" }, ...skips])).toContain("codex-cli")
    expect(check([claude, codex, ...skips.slice(1), { ...skips[0], reason: "not tested" }])).toContain(skips[0].client)
    const copilot = { ...claude, client: skips[0].client, route: "/v1/chat/completions" }
    for (const model of ["compatibility-model", "sk-placeholder/gpt-4.1", "https://example.invalid/model"]) {
      expect(check([claude, codex, ...skips.slice(1), { ...copilot, model }])).toContain("incompatible model")
    }
    for (const [override, condition] of [
      [{ model: "claude-sonnet-4-6/gpt-5.4" }, "model"],
      [{ route: "/v1/chat/completions" }, "route"],
      [{ mode: "fixture" }, "mode"],
      [{ status: "fail" }, "status"],
      [{ nativeCalls: 4 }, "nativeCalls"],
      [{ observedResults: 4 }, "observedResults"],
      [{ events: ["call:1", "call:2", "result:1", ...events.slice(3)] }, "events"],
      [{ events: [...events.slice(0, -1), "call:6", "result:6", "terminal"] }, "events"],
      [{ events: [...events.slice(0, -2), "result:4", "terminal"] }, "events"],
      [{ events: events.slice(0, -1) }, "events"],
      [{ exitCode: 1 }, "exitCode"],
      [{ prompt: "sensitive fixture content" }, "unexpected"],
    ] as const) {
      const errors = check([{ ...claude, ...override }, codex, ...skips])
      expect(errors).toContain("claude-code")
      expect(errors).toContain(condition)
      expect(errors).not.toContain("sensitive fixture content")
    }
    writeFileSync(join(root, evidence), "{")
    expect(evaluateGate({ repoRoot: root, baseRef: "HEAD", changedFiles }).errors.join("\n")).toContain("invalid JSON")
  })
})
