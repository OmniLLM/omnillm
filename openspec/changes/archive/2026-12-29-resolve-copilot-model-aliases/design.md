## Decisions

Keep global normalization and native namespace precedence unchanged. Match a strict family and numeric version pattern against enabled IDs in each Copilot catalog. Carry each matched ID into candidate preparation before binding, preserving priority, affinity and explicit pins. Do not infer a wire API or map between model generations.

Track incomplete discovery separately from the usable subset. Use typed errors through dispatch instead of inspecting message strings. Continue eligible fallbacks; prefer actual execution errors over later misses. A qualified fallback uses its own provider's discovery result. Public errors contain guidance without internal upstream details.

## Rollout

Test the four generation dialects, deploy a binary-tagged image to the lab, and verify live clients and missing models before upstream merge. Roll back by restoring the prior lab image if needed.
