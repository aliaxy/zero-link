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

Prepare the [local files](#local-files), run `make infra-up` and wait for healthy stores.
Then run `make migrate-up` and `make web-install-frozen`. Run `devenv up` instead of starting three separate terminals.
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

Create the files once using the [development setup](../README.md#local-development).
Make reads `.env.local` unless `CI` is set. The Go processes read their own YAML.
Set a unique `Auth.Secret` of at least 32 characters and a nonempty `Analytics.IPSalt`.
Match the migration DSN and RPC data source to the database in the infrastructure file.
Its development credentials are literal values. Changing `.env.local` alone cannot
reconfigure the containers. Keep local overrides and secrets out of Git.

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

`deploy/docker-compose.infra.yml` publishes these loopback ports.

- MySQL on `127.0.0.1:3306`.
- Redis on `127.0.0.1:6379`.

Named volumes retain state after `make infra-down`. Check health with
`docker compose -f deploy/docker-compose.infra.yml ps`. Stop this stack before
starting [full Compose](11-deployment-design.md), which reuses container names.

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
CGO_ENABLED=1 make test-race # unit tests with race detection and coverage
make test-e2e          # isolated HTTP suite (local Docker daemon)
make test-integration  # unit tests, then store and HTTP suites
make build-services    # compile both services without the SPA
make compose-check     # scan shipped Go binaries and validate both Compose files
make web-install-frozen # install the SPA dependencies exactly as locked
make web-install
make web-dev
make web-test-session   # Node and jsdom session tests, no browser installation
make web-build
make web-preview
```

See the [CI command list](adr/0004-github-actions.md#local-commands) to reproduce individual jobs.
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

The Make targets use `ZERO_LINK_MIGRATE_DSN` from the development environment.

- `make migrate-up` applies all pending migrations to the local MySQL database.
- `make migrate-down` reverses one schema version. At version 4 it permanently deletes
  sessions and refresh history. Review [recovery](adr/0006-admin-session-storage.md#migration-and-recovery-review)
  before any reversal. Keep the tables on application rollback.
- Migration files live under `migrations/` and use versioned up/down SQL.
- `000001`: creates `admin_user` and `short_link` (Stage 3).
- `000002`: creates `visit_event` and `link_daily_stat` (Stage 5).
- `000003`: creates `short_link_archive` and `reserved_code` (Stage 8).
- `000004` adds empty `admin_session` and `admin_refresh_token` tables (M1-02).
- The initial migration seeds the local administrator. Rotate the seed password before allowing access.

Do not run migrations before `make infra-up` has started MySQL.

## Local Verification Flow

For a persistent backend, run `make infra-up`, wait for healthy stores and run
`make migrate-up` for all pending migrations. Start `make run-rpc` and `make run-api`
in separate shells, or start all three processes with `devenv up` after installing
the SPA dependencies.

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

Liveness checks the API. Readiness calls RPC and checks its dependencies.
Use the [HTTP smoke guide](../tests/httpyac/README.md) for dual-token login, a
redirect and a daily stats query against the same link. See [observability](09-observability-design.md)
for metrics. Stop host processes before `make infra-down`.

For a clean automated check, use `make test-e2e` directly. Running `make migrate-up`
would target your persistent development database. The [M0 verification](21-m0-verification.md)
covers isolated runs, builds and configuration checks.

## Frontend Environment

The SPA runs separately. With `make web-install-frozen` complete, use `make web-dev`.
The [example](../web/admin/.env.example) sets `VITE_API_BASE_URL=/api`. The Vite
development proxy strips that prefix and forwards requests to `VITE_API_TARGET`
(default `http://127.0.0.1:8080`). It also forwards matching short-code paths,
excluding reserved SPA routes such as `/login` and `/links`.
`VITE_SHORT_LINK_BASE` sets the preview origin to `http://localhost:8080` in
the example. The detail view falls back to the browser origin when it is unset.

Run `make web-test-session` after `make web-install-frozen`. These deterministic
tests use Node and jsdom. See the [SPA guide](../web/admin/README.md#sessions)
for browser requirements. Vite requires port 5173 to keep the origin stable.

## Session settings

Update ignored local YAML files from the [API](../etc/link-api.example.yaml)
and [RPC](../etc/link-rpc.example.yaml) examples. Preserve private values.
Replace `Cors` with `Auth.PublicOrigin`, `Auth.CookiePath` and
`Auth.AllowInsecureLoopback`. Set the access TTL to 900 seconds and add the
RPC `Session` section. Apply migration `000004` before using the session APIs.

The example expects `http://localhost:5173` through Vite, with cookie path
`/api/admin`. For direct HTTP tools without Vite choose `http://127.0.0.1:8080`
and `/admin` instead. Both development profiles explicitly allow loopback HTTP.
Use matching [HTTP variables](../tests/httpyac/README.md) and start a fresh jar
when switching profiles.

For the [release rehearsal](23-m1-verification.md#environment-and-reproduction), use
dedicated loopback stores and newly built services. Serve the built admin UI and
`/api` from one HTTPS origin. Pin the temporary certificate only in the disposable
browser profile. Never reuse a development cookie jar or shorten the shared
environment's timeouts. Keep the browser pass separate from the Node suite.
