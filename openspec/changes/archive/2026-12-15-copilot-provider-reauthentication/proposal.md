## Why

An enabled Copilot account can show Active even after GitHub rejects its credentials. Model refresh then reports only a degraded catalog. The existing account form accepts a token but offers no GitHub device sign-in, making recovery difficult for operators managing multiple accounts.

## What Changes

- Offer Re-authorize on existing Copilot cards using GitHub device login, alongside manual token entry.
- Preserve the selected instance, routing, model choices and history through recovery. Isolate concurrent attempts and protect against signing into the wrong account.
- Surface verified credential rejection separately from activation and transient discovery failures. Avoid retrying discovery with known-expired credentials.
- Refresh models after successful login and report refresh failures separately while retaining the last good catalog.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `providers`: distinguish rejected credentials from temporary Copilot failures.
- `admin-api`: expose sanitized recovery status and bind device login to the selected instance.
- `admin-ui`: provide in-place recovery, account-specific feedback and automatic catalog refresh.

## Impact

Changes Copilot token exchange and discovery, admin login and provider responses, and the React Providers page. Reuses existing authenticated endpoints and credential storage. No migration or new dependency is planned.
