## Context

The fixture invokes Git synchronously but ignores its exit codes. A signed
commit attempt without a signer leaves `HEAD` unresolved, so unrelated gate
assertions fail during base selection.

## Goals / Non-Goals

**Goals:** Keep the fixture a real repository with a real initial commit and
make setup failures distinguishable from gate failures.

**Non-Goals:** No change to base selection, exemptions, developer configuration
or signing of real project commits.

## Decisions

Disable signing only for the temporary fixture commit with Git's per-command
option. Do not rely on a global override or a configured signing service.
Check every fixture command, including initialization, before returning the
repository. Register cleanup as soon as the test allocates its directory.

## Risks / Trade-offs

Other Git errors must still fail the test. Report the failed operation and exit
status without dumping the environment. Verify with signing enabled and with
the normal configuration; neither run requires a change to the real checkout.
