import type { Provider } from "@/api"

export function providerAuthPresentation(provider: Provider) {
  const activation = provider.isActive ? "Active" : "Inactive"
  return {
    status: provider.reauth_required ? "Re-auth required" : activation,
    manualAction:
      provider.type === "github-copilot" ? "Use token" : "Authorize",
  }
}

export interface LoginResult {
  status: string
  provider_id: string
  is_new: boolean
  flow_id?: string
  authorization_url?: string
  user_code?: string
  login?: string
  error?: string
}

interface RecoveryActions {
  start: (id: string) => Promise<LoginResult>
  request: (
    path: string,
    method: "GET" | "POST" | "DELETE",
  ) => Promise<LoginResult>
  instructions: (url: string, code: string) => void
  confirm: (login: string) => Promise<boolean>
  refresh: (id: string) => Promise<unknown>
}

function nextPoll(signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    const finish = () => {
      clearTimeout(timer)
      signal.removeEventListener("abort", finish)
      resolve()
    }
    const timer = setTimeout(finish, 1500)
    signal.addEventListener("abort", finish, { once: true })
  })
}

export async function recoverCopilot(
  id: string,
  signal: AbortSignal,
  actions: RecoveryActions,
) {
  const start = await actions.start(id)
  if (
    start.provider_id !== id
    || start.is_new
    || !start.flow_id
    || !start.user_code
    || start.authorization_url !== "https://github.com/login/device"
  ) {
    throw new Error("Invalid GitHub device login response")
  }
  const flow = encodeURIComponent(start.flow_id)
  let finished = false
  try {
    if (!signal.aborted)
      actions.instructions(start.authorization_url, start.user_code)
    let confirm = false
    const canceled = () => signal.aborted
    while (!canceled()) {
      const result =
        confirm ?
          await actions.request(`${flow}/confirm`, "POST")
        : await actions.request(flow, "GET")
      if (result.provider_id !== id || result.is_new)
        throw new Error("Unexpected GitHub login target")
      if (result.status === "complete") {
        finished = true
        try {
          await actions.refresh(id)
          return "complete"
        } catch {
          return "refresh_failed"
        }
      }
      if (signal.aborted) break
      if (result.status === "confirm" && result.login && !confirm) {
        confirm = await actions.confirm(result.login)
        if (!confirm) break
      } else if (result.status === "pending") {
        await nextPoll(signal)
      } else {
        throw new Error(
          result.error || "GitHub login expired or failed. Try again.",
        )
      }
    }
    return "canceled"
  } finally {
    if (!finished) await actions.request(flow, "DELETE").catch(() => undefined)
  }
}
