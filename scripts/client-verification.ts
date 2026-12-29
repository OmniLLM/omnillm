const clientRoutes = new Map([
  ["claude-code", "/v1/messages"],
  ["codex-cli", "/v1/responses"],
  ["droid", "/v1/responses"],
  ["github-copilot-cli-custom-provider", "/v1/chat/completions"],
  ["opencode", "/v1/chat/completions"],
  ["grok-build-cli", "/v1/chat/completions"],
])

const skipReasons = new Set([
  "executable-not-found",
  "authentication-unavailable",
  "isolated-config-unavailable",
  "no-authenticated-model-route",
  "gateway-unavailable",
])
const skipFields = new Set(["client", "mode", "status", "reason"])
const runFields = new Set(["client", "mode", "status", "route", "model", "nativeCalls", "observedResults", "events", "exitCode"])
const orderedEvents = [1, 2, 3, 4, 5].flatMap((n) => [`call:${n}`, `result:${n}`]).concat("terminal")

export function requiresClientVerification(file: string): boolean {
  const path = file.replaceAll("\\", "/")
  if (!path.endsWith(".go") || path.endsWith("_test.go")) return false
  if (/^internal\/(ingestion|cif|translation|serialization)\//.test(path)) return true
  if (path.startsWith("internal/providers/")) {
    return !/\/(auth|oauth|token|callback|models|models_fetch|providermodels|doc)\.go$/.test(path)
  }
  return /^internal\/routes\/(chat|messages|responses|gemini|stream_helpers|request_body|request_extensions|response_cache|claude_code_compat|copilot_compat)\.go$/.test(path)
    || /^internal\/providerdispatch\/(prepare|executor)\.go$/.test(path)
    || path === "internal/lib/responsecache/stream.go"
}

function compatibleModel(client: string, model: unknown, live: boolean): boolean {
  if (typeof model !== "string" || model.length > 160 || !/^[a-z0-9][a-z0-9._-]*(\/[a-z0-9][a-z0-9._-]*)*$/i.test(model)) return false
  if (/(^|\/)(sk-|gh[pousr]_|github_pat_)/i.test(model)) return false
  const selected = model.slice(model.lastIndexOf("/") + 1).toLowerCase()
  if (live && /(^|[-_./])(compatibility|fixture|mock|synthetic|simulated)([-_./]|$)/i.test(model)) return false
  if (client === "claude-code") return /^claude-(?:(?:sonnet|opus|haiku|instant)-)?[0-9]/.test(selected)
  if (client === "codex-cli") return /^gpt-(?:oss-)?[0-9]/.test(selected)
  return true
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value)
}

export function validateClientVerification(text: string): string[] {
  let rows: unknown
  try {
    rows = JSON.parse(text)
  } catch (error) {
    if (!(error instanceof SyntaxError)) throw error
    return ["invalid JSON"]
  }
  if (!Array.isArray(rows)) return ["expected an array of client records"]

  const errors: string[] = []
  const seen = new Set<string>()
  for (const [index, row] of rows.entries()) {
    if (!isRecord(row) || typeof row.client !== "string" || !clientRoutes.has(row.client)) {
      errors.push(`row ${index + 1}: unknown or missing client`)
      continue
    }
    const { client, mode, status } = row
    if (mode !== "live" && mode !== "simulated") {
      errors.push(`${client}: mode must be live or simulated`)
      continue
    }
    const key = `${client}:${mode}`
    if (seen.has(key)) errors.push(`${client}: duplicate ${mode} record`)
    seen.add(key)

    const fields = status === "skip" ? skipFields : runFields
    if (Object.keys(row).some((field) => !fields.has(field))) errors.push(`${client}: unexpected field`)
    if (status === "skip" && mode === "live") {
      if (typeof row.reason !== "string" || !skipReasons.has(row.reason)) {
        errors.push(`${client}: skip requires a concrete missing prerequisite`)
      }
      continue
    }
    if (status !== "pass") {
      errors.push(`${client}: invalid status, expected pass or a live prerequisite skip`)
      continue
    }
    if (row.route !== clientRoutes.get(client)) errors.push(`${client}: incompatible route`)
    if (!compatibleModel(client, row.model, mode === "live")) errors.push(`${client}: missing or incompatible model`)
    if (row.nativeCalls !== 5) errors.push(`${client}: expected 5 nativeCalls`)
    if (row.observedResults !== 5) errors.push(`${client}: expected 5 observedResults`)
    const events = row.events
    if (!Array.isArray(events) || events.length !== orderedEvents.length || events.some((event, i) => event !== orderedEvents[i])) {
      errors.push(`${client}: events must alternate five calls and observed results before terminal`)
    }
    if (row.exitCode !== 0) errors.push(`${client}: expected exitCode 0`)
  }
  for (const client of clientRoutes.keys()) {
    if (!seen.has(`${client}:live`)) errors.push(`${client}: missing live pass or prerequisite skip`)
  }
  return errors
}
