# OmniLLM Helm deployment

`gateway.portalNavigation: true` adds Applications and Sign out links to the browser console on a shared portal host. It requires image-volume support, a packaged `/app/pages/admin/index.html`, a Python 3 `gateway.viewImage`, and an authenticated Gateway. The default off setting requires none of these extra resources.

To use shared browser sign-in, first provision a Traefik authentication middleware in the release namespace. Set `gateway.uiAuthMiddleware` to its name. An empty value restores `ui-login` (Basic auth). This changes only the UI filter, never the API authentication rules.

Use a dedicated namespace and one release. Build the repository image as `omnillm:local` or override `app.image`. By default the gateway uses its persistent home for SQLite, with no public route. Render with `helm template omnillm . -n omnillm`. Keep the home claim on upgrade.

`postgres.enabled` requires a downstream image supporting `OMNILLM_DATABASE_URL` and existing `omnillm-postgres-{app,admin,tls}` Secrets. This chart does not migrate SQLite data. `redis.enabled` requires `omnillm-redis-auth`. See the corresponding templates for Secret keys. Leave `postgres.reportingNamespace` empty unless granting Grafana connectivity.

`gateway.enabled` requires Gateway API, Traefik middleware CRDs, `omnillm-ui-login`, a Gateway with an `omnillm` listener, and the gateway name, namespace, hostname and Traefik instance values. Set all site configuration in external values.
