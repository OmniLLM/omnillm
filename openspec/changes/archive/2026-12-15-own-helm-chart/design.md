## Context
The downstream stack runs a PostgreSQL-capable build. The baseline persistence contract is SQLite.

## Goals / Non-Goals
Package the existing resources without changing application code, persistence contracts or running migrations.

## Decisions
Use deploy/helm/omnillm. Gate external dependencies and Traefik routes behind explicit values. Keep deployment-specific names, node selection, image and proxy overrides outside this repository. Preserve PVCs and authenticated routing when enabled.

## Risks / Trade-offs
An incompatible image could fail startup. Require explicit opt-in and check rendered manifests before switching GitOps sources.

## Migration Plan
Pin the verified chart revision downstream. Revert the source change on drift; never recreate volumes.
