# Local Development

## Development Mode

Local development runs infrastructure in Docker Compose and Go services on the host machine.

This gives fast rebuilds, easy debugger attachment, and predictable MySQL/Redis dependencies.

## Development Shell

Install Nix and devenv 2.x, then run `devenv shell` from the repository root.
For automatic activation, review `.envrc` and run `direnv allow` after switching
from the previous shell. Docker and its Compose plugin are host prerequisites.
Continue using `make infra-up` and `make infra-down` for MySQL and Redis.

| Command                                  | Purpose                                                                                       |
| ---------------------------------------- | --------------------------------------------------------------------------------------------- |
| `devenv info`                            | Inspect the resolved toolchain, processes and tasks.                                          |
| `devenv test`                            | Check required tools, the MySQL driver, Buf lint and Go unit tests without starting services. |
| `devenv tasks run zero:check`            | Run lint, CI checks, unit tests and vulnerability scanning.                                   |
| `devenv tasks run zero:test-race`        | Run unit tests with race detection and report coverage.                                       |
| `devenv tasks run zero:test-integration` | Run unit tests, then the isolated store and HTTP suites.                                      |
| `devenv tasks run zero:test-e2e`         | Verify the HTTP lifecycle with local Docker.                                                  |
| `devenv tasks run zero:build-services`   | Compile both services without installing frontend dependencies.                               |
| `devenv tasks run zero:build-spa`        | Install the frozen pnpm lockfile and build the admin SPA.                                     |
| `devenv tasks run zero:compose-check`    | Scan shipped Go binaries and validate both Compose files using example values.                |
| `devenv tasks run zero:build`            | Build both Go binaries in `bin/` and the SPA in `web/admin/dist/` after `make web-install`.   |
| `devenv --profile codegen shell`         | Add goctl, protoc and both Go plugins. Generation remains manual.                             |
| `devenv --profile bench shell`           | Add k6 for the isolated redirect benchmark.                                                   |
| `devenv --profile rpc shell`             | Add grpcurl and grpcui for interactive RPC inspection.                                        |

Profiles can be combined with `devenv -P codegen -P rpc shell`. The base shell
provides gopls and both golangci-lint binaries for editors. The existing
`.golangci.yml` configures revive and gofumpt inside golangci-lint. The project
leaves Go module caching to devenv and Go.

The [Zed project settings](../.zed/settings.json) enable the `integration` and `bench`
tags for gopls. They disable its SA5008 check across this workspace because go-zero
uses the `optional` JSON tag option in generated API types. Keep SA5008 enabled in
golangci-lint for handwritten code. Run `make lint` to check both the default and `integration,bench` builds.

### Running all three application processes

Prepare the local files below, then run `make infra-up`, `make migrate-up` and
`make web-install`. Run `devenv up` instead of starting three separate terminals.
The RPC health probe uses port 9090. After it succeeds, the API starts and
reports readiness through `/readyz` on port 8080. The Go processes watch their
source directories. Vite handles frontend reloads independently. Its HTTP
probe uses the allocated port, starting at 5173. Run `devenv processes list`
to see the actual port if 5173 is busy.

Use `devenv up web` for the frontend alone or `devenv up api` for the API with
its RPC dependency. Stopping these processes leaves Compose volumes and services
alone. Use `make infra-down` when finished. If you change the API or RPC ports
in local YAML files, override their probes in `devenv.local.nix` as well.

### Maintaining the environment

`devenv.yaml` tracks `nixpkgs-unstable`. Commit `devenv.lock` to pin the exact
revision used by the team. The Go module uses the default Go package from this
revision. To upgrade, run `devenv update nixpkgs`, then check `go version` in
a fresh shell. Keep `go.mod` and both service Dockerfile builders aligned with
that version. Verify the frontend build too, since Node.js and pnpm share the
same nixpkgs input.

For optional local packages, copy `devenv.local.nix.example` to
`devenv.local.nix`. Keep credentials in the ignored local files listed below.
The Makefile continues to load `.env.local` at runtime.

### Checking Go vulnerabilities

`make check` runs `make vulncheck` without Docker. It checks the module including
tests with the `integration,bench` tags and separately checks the Linux health
probe. Run `make vulncheck-probe` to check just the probe. Both scans require
access to the Go vulnerability database.

