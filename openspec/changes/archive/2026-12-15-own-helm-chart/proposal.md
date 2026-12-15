## Why
Operators need to version Kubernetes packaging with the gateway rather than its deployment environment.

## What Changes
Add a reusable Helm chart with external values. No application runtime behavior changes.

## Capabilities
### New Capabilities
- `helm-deployment`: render gateway and optional dependencies without embedding site settings.

## Impact
Chart, deployment documentation and rendering checks only. No data migration or new database support.
