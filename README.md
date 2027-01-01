# zero-link

zero-link is a go-zero-oriented short-link system. Stages 1–8 are complete.

## Roadmap

- **CI/CD**: GitHub Actions pipeline for lint, test, and build on pull requests.
- **Containerisation**: Docker Compose application services for one-command local stack startup.
- **Kubernetes**: Helm chart or Kustomize manifests for production deployment.
- **Observability**: Grafana + Prometheus dashboards and alerting rules.
- **Link QR codes**: Generate and serve QR code images for each short link.
- **Multi-tenancy**: Per-workspace isolation of links, stats, and administrators.

## Requirements

- Go 1.27.5 or newer.
- Node.js 22 and pnpm.
- Docker with Compose support.
- Optional: Nix and devenv 2.x for the pinned development toolchain.

From the repository root, enter the development shell with Go, Node.js, pnpm,
Buf, httpyac and the MySQL migration CLI:

```bash
devenv shell
```

With direnv installed, review `.envrc` and run `direnv allow` to load the same
environment automatically. Use `devenv --profile codegen shell` for goctl and
protoc, or `devenv --profile rpc shell` for grpcurl and grpcui.
See [local development](docs/10-local-development.md#development-shell) for details.

## Local Development

Create local configuration from the committed examples:

```bash
cp .env.example .env.local
cp etc/link-api.example.yaml etc/link-api.local.yaml
cp etc/link-rpc.example.yaml etc/link-rpc.local.yaml
cp web/admin/.env.example web/admin/.env.local
```

The `*.example.*` files are committed templates. The `*.local.*` files are for machine-local values and are ignored by Git.

Start infrastructure:

```bash
make infra-up
make migrate-up
```

After installing frontend dependencies with `make web-install`, run `devenv up`
to start the RPC, API and Vite processes together. To run them individually,
start each backend in its own terminal:

```bash
make run-rpc
make run-api
```

Run the admin UI dev server:

```bash
make web-install
make web-dev
```

Open `http://localhost:5173` and sign in with the seeded administrator (`admin` / `zerolink`).

Run lint, workflow checks, unit tests and vulnerability scanning.
Run the race check separately for unit coverage.

```bash
make check
make test-race
```

`make check` includes source vulnerability checks. Run `make vulncheck-images` with Docker
Buildx to [scan the three shipped Go executables](docs/10-local-development.md#checking-go-vulnerabilities).

With a local Docker daemon, `make test-e2e` builds both services and runs the HTTP suite
against disposable MySQL and Redis containers. No Compose stack, local configuration files
or manual migrations are required. See the [runner notes](docs/adr/0002-integration-runner.md)
and [test reports](docs/adr/0003-test-execution.md) for named results and the redacted HTTP transcript.

See [GitHub Actions](docs/adr/0004-github-actions.md) for the six PR and main checks,
their local commands and the status of hosted verification.

## Documentation

Start with:

- `docs/00-project-overview.md`
- `docs/03-system-architecture.md`
- `docs/10-local-development.md`
- `docs/16-implementation-plan.md`
