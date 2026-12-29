## 1. Specification and regression coverage
- [x] 1.1 Validate the change with strict OpenSpec validation.
- [x] 1.2 Add failing tests for alias selection, provider isolation, catalog failures and gateway errors.

## 2. Implementation
- [x] 2.1 Bind the advertised ID per Copilot candidate without changing the requested model or provider scope.
- [x] 2.2 Preserve discovery and execution failures and return structured 404 or 503 errors on generation routes.

## 3. Verification
- [x] 3.1 Run Go vet, build and race tests plus Bun lint, typecheck, tests and build.
- [x] 3.2 Verify aliases and missing models in the lab and record live six-client tool checks.
- [x] 3.3 Run the strict OpenSpec check before archiving.
