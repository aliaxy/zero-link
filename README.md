# zero-link

zero-link is a Go short-link service with a go-zero HTTP API, gRPC backend, MySQL,
Redis and a separate Vue admin SPA. Stage 9 includes deployment of the backend
with Docker Compose. The [evolution plan](docs/19-evolution-implementation-plan.md)
starts with a reproducible engineering and performance baseline.

## Verify a clean checkout

From the repository root, use Nix and devenv 2.x for the locked toolchain
(Go 1.27.5, Node.js 22, pnpm, Buf and httpyac). Use a local Docker daemon with
Compose and Buildx. Dependency downloads and vulnerability checks need network access.

For the isolated HTTP suite, run

```bash
devenv shell
make test-e2e
```

For all seven checks, follow the [CI command list](docs/adr/0004-github-actions.md#local-commands)
in the same shell. It includes the race check with CGO enabled.

The HTTP suite builds both services, provisions disposable MySQL and Redis
containers and applies migrations. It needs no local configuration or running
Compose stack. Find named results under `.cache/test-results/`. See the
[testing guide](docs/12-testing-strategy.md) and [M0 verification](docs/21-m0-verification.md).

## Local development

For persistent host development, create these files once on a fresh checkout.

```bash
cp .env.example .env.local
cp etc/link-api.example.yaml etc/link-api.local.yaml
cp etc/link-rpc.example.yaml etc/link-rpc.local.yaml
cp web/admin/.env.example web/admin/.env.local
```

Replace the JWT secret and analytics salt in the local YAML files. Keep database
settings consistent across the files. Run `make infra-up` and wait for healthy
stores before continuing.

```bash
make migrate-up
make web-install-frozen
devenv up
```

Check `http://127.0.0.1:8080/readyz` and use the [HTTP examples](tests/httpyac/README.md)
for login, link management, redirects and statistics. The SPA starts on port 5173
at `http://localhost:5173`. Update existing local YAML with the
[new session settings](docs/10-local-development.md#session-settings).
Run `make web-test-session` to check the [admin session flow](web/admin/README.md#sessions).
Stop the host processes and run `make infra-down` when finished.

Upgrading an existing installation requires a [coordinated switch](docs/11-deployment-design.md#session-cutover).
Every owner must sign in again. See the [local M1 verification record](docs/23-m1-verification.md)
for the tested versions and remaining release checks.

## Other workflows

- [Local development](docs/10-local-development.md) covers separate terminals, editor setup and optional profiles.
- [Full Compose deployment](docs/11-deployment-design.md) runs the stores, migrations, RPC, API and Jaeger.
  Serve the SPA separately. Stop the development stack first.
- [Benchmark protocol](docs/adr/0005-redirect-benchmark.md) uses `devenv --profile bench shell` and isolated stores.
  Compare results with [Baseline A](docs/benchmarks/baseline-a.md) only under matching conditions.
- [Architecture](docs/03-system-architecture.md) and [API contracts](docs/06-api-design.md) describe the services.
- [Git workflow](docs/17-git-workflow.md) covers reviews and the seven [CI jobs](.github/workflows/ci.yml).
