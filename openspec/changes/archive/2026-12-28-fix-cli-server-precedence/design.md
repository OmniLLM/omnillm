## Context

The root command registers a non-empty default, while `NewClient` replaces the
environment address whenever it reads a non-empty flag. Existing test roots
often put the intended test server directly in that default.

## Goals / Non-Goals

**Goals:** Correct address selection once for all CLI admin calls, including
provider login, while preserving help text and trailing-slash handling.

**Non-Goals:** No change to server listen addresses, key resolution or the
operator's persisted configuration.

## Decisions

Use the flag's explicit-set state rather than comparing its value to port 5000.
An operator can explicitly select the default even when the environment names
another host. Otherwise prefer a non-empty environment value, then the
registered default, retaining the local fallback for roots without that flag.
Resolve the address once; a connection failure must not redirect the request
to a different server.

## Risks / Trade-offs

An existing environment variable will now take effect. Verify the real root
with distinct loopback endpoints and dummy data. Explicit `--server` provides
an immediate override without a migration.
