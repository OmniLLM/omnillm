import { expect, test, mock } from "bun:test"
import {
  providerAuthPresentation,
  recoverCopilot,
} from "../../frontend/src/pages/providers/copilotRecovery"

test("rejected active account keeps manual sign-in but loses the healthy badge", () => {
  const account = {
    id: "one",
    name: "One",
    type: "github-copilot",
    isActive: true,
    authStatus: "unauthenticated" as const,
    reauth_required: true,
  }
  expect(providerAuthPresentation(account)).toEqual({
    status: "Re-auth required",
    manualAction: "Use token",
  })
  expect(
    providerAuthPresentation({
      ...account,
      reauth_required: false,
      authStatus: "authenticated",
    }).status,
  ).toBe("Active")
})

test("device recovery identifies the account and separates refresh failure", async () => {
  const request = mock(async (_path: string, _method: string) => ({
    provider_id: "one",
    is_new: false,
    status: request.mock.calls.length === 1 ? "confirm" : "complete",
    login: "alice",
  }))
  const refresh = mock(async () => {
    throw new Error("offline")
  })
  const confirm = mock(async () => true)
  const result = await recoverCopilot("one", new AbortController().signal, {
    start: async () => ({
      status: "pending",
      flow_id: "attempt",
      provider_id: "one",
      is_new: false,
      authorization_url: "https://github.com/login/device",
      user_code: "CODE",
    }),
    request,
    refresh,
    confirm,
    instructions: (url, code) => {
      expect(url).toBe("https://github.com/login/device")
      expect(code).toBe("CODE")
    },
  })
  expect(confirm).toHaveBeenCalledWith("alice")
  expect(request).toHaveBeenCalledWith("attempt/confirm", "POST")
  expect(refresh.mock.calls).toEqual([["one"]])
  expect(result).toBe("refresh_failed")
})

test("closing device instructions cancels only that attempt and stops polling", async () => {
  const controller = new AbortController()
  const request = mock(async () => ({
    status: "pending",
    provider_id: "one",
    is_new: false,
  }))
  const refresh = mock(async () => {})
  await recoverCopilot("one", controller.signal, {
    start: async () => ({
      status: "pending",
      flow_id: "old",
      provider_id: "one",
      is_new: false,
      authorization_url: "https://github.com/login/device",
      user_code: "CODE",
    }),
    request,
    refresh,
    confirm: async () => false,
    instructions: () => controller.abort(),
  })
  expect(request.mock.calls).toEqual([["old", "DELETE"]])
  expect(refresh).not.toHaveBeenCalled()
})
