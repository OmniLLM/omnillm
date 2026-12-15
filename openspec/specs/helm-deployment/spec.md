# helm-deployment Specification

## Purpose
Define portable Kubernetes packaging for the gateway and its optional supporting services.
## Requirements
### Requirement: Environment independent chart
The chart SHALL use operator values for placement, image, storage, proxy and gateway integration and reference existing Secrets.

#### Scenario: Existing deployment
- **WHEN** the operator renders the chart with the existing release name, namespace and complete overrides
- **THEN** resource identities, access restrictions, routes and volume bindings match the original deployment

#### Scenario: Default persistence
- **WHEN** the operator does not opt into a compatible external database image configuration
- **THEN** the chart preserves SQLite storage and does not start PostgreSQL or migrate data