The RPC builder compiles the probe from the root module. Update it with
`go get -tool github.com/grpc-ecosystem/grpc-health-probe@<version>`, then run
`go mod tidy` and review the shared gRPC dependencies. A versioned `go install`
would bypass the repository's module graph.

Run `make vulncheck-images` with Docker Buildx to scan the Go executables
in the final API and RPC stages, including `/bin/grpc-health-probe`. The
`make compose-check` target requires this image scan. The scan exports temporary
files without starting services or validating Compose configuration.
A failed build, missing executable, scanner error or finding fails the check.
The scan covers the current builder platform and excludes Alpine system packages.

### Running the isolated redirect benchmark

Enter `devenv --profile bench shell` with a local Docker daemon, then check `k6 version`.
Run `make bench-quota` to verify the normal Redis quota on an independent stack.
Check `summary.txt` in the printed `.cache/test-results/bench-quota.*/` directory
for a passing `TestRedirectQuota`.

Use `make bench` to seed 10,000 links and send 100 requests/s for a 30 s warm-up
and a 60 s measurement. Setup, drain and teardown take additional time.

Each `make bench` run prints its own ignored `.cache/benchmarks/<run-id>/` directory.
Review `report.json` before using the results. Keep the raw k6 files private.
See [ADR 0005](adr/0005-redirect-benchmark.md) for the protocol and limitations.

## Local Files

- `deploy/docker-compose.infra.yml`: starts MySQL and Redis.
- `.env.example`: documents local environment values.
- `.env.local`: machine-local environment values ignored by Git.
- `etc/link-api.example.yaml`: committed API service config example.
- `etc/link-api.local.yaml`: machine-local API service config ignored by Git.
- `etc/link-rpc.example.yaml`: committed RPC service config example.
- `etc/link-rpc.local.yaml`: machine-local RPC service config ignored by Git.
- `tests/httpyac/*.http`: local HTTP smoke requests.
- `tests/httpyac/http-client.example.env.json`: committed httpyac variable example.
- `tests/httpyac/http-client.private.env.json`: machine-local httpyac variables ignored by Git.
- `web/admin/.env.example`: committed frontend environment variable example.
- `web/admin/.env.local`: machine-local frontend environment values ignored by Git.
- `Makefile`: wraps common development commands.

## Dependency Services

`deploy/docker-compose.infra.yml` should expose:

- MySQL on `127.0.0.1:3306`.
- Redis on `127.0.0.1:6379`.
- Optional Adminer or equivalent on a local-only port.

Use named volumes so database state survives container restarts.

## Common Commands

```bash
make infra-up
make infra-down
make migrate-up
make migrate-down
make run-rpc
make run-api
make check             # lint, workflow and shell checks, unit tests and vulnerability scanning
make vulncheck          # scan Go code including integration and benchmark tests
make test              # unit tests only
make test-race         # unit tests with race detection and coverage
make test-e2e          # isolated HTTP suite (local Docker daemon)
make test-integration  # unit tests, then store and HTTP suites
make build-services    # compile both services without the SPA
make compose-check     # scan shipped Go binaries and validate both Compose files
make web-install-frozen # install the SPA dependencies exactly as locked
make web-install
make web-dev
make web-build
make web-preview
```

