# M0 verification record

**M0 passed at `66e5cb1` on 2027-01-01 UTC.** The [exit checklist](20-m0-reproducible-baseline.md#exit-checklist)
covers reproducible backend tests, hosted CI, a fixed workload and operator instructions.
[Known limitations](#known-limitations) remain in browser sessions, link resolution and analytics.

## Clean checkout

A separate clean local clone of `56999ce8da069ec22d9b0e4f0af39bce1c1fca8d`
had no machine-local env files or service YAML overrides. Git reported a clean tree before
and after verification. The clone used the committed lockfiles and examples,
with existing machine-level tool and image caches available.

The commands below ran from the repository root in `devenv shell`. The toolchain was
devenv 2.5.0 on macOS arm64, Go 1.27.5, Node.js 22.24.0, pnpm 12.9.0,
Docker Engine 29.10.2 and Compose 5.8.1.

| Check             | Command                                         | Local result                                                          |
| ----------------- | ----------------------------------------------- | --------------------------------------------------------------------- |
| Quality           | `make check`                                    | Lint, workflow checks, unit tests and both source scans passed        |
| Race and coverage | `make test-race`                                | Passed with 30.9% statement coverage                                  |
| Service build     | `make build-services`                           | API and RPC compiled                                                  |
| SPA build         | `make web-install-frozen` then `make web-build` | Passed with a large-chunk warning                                     |
| Compose           | `make compose-check`                            | Three Go binaries scanned without findings, both configurations valid |
| Isolated E2E      | `make test-e2e` twice                           | Both passed with separate stores and identical named test sets        |

These are the recorded invocations. To reproduce CI, use the
[CI command list](adr/0004-github-actions.md#local-commands), which explicitly
sets `CGO_ENABLED=1` for the race job.

Unit and race each ran 138 tests and 121 subtests in 16 packages.
The race report included `coverage.out` and `coverage.txt`. Service subprocesses
run outside that instrumentation. Both Compose validations also passed directly.

```bash
docker compose -f deploy/docker-compose.infra.yml config --quiet
docker compose --env-file .env.compose.example -f deploy/docker-compose.yml config --quiet
```

This checks configuration and shipped Go executables. Full deployment, trace
delivery, browser login and recovery were outside the automated run. The SPA
build warned about chunks over 500 kB. It completed successfully.

## Isolated HTTP runs

Run twice as separate commands. Check the printed `summary.txt` after each run.
On an idle Docker host, inspect the `zero-link.test.run` label during execution
and check for leftover containers before and after each run.

```bash
docker ps -aq --filter label=zero-link.test.run
make test-e2e
docker ps -aq --filter label=zero-link.test.run
make test-e2e
docker ps -aq --filter label=zero-link.test.run
```

Each invocation produced one package, 15 passing tests and 10 passing subtests.
The sorted named pass lists matched. Docker observations showed one MySQL and
one Redis container per run, four distinct container IDs in total and no labeled
containers left after either invocation. The fingerprints below are the first
12 hex digits of SHA-256 over the run label followed by a newline.

| Result directory | Run fingerprint | PV | UV | Samples after 403 | Observed duration | Largest gap |
| ---------------- | --------------- | -- | -- | ----------------- | ----------------- | ----------- |
| `e2e.ffojtGfv`   | `62be88ea2ecd`  | 2  | 2  | 28                | 8,017 ms          | 349 ms      |
| `e2e.qO19DeVZ`   | `d36c5674e728`  | 2  | 1  | 28                | 8,008 ms          | 324 ms      |

Both [lifecycle tests](../tests/integration/lifecycle_test.go) logged HTTP 200 for
login, creation and details. Details and both 302 destinations matched the
original URL. Stats returned 200 for the UTC day 2027-01-01. Disabling the link
returned 200 and the next request returned 403. Every subsequent stats sample
matched its own pre-disable values. This bounded observation cannot exclude later writes.

A direct transcript comparison exposed the UV difference above. The test requires
two PV and unchanged statistics after disable. It does not require identical UV
across runs. All other business outcomes matched. M3 owns the discrepancy.

With `DOCKER_HOST` set for one invocation to a nonexistent local Unix socket,
`make test-e2e` reported “Local Docker unavailable”, rejected the empty suite and
exited 2. No labeled containers remained. The check left the local daemon running.

## HTTP examples

For the M0-07 [HTTP examples](../tests/httpyac/README.md), httpyac 6.16.7 sent
each of 14 named requests to a temporary loopback stub using synthetic private
values. Checks covered methods, paths, bearer headers, refresh and password
substitution, date filters and a single unfollowed 302. The stub verifies request
construction only. The independent E2E runs above used the real service binaries.

## Hosted checks

The [push at `56999ce`](https://github.com/aliaxy/zero-link/actions/runs/53137172644) preceded
[PR #1](https://github.com/aliaxy/zero-link/pull/1). The [PR run](https://github.com/aliaxy/zero-link/actions/runs/53137213267)
tested GitHub's temporary merge `b7ce520` for head `18a1d53`. Rebase and merge created
`66e5cb1` directly after `56999ce`. Its Git tree matched `18a1d53`. The independent
[main run](https://github.com/aliaxy/zero-link/actions/runs/53138147361) tested `66e5cb1`.
Both passed all six jobs on the first attempt in 260 and 270 seconds respectively.

The PR and main columns show setup / total seconds for each [job](../.github/workflows/ci.yml).
Setup includes checkout, environment bootstrap and dependency preparation.
The [earlier main run](https://github.com/aliaxy/zero-link/actions/runs/53125554873)
at `b4688c7` had five dependency cache misses. All five were hits on both later runs below.
Compose skips the dependency cache. The jobs overlap and runner conditions vary, so these
observations cannot isolate the effect of caching.

| Job               | Setup at `b4688c7` (s) |                  PR (s) |           Merged main (s) |
| ----------------- | ---------------------: | ----------------------: | ------------------------: |
| Quality           |                    100 | [101 / 255][pr-quality] |  [93 / 246][main-quality] |
| Race and coverage |                     87 |     [88 / 211][pr-race] |    [102 / 267][main-race] |
| Service build     |                     96 | [97 / 185][pr-services] | [66 / 131][main-services] |
| SPA build         |                     94 |       [76 / 91][pr-spa] |     [122 / 140][main-spa] |
| Compose           |                     88 |  [68 / 207][pr-compose] |  [84 / 261][main-compose] |
| Isolated E2E      |                    118 |      [99 / 257][pr-e2e] |      [68 / 177][main-e2e] |

[pr-quality]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684346
[pr-race]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684289
[pr-services]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684042
[pr-spa]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684286
[pr-compose]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684471
[pr-e2e]: https://github.com/aliaxy/zero-link/actions/runs/53137213267/job/164546684196
[main-quality]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594404
[main-race]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594282
[main-services]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594112
[main-spa]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594374
[main-compose]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594321
[main-e2e]: https://github.com/aliaxy/zero-link/actions/runs/53138147361/job/164549594302

Both runs reported Nix 2.36.1, devenv 2.5.0, Go 1.27.5, Node.js 22.24.0,
pnpm 12.9.0, Docker 28.0.4 and Compose 2.38.2. Quality used golangci-lint 2.16.0,
Buf 1.76.0, actionlint 1.7.12, ShellCheck 0.11.0 and govulncheck 1.11.0.

All twelve downloaded summaries matched the tested revisions and reported
`phase=complete exit=0` and `cleanup_exit=0`. All test jobs reported `verified=true`,
successful replay and zero failures. In each run, Quality and Race each executed
138 tests and 121 subtests. Recalculating statement coverage from each downloaded
atomic profile yielded 30.9%, matching both summaries. See [artifact retention](adr/0004-github-actions.md#evidence).

Each E2E run passed 15 tests and 10 subtests. Login, creation, details and disable
returned 200. Both redirects returned 302 with the expected destination. The PR
recorded 2 PV and 1 UV, while main recorded 2 PV and 2 UV. After the 403, all
28 samples in each run matched that run's own counts over 8,002 ms, with a maximum
gap of 301 ms. The [M0 scenario](20-m0-reproducible-baseline.md#one-link-http-scenario)
requires exactly 2 PV and stable counts after disable. UV deduplication remains open in M3.

## Acceptance review

On a clean working tree at `66e5cb1`, `CI=true ZERO_LINK_TEST_DEBUG_HOLD=0s make test-integration`
in the locked shell passed 138 unit tests and 121 subtests in 16 packages, then 33 tests
and 33 subtests across the [store and supervisor](adr/0002-integration-runner.md) and
[HTTP](adr/0003-test-execution.md) packages. The lifecycle recorded 2 PV and 2 UV.
After the 403, all 28 samples stayed unchanged over 8,004 ms with a maximum gap of
304 ms. Before and after the command, `docker ps -aq --filter label=zero-link.test.run`
returned no containers and the sorted `docker volume ls -q` inventories matched.
Git still reported a clean tree.

The service code, test harness, schema and Go dependencies were unchanged from
`cb4f99a` through `66e5cb1`. Rechecking the [Baseline A](benchmarks/baseline-a.md)
workload hash, saved k6 events and SQL snapshots reproduced 6,000 correct redirects
in 60 seconds, p50/p95/p99 of 1.375/1.922/2.264 ms and zero dropped iterations.
Including warm-up, all 9,000 redirects reconciled with 9,000 events and a PV increase
of 9,000. The [manifest](benchmarks/baseline-a-environment.md) describes the original
run. This review reused that run and makes no capacity or delivery guarantee.

The isolated backend lifecycle passed. The next design review covers M1 admin sessions,
including browser recovery, startup validation and concurrent refresh.

## Known limitations

The findings below separate runtime observations from code inspection.
See the [evolution design](18-optimization-and-agent-evolution.md) for acceptance cases.

- **M1 · Startup validation.** [M0-02](adr/0002-integration-runner.md) observed
  the API still listening after logging a 27-character JWT secret validation
  error. [The validator](../services/link-api/pkg/configvalidator/configvalidator.go)
  logs and returns. A deployment can pass readiness with a secret below the
  required minimum. Verify configuration before launch and test rejection before
  listening in M1. This observation comes from the earlier fixture experiment.
- **M1 · Browser sessions.** Compare the [auth store](../web/admin/src/stores/auth.js)
  with [login](../services/link-api/internal/logic/admin/loginlogic.go). Reading
  `data.token` leaves the browser without the returned access JWT. Use the HTTP
  examples for protected calls until login and refresh recovery are tested.
- **M1 · Session rotation.** [Redis rotation](../services/link-api/internal/auth/refreshtoken.go)
  reads and deletes separately. Concurrent refreshes may both succeed. Password
  change can succeed despite revocation failure, and issued JWTs last until expiry.
- **M2 · Code ownership.** [Creation](../services/link-rpc/internal/logic/linkservice/createshortlinklogic.go)
  checks reservations only for custom codes and generates once. Collisions,
  case differences and archived codes need explicit ownership tests.
- **M2 · Resolution.** A missed code notification can cause a false 404 on another
  instance because [filter misses](05-cache-and-redirect-design.md) skip storage.
  A limiter backend error and a quota rejection both appear as 429.
- **M3 · Visit accounting.** The observed UV divergence is consistent with the
  [separate lookup and insert](07-analytics-design.md). The runs did not trace
  the exact interleaving. A full queue, shutdown or a failed upsert can also
  separate redirects, events and PV. Test these failures independently.
- **M4 · Measurement.** [Baseline A](benchmarks/baseline-a.md) on `cb4f99a` is
  one fixed-rate observation. It cannot establish capacity or variance. Repeat
  matched runs and verify traces before attributing a bottleneck. Redirect logs
  can include full destinations. Review [logging](09-observability-design.md#logging)
  and redact captured evidence before sharing.

## Corrections and rollback

When a check contradicts the instructions, correct them against the tested
revision. Retain the prior revision and a sanitized failure record with the
command, failing phase, observed result and impact for review. Link the new
verification alongside the original evidence. Keep private configuration,
raw events, logs and benchmark output out of Git.
