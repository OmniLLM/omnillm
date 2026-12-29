## Why

`omnillm provider login` contacted port 5000 despite `OMNILLM_SERVER` pointing
to an isolated gateway. The root command's default flag value was treated as an
explicit operator choice.

## What Changes

- Give only an explicitly supplied, non-empty `--server` precedence over the
  environment. Keep the existing local default and trailing-slash normalization.
- Exercise the production flag registration with a real command and loopback
  admin endpoint, not just test roots whose default is already the test server.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cli-ops-config`: Clarify explicit, environment-only and default address selection.

## Impact

Only CLI admin requests with a configured environment and no explicit server
override change destination. Server bind options, authentication and defaults
for unconfigured users do not change.
