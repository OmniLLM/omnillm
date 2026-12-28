## Why

Nine Bun gate tests failed with a misleading comparison-base error when Git
required signed commits and the temporary fixture could not sign. The tests
ignored the failed setup command and evaluated a repository with no `HEAD`.

## What Changes

- Make only the disposable fixture commit independent of signing configuration.
- Check each Git setup operation before gate evaluation, attribute errors to the
  failed operation and clean up the test's own temporary directory.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `spec-governance`: Require reproducible Git fixtures and actionable setup failures.

## Impact

This is a test-harness correction with no runtime behavior impact. It changes
neither the real specification gate nor signing settings for contributors,
their repositories or CI.