The [GitHub Actions workflow](adr/0004-github-actions.md) uses the same Make targets.
devenv provides actionlint, ShellCheck and govulncheck. The vulnerability scan uses the
Go vulnerability database and requires network access. Findings and scanner errors both fail
`make check`. See the [verification results](adr/0004-github-actions.md#verification).
When `CI` is set, Make skips `.env.local`. The Compose check uses `.env.compose.example` for the full stack.

The verification targets override `GOFLAGS` to keep local filters and tags out of the results.
Use `go test` directly for a focused run. Each test command prints its private directory under `.cache/test-results/`. See
[execution evidence](adr/0003-test-execution.md) for the named summary and failure replay.

The HTTP suite starts its own containers, runs migrations and builds temporary service binaries.
It ignores development store addresses. See the [integration runner](adr/0002-integration-runner.md).

`make run-rpc` starts the RPC service with `etc/link-rpc.local.yaml`.
`make run-api` starts the API service with `etc/link-api.local.yaml`.
`make web-install` installs frontend dependencies via pnpm.
`make web-dev` starts the Vite dev server at `http://localhost:5173`.
`make web-build` produces a production build under `web/admin/dist/`.
`make web-preview` serves the production build locally for verification.

## Migration Workflow

Uses a `golang-migrate` workflow.

Intended local behavior:

- `make migrate-up` applies all pending migrations to the local MySQL database.
- `make migrate-down` rolls back the latest local migration step.
- Migration files live under `migrations/` and use versioned up/down SQL.
- `000001`: creates `admin_user` and `short_link` (Stage 3).
- `000002`: creates `visit_event` and `link_daily_stat` (Stage 5).
- `000003`: creates `short_link_archive` and `reserved_code` (Stage 8).
- A local/dev seed administrator may be inserted by migration SQL so login can be tested without manual database edits.

Do not run migrations before `make infra-up` has started MySQL.

## Local Verification Flow

### Backend only

1. Start MySQL and Redis with `make infra-up`.
2. Run `make migrate-up` to apply the Stage 3 and Stage 5 schema.
3. Start `link-rpc` locally with `make run-rpc`.
4. Start `link-api` locally with `make run-api`.
5. Open `http://127.0.0.1:8080/healthz`.
6. Open `http://127.0.0.1:8080/readyz`.
7. Confirm `healthz` succeeds when the API process is alive.
8. Confirm `readyz` succeeds only when API, RPC, MySQL, and Redis are reachable.
9. Log in with the seeded local administrator and create a short link through the management API.
10. Access `GET /{code}` and confirm a `302` redirect; check `visit_event` for a recorded row.
11. Call `GET /admin/links/{id}/stats` and confirm `pv: 1` for today.
12. Open `http://127.0.0.1:9100/metrics` to verify link-api Prometheus metrics are exported.
13. Open `http://127.0.0.1:9101/metrics` and confirm `zerolink_redirect_requests_total`,
    `zerolink_analytics_events_total`, `zerolink_filter_requests_total`, and `zerolink_cleanup_deleted_rows_total` are
    present.

### Full stack with admin UI

1. Complete steps 1–4 above.
2. Create frontend environment file: `cp web/admin/.env.example web/admin/.env.local`.
3. Install frontend dependencies: `make web-install`.
4. Start the Vite dev server: `make web-dev`.
5. Open `http://localhost:5173` and log in with the seeded administrator.
6. Create a short link; confirm it appears in the list.
7. Click a table row to open link detail; edit and save a change.
8. Open the short URL `http://localhost:5173/:code` in a browser; confirm a redirect.
9. Navigate to the stats view and confirm PV increments after the redirect.

## HTTP Smoke Requests

The repository keeps local smoke requests under `tests/httpyac/`.

Create a private httpyac environment file before running authenticated requests:

```bash
cp tests/httpyac/http-client.example.env.json tests/httpyac/http-client.private.env.json
```

Use the `local` environment when running requests:

```bash
httpyac send tests/httpyac/health.http -e local --all
httpyac send tests/httpyac/admin.http -e local -n login
```

After login, copy the returned bearer token into `tests/httpyac/http-client.private.env.json`.
After creating a link, copy the returned link ID into `linkId` before running detail, update, or delete
requests.

## Configuration Rules

- Committed configuration files are examples only.
- Local configuration files are copied from examples and ignored by Git.
- Local service config uses `127.0.0.1` for MySQL and Redis.
- Compose deployment config uses service names.
- Secrets are read from environment variables or local ignored files.
- `.env.example` documents required values but must not contain real secrets.

Create local configuration before running services:

```bash
cp .env.example .env.local
cp etc/link-api.example.yaml etc/link-api.local.yaml
cp etc/link-rpc.example.yaml etc/link-rpc.local.yaml
```

Only edit the local files for machine-specific values.

## Frontend Environment

Create a local frontend environment file before running `make web-dev`:

```bash
cp web/admin/.env.example web/admin/.env.local
```

Key variables:

- `VITE_API_BASE_URL`: prefix for API calls; defaults to `/api` which the Vite proxy rewrites to the link-api root.
- `VITE_API_TARGET`: link-api address for the Vite proxy; defaults to `http://127.0.0.1:8080`.
- `VITE_SHORT_LINK_BASE`: base URL shown in the link detail short URL preview; defaults to `window.location.origin`.

The Vite dev server proxies two path classes to link-api:

- `/api/*` → strips `/api` prefix and forwards to link-api.
- `/:code` → forwards short link codes directly; the link-api redirect handler returns 302.

Do not commit `web/admin/.env.local`. The `web/admin/dist/` build output is also ignored by Git.
