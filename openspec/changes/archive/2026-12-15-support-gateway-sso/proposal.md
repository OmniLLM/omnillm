## Why
Operators with an existing identity service need one browser sign-in without changing the API contract.

## What Changes
Allow the chart to opt into a named, same-namespace Traefik authentication middleware for the web interface. No application runtime changes.

## Capabilities
### Modified Capabilities
- `helm-deployment`: optional browser SSO integration.

## Impact
Only Helm routing changes. Existing browser deployments keep Basic auth. API authentication and persistence are unchanged.
