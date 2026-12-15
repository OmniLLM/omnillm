## Why
An administrator who entered via the SSO proxy needs a visible way back to the portal and to sign out.

## What Changes
Allow an optional portal origin on the Helm deployment. Show links on the administration page for that origin. No runtime API, authentication, provider or persistence behavior changes.

## Capabilities
### Modified Capabilities
- `helm-deployment`: opt-in browser navigation for portal deployments.

## Impact
Only the enabled gateway workload receives a view overlay. Standalone deployments stay unchanged.
