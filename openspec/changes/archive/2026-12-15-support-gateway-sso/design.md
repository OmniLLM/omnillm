## Context
The chart owns both the authenticated catch-all and the API matches.

## Goals / Non-Goals
Change only the UI filter reference. Do not accept identity headers as API keys or change admin API permissions.

## Decisions
Keep the built-in middleware for rollback. Use a same-namespace ExtensionRef with the built-in name as default.

## Risks / Trade-offs
A missing external middleware prevents routing. Install and verify the external middleware before selecting it; restore the default to roll back.
