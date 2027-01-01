# M0 · Reproducible engineering baseline

**Status** — Accepted on 2027-01-01 UTC at `66e5cb1`. All seven tasks and the
[exit checklist](#exit-checklist) passed. See the [verification record](21-m0-verification.md)
for the scope of acceptance and the remaining defects.

Planning started at `ed37de4`. M0-01 merged in `3cc82d2`, M0-02 in `4eb606d`,
M0-03 in `6c85869` and M0-04 in `b4688c7`. M0-05 supplied the clean `cb4f99a`
revision for [Baseline A](benchmarks/baseline-a.md). M0-06 recorded it in `56999ce`.
M0-07 merged via [PR #1](https://github.com/aliaxy/zero-link/pull/1) in `66e5cb1`
and verified [both CI triggers](21-m0-verification.md#hosted-checks).

The commands below describe the intended result of each task.
See the [delivery plan](19-evolution-implementation-plan.md)
for workflow and later milestones, and the [design notes](18-optimization-and-agent-evolution.md)
for the business problems that motivate the baseline.

M0 must let a new contributor verify the backend without touching an existing installation and
reproduce the workload used to judge later changes. It covers the test harness, fixtures, CI,
measurement and documentation. Keep service behavior, business APIs, database schema and browser
session handling unchanged. Do not regenerate services or add migrations.

## Task tracker

Work in the listed order. Check a box after review and verification, adding the merged revision
and a link to the sanitized evidence. Each row is a separate task branch.

| Done | Task                                                        | Depends on          | Branch                       | Deliverable                                                                                      |
| ---- | ----------------------------------------------------------- | ------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------ |
| [x]  | [M0-01](#m0-01-isolate-the-stores)                          | Existing migrations | `feat/integration-isolation` | [Disposable stores and local verification](adr/0001-isolated-test-stores.md#evidence-and-review) |
| [x]  | [M0-02](#m0-02-repair-the-integration-runner)               | 01                  | `fix/integration-contracts`  | [Compiled services and runner evidence](adr/0002-integration-runner.md)                          |
| [x]  | [M0-03](#m0-03-verify-the-business-flow-and-test-execution) | 02                  | `chore/integration-runner`   | [One-link transcript and test execution checks](adr/0003-test-execution.md#local-verification)   |
| [x]  | [M0-04](#m0-04-run-ci-on-github-actions)                    | 03                  | `ci/github-actions`          | [PR and main checks](adr/0004-github-actions.md#verification)                                    |
| [x]  | [M0-05](#m0-05-build-the-benchmark-harness)                 | 01, 02              | `chore/benchmark`            | [Versioned k6 workload and collector](adr/0005-redirect-benchmark.md)                            |
| [x]  | [M0-06](#m0-06-record-baseline-a)                           | 05                  | `docs/performance-baseline`  | [Baseline A](benchmarks/baseline-a.md) and [manifest](benchmarks/baseline-a-environment.md)      |
| [x]  | [M0-07](#m0-07-align-the-project-documentation)             | 01–06               | `docs/project-alignment`     | [Contributor and operator verification](21-m0-verification.md)                                   |

## Starting conditions

These are static findings. Capture observed failures separately when the isolated environment exists.

| Finding at the planning revision                                                                                                                                                                                           | Consequence                                                                                                                                                                                                               |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Makefile](../Makefile) exports local configuration. [TestMain](../tests/integration/suite_test.go) reads external MySQL and Redis settings, defaults to development addresses and hardcodes the MySQL readiness endpoint. | Migration, readiness, cleanup and business queries can reach different stores. [RPC startup](../services/link-rpc/internal/svc/servicecontext.go) begins retention work. Establish ownership before migration or startup. |
| The suite can return success on `INTEGRATION_SKIP=true`, launches `go run` and can exit during setup before deferred cleanup.                                                                                              | A green job can mean zero tests. Failed setup can leave resources behind.                                                                                                                                                 |
| The temporary JWT secret has 27 characters against the [32-character minimum](../services/link-api/internal/config/config.go). The fixture omits trusted proxies, retention and filter settings.                           | Exercise both real loaders. Record which omissions fail and which receive defaults.                                                                                                                                       |
| [Login helper](../tests/integration/helpers_test.go) reads `token`. [LoginData](../services/link-api/internal/types/types.go) exposes two tokens.                                                                          | Successful login can still fail fixture decoding.                                                                                                                                                                         |
| [Redirect](../tests/integration/link_test.go) and [statistics tests](../tests/integration/analytics_test.go) use different links.                                                                                          | Existing tests cannot demonstrate the complete lifecycle of one link.                                                                                                                                                     |
| [devenv tasks](../devenv/tasks.nix) combine builds and run some checks conditionally.                                                                                                                                      | CI needs explicit job boundaries and execution evidence independent of caches.                                                                                                                                            |

**Isolation boundary** — Keep Compose for day-to-day development and deployment.
Neither Compose stack supplies data to the HTTP suite or benchmark.

## Command contract

| Entry point after implementation | Purpose                                                                   | Docker |
| -------------------------------- | ------------------------------------------------------------------------- | ------ |
| `make test`                      | Ordinary Go unit tests                                                    | No     |
| `make test-race`                 | Unit tests with race detection                                            | No     |
| `make lint`                      | Go static analysis                                                        | No     |
| `make check`                     | Go lint, Buf lint and unit tests                                          | No     |
| `make test-e2e`                  | One fresh isolated E2E suite with named results                           | Yes    |
| `make test-integration`          | Compatibility entry for unit tests followed by isolated integration tests | Yes    |
| `make bench`                     | One independent benchmark run in the bench profile                        | Yes    |

Keep the root `go.mod` and `go.sum`. Manage dependencies with Go tooling. Keep Docker-backed
tests behind build tags and test helpers under `tests/`. A missing Docker daemon must produce an
actionable failure for Docker-dependent commands. Ordinary checks must work without a daemon.
Make owns command behavior. devenv supplies tools and composes tasks. CI reuses the same commands.
M0-02 switches the E2E runner, M0-03 adds the quality and reporting targets, and M0-05 adds the benchmark.

## M0-01 Isolate the stores

**Files** — New `tests/internal/testenv/`, root Go dependency files and an isolation decision
record in `docs/adr/`. Read existing [migrations](../migrations/) directly.

1. Create one MySQL 8.4 and one Redis 7.4 instance per suite with Testcontainers for Go.
   Use disposable storage, mapped ports and run-specific credentials. Wait for real connectivity
   with deadlines. Capture image identifiers and resolved versions.
2. Derive the migration URL, SQL driver DSN, readiness endpoints and Redis addresses from those
   instance handles. Reject missing or inconsistent ownership before any writes. Ignore inherited
   `MYSQL_DSN`, `ZERO_LINK_MIGRATE_DSN` and `REDIS_ADDR` for test data. Never fall back to local files.
3. Use the golang-migrate Go library to apply all existing up migrations in order. Verify the latest
   clean version and the seeded administrator. Keep a single source for schema and seed data.
4. Register cleanup as each resource is acquired. Return errors to the caller and support cancellation.
   Destroy only the current run's resources, even on partial setup failure. Allow explicit local
   debugging retention with a cleanup command and run ID. Disable retention in CI.

**Verify** — Run `go test -count=1 -tags=integration ./tests/internal/testenv/...` and `make test`. Exercise an invalid
ambient DSN, a failed migration and a second clean start. Verify a database row and Redis key created in one disposable
environment are absent from the next. Confirm no volumes or containers leak on failure.

**Rollback** — Revert the isolated helper and its dependency changes. Remove only identified test
resources. Do not run down migrations on a shared database.

## M0-02 Repair the integration runner

**Files** — `tests/internal/testenv/`, [suite](../tests/integration/suite_test.go),
[helpers](../tests/integration/helpers_test.go), `Makefile` and the two service example configurations
as references. Update the E2E prerequisite in contributor instructions when the command changes.

1. Connect `TestMain` to M0-01. Build each service once with `go build` into a temporary directory.
   Generate private temporary configurations with independent loopback ports for RPC, API and
   enabled metrics. Check every endpoint, including MySQL readiness, Redis cache, limiter and
   subscription, before starting either binary.
2. Reproduce fixture failures with the isolated stores. Save redacted errors before correcting
   each fixture. Generate a valid temporary secret and salt, set explicit trusted proxies,
   retention and Cuckoo capacity, and preserve the real validation rules. Use the
   [API](../etc/link-api.example.yaml) and [RPC](../etc/link-rpc.example.yaml) examples as references.
3. Start RPC, wait for its listener, start API and require HTTP 200 from `/readyz`. Bound cold setup,
   each readiness wait, the suite and teardown separately. Reassess the existing 120-second timeout
   with a cold image pull. Surface early child exits immediately.
4. Validate nonempty `access_token` and `refresh_token`. Send only the access token for protected
   requests. Keep tests sequential with unique links. Prefer HTTP setup. Limit SQL fixture writes
   to cases such as backdating an unvisited link or preparing archival data. Avoid reusing IDs or
   deleting rows while visits may still be written.
5. Keep `os.Exit` at the outer boundary. On success, setup error, test failure or cancellation,
   stop API then RPC with SIGTERM, wait up to a deadline, force-stop lingering children and reap them.
   Close clients, remove temporary files and release stores. Preserve sanitized failure diagnostics.

**Verify** — Run `make test-e2e` without Compose or manual migrations. Check cold startup, malformed
temporary configuration, early RPC exit and cancellation. Verify no leftover listeners or processes.
Record fixture failures and fixes without changing application behavior.

**Rollback** — Keep the independently tested store helper. If runner wiring fails, withdraw the
affected entry point until fixed. Never restore a silent fallback to development data.

## M0-03 Verify the business flow and test execution

**Files** — `tests/integration/`, `Makefile`, `devenv/tasks.nix` and a result checker under `tests/`.
Compare protected endpoints with [registered routes](../services/link-api/internal/handler/routes.go),
including `PATCH /admin/password`.

### One-link HTTP scenario

1. Log in, assert both tokens, create one unique synthetic link and fetch its details by ID.
2. Request the same code twice with redirect following disabled. Require 302 and the exact expected
   `Location` on each response. Keep the destination out of the published transcript.
3. Poll `GET /admin/links/:id/stats` with a deadline until summed PV equals **2**. Fail on excess PV,
   malformed responses, query errors or timeout. Cover all UTC dates touched and save per-day PV/UV.
4. Disable the same link with `PATCH /admin/links/:id` and a body of `{"status": 2}`. Require 403 on the next GET.
5. Observe the full eight seconds after 403, sampling roughly every 300 ms and again at the end.
   Require unchanged daily counts. Extend the date range across UTC midnight. Treat a failed query
   as a failed observation. Keep the existing [middleware test](../services/link-api/internal/middleware/analyticsmiddleware_test.go)
   for the 403 branch.

Report only that the daily counts stayed unchanged during the window. The [worker](../services/link-api/internal/middleware/analyticsmiddleware.go)
starts its three-second RPC deadline after dequeue. [Event and aggregate writes](../services/link-rpc/internal/logic/analyticsservice/recordvisitlogic.go)
are separate. Strict drain and delivery guarantees belong to M3.

### Execution evidence

Run Go test jobs with `-count=1 -json` for verification. Preserve the test exit status through reporting.
Check named run and completion events per suite, count top-level tests and subtests separately,
require the lifecycle scenario and reject empty, skipped, cached, failed or truncated suite results.
Packages without tests do not count toward the total. Remove the successful skip path.
Report actual names and totals per revision, avoiding hardcoded counts from a source scan.

**Verify** — Run `make check`, `make test-race`, `make test-integration` and `make test-e2e`.
Feed the checker empty, skipped, partial and failing reports. Each must fail. Capture a redacted
HTTP transcript with step, status, destination match, daily counts and observation duration.

**Rollback** — Retain M0-02 isolation and the failing report. Repair or revert the affected check
without weakening the business assertions or accepting a skipped run.

## M0-04 Run CI on GitHub Actions

**Files** — New workflow under `.github/workflows/`, `Makefile`, `devenv/tasks.nix` and
`devenv/quality.nix` where needed. Reuse `devenv.lock` and `web/admin/pnpm-lock.yaml`.

Use the workflow PR and subsequent push to `main` to verify both triggers. Run the locked Nix and
devenv environment on a Docker-capable Linux runner. Record the tool versions and cold versus warm
setup time. Cache dependencies by platform and lock inputs. Always execute the required checks.
Keep deployment, benchmark runs and branch protection changes outside this workflow.

| Required check    | Verification inside the development environment                                                                                                                                                          |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Quality           | `make check` runs Go lint, `buf lint` and unit tests. Include integration-tagged test sources in lint coverage.                                                                                          |
| Race and coverage | `make test-race` with CGO available. Produce a unit coverage profile and summary without a percentage threshold.                                                                                         |
| Service build     | `go build ./services/link-api ./services/link-rpc` independently of frontend dependencies                                                                                                                |
| SPA build         | `pnpm --dir web/admin install --frozen-lockfile` then `make web-build`                                                                                                                                   |
| Compose           | `docker compose -f deploy/docker-compose.infra.yml config --quiet` and `docker compose --env-file .env.compose.example -f deploy/docker-compose.yml config --quiet` with synthetic values where required |
| Isolated E2E      | `make test-e2e` with named result checks, transcript and teardown verification                                                                                                                           |

Unit race detection does not instrument separately compiled service children. Schedule race-enabled
service shutdown tests for M3. Keep PR jobs independent of personal credentials and local configuration.

**Evidence and retention** — Allowlist report fields before logging or uploading. Exclude passwords,
tokens, DSNs, private configuration, raw IPs and full destinations. Retain successful summaries for
7 days and failure diagnostics and coverage for 14 days. Capture failing phase, exit status, sanitized
service logs and test counts before cleanup. Cleanup must still run if report generation fails.

**Verify** — Link both actual workflow runs and their job summaries. Check that a failing command or
empty E2E report fails its job. Record cold and cached timings and verify no secrets in artifacts.

**Rollback** — Revert the faulty workflow or cache change, retain local checks and mark CI unverified
until both triggers pass again.

## M0-05 Build the benchmark harness

**Files** — New `tests/benchmark/` workload, seed generator and runner, shared `tests/internal/testenv/`,
[devenv profiles](../devenv/profiles.nix) and `Makefile`. Include a decision record on measurement
scope and limitations. Keep k6 in an optional `bench` profile.

1. Reuse the M0-01/02 lifecycle with a new store pair, ports and temporary configuration for each
   benchmark. Apply migrations and bulk-insert synthetic active links before RPC starts so the local
   filter sees them. Verify row count, unique codes under the current collation and the selected target.
2. Keep the Redis limiter in the request path. Raise its redirect quota above the offered load only
   in the benchmark configuration. Record the actual override and all differences from the control
   service settings. Test quota behavior separately.
3. Capture initial database counts and metrics before traffic. Use health endpoints for probes.
   Separate warm-up and measurement in k6 tags and synthetic User-Agent values. Keep requests to the
   hot code exclusive to the workload. Sample both service processes and metrics during the run.
4. After traffic stops, poll event and aggregate counts with a documented deadline before teardown.
   Preserve final snapshots, elapsed wait and unresolved differences. Never infer completion just
   from a zero queue sample.

### Baseline A protocol

| Parameter        | Required value or recording rule                                                                                                                              |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Dataset          | 10,000 valid links, one versioned fixed seed, one known hot code and destination                                                                              |
| Request          | k6 constant arrival rate, one GET per iteration, no redirect following                                                                                        |
| Warm-up          | 100 requests/s for 30 seconds, 3,000 scheduled requests                                                                                                       |
| Measurement      | 100 requests/s for 60 seconds, 6,000 scheduled requests, one run for M0                                                                                       |
| Response checks  | Count all observed 302s and separately count 302s with exact Location. Report correct responses/s, status distribution, wrong locations and transport errors. |
| Load and latency | Report actual starts, completions, dropped iterations and measured p50/p95/p99 in milliseconds. Exclude warm-up from the latency summary.                     |
| Resources        | Sample CPU, memory and goroutines for each service, queue depth and drops, RPC outcomes and event errors. Record collection intervals and missing series.     |
| Accounting       | Compare hot-link event rows by phase against observed 302s. Compare total event and daily PV deltas across both phases and all affected UTC dates.            |

Use [API metrics](../services/link-api/internal/metrics/metrics.go) and [RPC metrics](../services/link-rpc/internal/metrics/metrics.go)
with process observations. Queue depth updates every 15 seconds and can miss spikes. The daily table
has no phase label. A service counter or a successful RPC alone cannot establish a committed daily PV.
Publish the observed differences and label timeout outcomes unresolved.

**Verify** — Enter `devenv --profile bench shell`, check `k6 version` and run `make bench`.
Test the report evaluator with a wrong destination, dropped iteration and missing sample.
Confirm the default development configuration is unchanged and the benchmark cleans up independently.

**Rollback** — Remove the optional profile and benchmark entry point if necessary. Keep the shared
E2E runner intact. Discard only this run's stores and preserve diagnostics.

## M0-06 Record Baseline A

**Files** — New sanitized report and environment manifest under `docs/benchmarks/`. Reference the
tracked scripts in `tests/benchmark/` and keep raw outputs in ignored `.cache/benchmarks/<run-id>/`
or restricted CI artifacts. Do not commit raw logs.

1. Start at the clean merged harness revision. Record the service and workload SHAs, differences from
   `ed37de4`, run ID, UTC timestamps, exact commands, seed, machine architecture, CPU and memory,
   Docker limits and image IDs. Include Go, k6 and dependency versions, generator placement, quota,
   service limits, logging and tracing settings.
2. Follow the [protocol](#baseline-a-protocol) once. Preserve all attempts with their classifications.
   Retain k6 output, metrics, SQL reconciliation, redacted diagnostics and a summary of anomalies.
3. Review the run using the table below. Link defects to the responsible milestone and describe
   uncertainty. The run is a reference for [M4 comparisons](19-evolution-implementation-plan.md#performance-comparisons).
   It cannot establish maximum capacity or a stable tail-latency target.

| Observation                                         | Disposition                                                                             |
| --------------------------------------------------- | --------------------------------------------------------------------------------------- |
| Intended load delivered and evidence complete       | Accept the reference run and publish the sanitized summary.                             |
| Accounting gap or drain deadline reached            | Preserve measured values and uncertainty. Assign investigation to M3.                   |
| Wrong response or unexpected HTTP error             | Keep the evidence, diagnose and assign the defect. Report affected requests separately. |
| Generator missed the workload or dropped iterations | Mark invalid for comparison. Correct generator constraints and repeat.                  |
| Required evidence unavailable                       | Mark incomplete, repair collection and repeat. Never substitute zero for missing data.  |
| Core lifecycle fails or an isolation check fails    | Block M0. Stop unsafe execution and review any required service fix as a separate task. |

**Verify** — Record `git rev-parse HEAD` and `git status --short` before running `make bench` in the
bench shell. Recalculate correct 302/s and event and PV differences from the saved output. Check that
another developer can reconstruct the run from tracked inputs.

**Rollback** — Withdraw an invalid report from comparisons, retain its run ID and reason, and publish
a corrected run against an identified revision. Keep the original business code available for M4.

## M0-07 Align the project documentation

**Files** — [README](../README.md), [agent guide](../AGENTS.md), [local development](10-local-development.md),
[deployment](11-deployment-design.md), [testing](12-testing-strategy.md), [implementation history](16-implementation-plan.md),
[Git workflow](17-git-workflow.md) and [HTTP examples](../tests/httpyac/). Review related architecture,
storage, analytics, security and observability notes where behavior differs.

1. Verify a clean checkout using only committed examples and the pinned shell. Distinguish development
   Compose, full deployment, the separate SPA, isolated E2E and the optional benchmark profile.
   Remove obsolete E2E prerequisites, skip instructions and references to planned features as live.
2. Reconcile Stage 9, actual Jaeger wiring, the worker pool, dual-token requests and example analytics
   calls. Explain archive and reservation followed by hard deletion. Preserve historical scope and
   identify the browser session issue as M1 work.
3. Record the verified commands, workflow links, baseline report, remaining defects and limitations.
   Add the PR procedure to contributor instructions based on the observed workflow.

**Verify** — From a clean checkout, enter `devenv shell`, repeat the M0-04 commands and run
`make test-e2e` twice as separate invocations. Use distinct run IDs and fresh data stores each time.
Compare named results, transcripts and cleanup records. A single `go test -count=2` shares suite setup
and cannot demonstrate two clean starts. Review links and examples for leaked local values.

**Rollback** — Correct inaccurate instructions against the verified commands and keep the prior
revision and failed verification details available for review.

## Exit checklist

Attach a revision and evidence link to each item before starting the M1 review.

- [x] Clean `56999ce` entered the [locked shell](21-m0-verification.md#clean-checkout).
- [x] Unit, race, Go lint, Buf lint and [coverage](21-m0-verification.md#clean-checkout) passed at `56999ce`.
- [x] E2E provisioned its own stores and [failed without Docker](21-m0-verification.md#isolated-http-runs) at `56999ce`.
- [x] Two [independent runs](21-m0-verification.md#isolated-http-runs) at `56999ce` passed with named tests and teardown.
- [x] [Test isolation](adr/0002-integration-runner.md) at `56999ce` and
  [benchmark isolation](benchmarks/baseline-a-environment.md) at `cb4f99a` used separate stores and service configs.
- [x] The [same-link transcript](21-m0-verification.md#isolated-http-runs) at `56999ce` verified destinations and the 403 observation.
- [x] Both services, frozen SPA and [Compose checks](21-m0-verification.md#clean-checkout) passed at `56999ce`.
- [x] [PR #1 and the subsequent main push](21-m0-verification.md#hosted-checks) passed all six jobs on
  the PR test merge and the merged `66e5cb1` revision.
- [x] [Baseline A](benchmarks/baseline-a.md) records the workload, clean `cb4f99a` revision, environment and accounting evidence.
- [x] [Known defects](21-m0-verification.md#known-limitations) at `66e5cb1` have observations,
  impact and milestone assignments. The [isolated backend flow](21-m0-verification.md#acceptance-review) passed.
- [x] Contributor and operator instructions at `66e5cb1` reflect the [verified commands and examples](21-m0-verification.md)
  and distinguish build checks from runtime limitations.
