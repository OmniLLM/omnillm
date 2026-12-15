## Context

`CopilotAuthForm` only submits a token. Normalized login already delegates existing-instance authentication, but reads a shared active device flow. `GetToken` can return the previous token after renewal fails. Discovery then falls back to built-in models and the admin route reports only degradation.

## Goals / Non-Goals

Recover one selected account without replacing its instance. Keep activation separate from authentication. Account switching, changes to inference routing, and new credential storage are out of scope.

## Decisions

1. Reuse normalized login with the existing canonical provider reference and OAuth method. Bind the returned flow to the initiating attempt before exposing it. Reject overlapping device starts while the shared slot is occupied. Check attempt identity on polling, cancellation and commit, including repeated attempts for the same ID. Never run new-instance cleanup for an existing target.
2. Validate replacement credentials and GitHub identity on a staged provider, since live setup can mutate credentials and name before completion. Compare stable account identity where known. For legacy instances without trusted identity, show the returned login for explicit confirmation before saving. Serialize commit with credential changes, persist first, then publish and invalidate stale discovery. Discard staged state on failure. Never log user codes or credentials.
3. Classify exchange failures by HTTP status at the GitHub service boundary. Track rejection in memory per instance and credential generation. Clear on validated renewal or committed replacement. Ignore stale results. Use an error-returning discovery token path and build headers once. Avoid classifying IDE expiry alone as rejection. Keep last-good cache semantics and existing HTTP error compatibility; add optional `reauth_required` boolean and sanitized error text.
4. Use the existing card and device instructions. Stop polling on terminal state or unmount. Deduplicate completion by flow ID. Refresh that instance once after commit and await the result before reloading counts. Offer manual refresh on transient failure.

## Risks / Trade-offs

- Shared device slot limits simultaneous logins; a visible busy response is safer than redirecting approval to another account.
- Health is observational and resets to unknown on restart until the next exchange. Activation and stored configuration remain independent.
- Deploy backend first; older consoles ignore additive fields. Preserve manual token entry and legacy login endpoints. Rollback requires no database migration. Pending attempts may need restarting.
