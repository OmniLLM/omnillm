## Decisions

Use the Copilot native request boundary because that path reuses the original body. Limit repairs to direct assistant content and keep untouched bodies byte-identical. Never invent signatures, strip nested tool inputs or generate empty messages. Emit the signature carried by the canonical thinking part on the matching stream index, including cache replay. Honor existing suppression.

Classify structured native validation failures at the provider boundary. Return a fixed public message, keep diagnostics internal and retain existing handling of protocol, authentication and transient failures. No routing order changes.

## Rollout

Run deterministic and isolated CLI checks, import a tagged lab image before the GitOps update, and verify Claude tool continuation. Restore the preceding tag on regression.
