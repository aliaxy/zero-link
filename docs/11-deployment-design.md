# Deployment Design

## Choose the stack

For host development, [infrastructure Compose](../deploy/docker-compose.infra.yml)
publishes only MySQL and Redis on loopback. Follow [local development](10-local-development.md)
for migrations and host services. The isolated E2E and benchmark runners provision
their own stores. Neither uses a persistent Compose project.

## Stage 9 Implementation

[Full Compose](../deploy/docker-compose.yml) runs six services in project `zero-link`.
Stop the host processes and run `make infra-down` before switching. Both files use
fixed container names for MySQL and Redis. Inspect project-specific volume names
before moving or restoring data. Matching volume keys alone do not imply shared data.

### Operator Quick-Start

Use a private host. Both published ports bind beyond loopback by default. Restrict
access **before** startup. From the repository root, create `.env.compose.local`
once from [.env.compose.example](../.env.compose.example). Replace the example
database credentials, set a unique `LINK_API_AUTH_SECRET` of at least 32 characters
and supply a nonempty private `LINK_RPC_IP_SALT`. Keep secrets out of Git.
A [failed configuration check](08-security-design.md#startup-config-validation) stops the
affected service before it listens. Correct the named field before restarting.
Replace the old CORS setting with the three session variables in the example.
The supplied HTTP profile is for loopback tests only. Bind published ports to
loopback or restrict ingress before using it.

For production use `LINK_API_PUBLIC_ORIGIN=https://admin.example.org` with the
actual SPA host, `LINK_API_COOKIE_PATH=/api/admin` and
`LINK_API_ALLOW_INSECURE_LOOPBACK=false`. Terminate HTTPS on the same host,
strip `/api` and preserve Origin, the dedicated headers, Cookie and Set-Cookie.
Disable caching and automatic retries on session operations. Exclude credentials
and request bodies from proxy logs and traces.

Keep incompatible SPA and API revisions out of deployment. Apply migration
`000004` and follow the [coordinated cutover](22-m1-admin-sessions.md#cutover-and-rollback)
to rotate keys and invalidate old credentials. Never restore old signing keys.

Make imports development values from `.env.local` when `CI` is empty. The following
commands skip that import. Check exported shell variables too, since they can
override matching values from the Compose env file.

```bash
docker compose --env-file .env.compose.local -f deploy/docker-compose.yml config --quiet
CI=true make compose-build
CI=true make compose-up
docker compose --env-file .env.compose.local -f deploy/docker-compose.yml ps -a
```

Wait for `migrate` to exit successfully and for RPC to become healthy. Retry
`curl -fsS http://127.0.0.1:8080/readyz` until the API is ready.
Inspect startup failures with `docker compose --env-file .env.compose.local -f deploy/docker-compose.yml logs -f`.
Keep logs private. Rotate the migration's seed administrator password before
granting access. See the [HTTP guide](../tests/httpyac/README.md) and
[session security](08-security-design.md).

### Startup and networking

1. MySQL 8.4 and Redis 7.4 use named volumes. Redis uses AOF.
2. After MySQL passes its health check, `migrate/migrate:v4.18.3` applies the
   read-only mounted migrations. A failure can trigger up to three restarts.
3. RPC waits for both stores to be healthy and migrations to succeed.
   The container runs a gRPC health probe on port 9090. Its
   [configuration](../etc/link-rpc.compose.yaml) uses `mysql:3306`, `redis:6379`
   and `loc=Local` in the MySQL DSN. Analytics groups visits by UTC day.
4. The [API](../etc/link-api.compose.yaml) waits for healthy RPC and Redis.
   It calls `link-rpc:9090` and publishes HTTP on host port 8080.
5. Jaeger runs independently. Both services configure OTLP/gRPC export to
   `http://jaeger:4317` with sampler 1.0. Inspect the UI on port 16686.
   Check actual span delivery separately. Jaeger availability does not gate API readiness.

Only 8080 and 16686 are published. The stores, gRPC, OTLP and the two metrics
ports stay internal. No Prometheus scraper or dashboard is provisioned.
See [observability](09-observability-design.md) for signal limitations.

### Admin UI

Build separately with `make web-install-frozen` and `make web-build`. Serve
`web/admin/dist/` with a static server configured for SPA routes and the chosen
same-origin `/api` rewrite. The API image does not serve these files.
The SPA requires a secure context, site storage, Web Locks and BroadcastChannel.
Keep cutover gated on the [browser rehearsal](22-m1-admin-sessions.md#local-browser-acceptance).

### Session cutover

Plan a maintenance window. Assign the release operator ownership of the service
versions, signing keys, MySQL backups and Redis data. Record a rollback decision
before admitting management traffic. Use the [local rehearsal](23-m1-verification.md#release-rehearsal)
as a checklist for each environment.

1. Back up the database and verify restoration in isolation. Apply the additive
   migration first. Check version 4, a clean migration state and owner continuity.
   Drain requests and stop every old authentication writer.
2. Use a fresh signing key and an isolated Redis store. Check all legacy `zl:rt:`
   entries, including user indexes and persisted copies. Keep old AOF files and
   snapshots outside the active store. Do not flush shared data. Account for
   cold caches and reset rate counters when changing Redis instances.
3. Switch RPC, API, the SPA and proxy together. Invalidate cached HTML. Verify
   readiness, old access and refresh rejection, fresh login and renewal, cookie
   scope, Origin enforcement and an existing public redirect. Repeat credential
   checks after restarting. Require a new login on every device.
4. On rollback, keep management closed. Stop new writers, revoke all outstanding
   MySQL sessions and confirm none remain active. Retain the additive tables
   and the latest owner password. Quarantine any restored copy until the same
   checks and revocation have completed. Use another fresh signing key and
   clean Redis state with the matching old RPC, API, proxy and UI. The old UI
   has a known login defect. Verify recovery through the old HTTP contract.
5. Test both generations of credentials after rollback, restart and a second
   upgrade. Retire the rollback generation as well. If the checks fail or the
   owner password cannot be reconciled, leave management closed.

### Shutdown and recovery

Use `CI=true make compose-down` to stop the stack and retain named volumes.
Back up persistent data before upgrading. Destructive migrations require an
[explicit, reviewed rollback script](04-storage-design.md#migration-workflow).
Verify schema compatibility before redeploying an earlier image. Stopping
containers does not undo migrations.
Check [retention and archival](04-storage-design.md#data-retention-policy)
before pointing RPC at existing data, since cleanup runs on startup.

The [M0 checks](21-m0-verification.md) build and scan executables and validate
configuration. A deployed smoke test, trace inspection and restore exercise
remain separate operator checks.
