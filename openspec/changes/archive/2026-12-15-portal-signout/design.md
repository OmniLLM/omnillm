## Context
Deployed images ship a compiled admin HTML entrypoint and versioned assets.

## Goals / Non-Goals
Reuse those assets and existing gateway authorization. Never embed an API key or a session in navigation.

## Decisions
Use a non-root init container to compose a temporary view from the packaged HTML in a read-only image volume referencing the same application image. This supports images without a shell. Use only the validated gateway hostname for destinations. Mount the resulting entrypoint read-only. Disable the feature by default.

## Risks / Trade-offs
Fail startup when a required entrypoint is missing; disable the setting to roll back. Verify that generated paths and API routes remain stable.
