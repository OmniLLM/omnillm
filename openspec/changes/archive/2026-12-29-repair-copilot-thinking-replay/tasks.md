## 1. Specification and tests
- [x] 1.1 Validate proposal and deltas strictly.
- [x] 1.2 Reproduce failed continuation, missing signatures and incorrect error status in regression tests.

## 2. Implementation
- [x] 2.1 Repair native replay and preserve signatures on visible thinking blocks.
- [x] 2.2 Classify native validation failures and return safe HTTP 400 errors.

## 3. Verification
- [x] 3.1 Run six-client checks and record sanitized evidence.
- [x] 3.2 Run strict spec checks, Bun lint, typecheck, tests and build, Go vet, build and race tests.
