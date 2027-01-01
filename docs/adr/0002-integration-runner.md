# ADR 0002 · Run the HTTP suite against disposable services

## Decision

[M0-02](../20-m0-reproducible-baseline.md#m0-02-repair-the-integration-runner) uses the stores from
[ADR 0001](0001-isolated-test-stores.md). Build each service once and supervise the binaries directly.
The RPC process scans links and starts retention work during construction. Validate the entire pair of
configurations before starting RPC. Use four distinct loopback ports for the services and their metrics.
Keep temporary credentials, configuration files and raw service output out of test logs.

A shared development stack could serve a successful readiness probe while writes reach a different
database. The suite must have no fallback to Compose, local service files or shell DSNs. Direct binaries
also avoid the extra process between the runner and the listeners when using `go run`.

## Before-state evidence

On revision `3cc82d2`, a temporary test used the original fixtures with only the storage addresses and
credentials replaced by values from a fresh MySQL and Redis pair. It ran the compiled services and
corrected one missing field at a time. No credentials or response bodies were retained.

| Observation                                                                               | Fixture correction                                                                   |
| ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| RPC exited with `"Retention" is not set`                                                  | Set all three retention periods and the cleanup batch size.                          |
| RPC then exited with `"Cuckoo" is not set`                                                | Set the filter capacity explicitly.                                                  |
| API exited with `type mismatch for field "RateLimit.TrustedProxies"`                      | Supply an empty list.                                                                |
| The 27-character JWT secret logged an invalid configuration but the API still listened.   | Generate a fresh secret meeting the 32-character minimum and an independent IP salt. |
| Login returned HTTP 200 with nonempty `access_token` and `refresh_token`, but no `token`. | Check both fields and use only the access token for authenticated requests.          |

The short-secret observation is a separate service validation concern. M0-02 leaves production validation
unchanged. Review startup enforcement in M1 (admin sessions).

## Lifecycle and time budgets

The [supervisor](../../tests/internal/testenv/supervisor.go) runs in a separate process group.
It watches stdin for EOF from the test process, including after panic, direct exit or SIGKILL.
It sends the API URL and database DSN over a private pipe. Closing the report pipe on service
failure interrupts the suite before Docker teardown. The test process closes its clients and
the supervisor input on normal return, then waits up to eight minutes for cleanup.

The [runner](../../tests/internal/testenv/stack.go) creates a private directory, builds RPC and API
and starts the stores. Each build runs in its own process group with a private `GOTMPDIR`.
Cancellation stops the group, including compiler and linker subprocesses.
The [fixtures](../../tests/internal/testenv/fixtures.go) use JSON, a supported
go-zero format, so the runner can encode credentials without manual YAML escaping. Files are mode
`0600`. Validate the MySQL DSN and readiness address, Redis readiness, cache, subscription and
limiter settings, API target, service listeners and metrics listeners together. No request follows a
redirect. SQL fixtures backdate one unvisited link and create a disposable owner for the
password revocation test. The suite owns the data
until teardown, so async writers never compete with per-test row cleanup.

M1 sets the HTTP fixture access TTL to 900 seconds. Both rate limits remain at 10,000.
Sequential tests share a loopback IP and log in repeatedly. These settings do not test production
expiry or throttling. Disable request logging in the HTTP server, RPC client and RPC server.
Discard service output after identifying known failure categories in memory.

- Allow eight minutes for setup, including the existing five-minute store budget.
- Wait up to 30 seconds per readiness check. Require the RPC listener, HTTP 200 from the API's
  `/readyz` and HTTP 200 at both run-specific metrics paths. Before login, require positive
  counters for the API readiness request and RPC health check from the respective services.
  Report a sanitized failure before cleanup or any local debug hold.
  Exit of either service interrupts the wait or test run.
- Allow two minutes for the test body and three seconds to observe cancellation.
- Send SIGTERM to API then RPC. Give each eight seconds before forcing termination and waiting
  at most two more seconds for the child. Report any timeout with the PID and continue cleanup.
  Delete temporary files and close stores under their separate cleanup budget.

The old 120-second test timeout left little margin for uncached builds and image downloads.
Go also applies a backup kill timer to the entire test process. The default outer limit is
20 minutes. With a local debug hold, `make test-integration` allows 75 minutes per package
for sequential store acquisitions, holds of up to five minutes each and cleanup.
M0 used five acquisitions in the test helper package. The
[M1-01 startup test](../12-testing-strategy.md#startup-validation) adds a sixth and the
[M1-02 migration test](0006-admin-session-storage.md#verification) adds a seventh. The M1
[session dependency test](../../tests/internal/testenv/session_http_test.go) adds an eighth.
CI ignores the hold. The shorter phase limits still apply. The test cache is disabled.
The old successful skip switch was removed when replacing `TestMain` so an inherited
environment variable cannot bypass these checks.

## Local verification

- `make test-e2e` passed all 15 top-level tests and seven subtests on a fresh pair. A separate run
  with invalid `MYSQL_DSN`, `REDIS_ADDR`, `ZERO_LINK_MIGRATE_DSN` and `INTEGRATION_SKIP=true`
  still executed the full suite. No manual migrations or Compose services were needed.
- `make test-integration` passed all 14 packages with tests, including the HTTP suite and store
  helper. Unit tests, tagged vet, default lint and lint with `integration,bench` also passed.
- Cold run on a disposable Alpine 3.24 arm64 machine with Go 1.26.12, Docker 29.9.3 and
  `GOMAXPROCS=5`. Nested OverlayFS could not unpack layers. A fresh VFS data root started with
  zero images and an empty Go build cache. Go dependencies were vendored outside the repository
  for this measurement. `time make test-e2e` pulled MySQL 8.4, Redis 7.4 and Ryuk 0.14.0.
  All tests passed in 103.324 seconds for the package and 113.98 seconds wall time.
  This leaves little margin within 120 seconds for differences in download and build times.
- `go test -race -count=1 -tags=integration -run '^TestStack' ./tests/internal/testenv` covered
  invalid configurations, early RPC exit, lost test owners, metrics ownership, a stalled readiness
  response and a child ignoring SIGTERM.
- A temporary test binary received SIGTERM during an active test. Another run terminated only its
  RPC child. Both returned exit code 1, reaped both children and released all four listeners.
  An intentionally failing test also returned 1. The service directory was removed and store
  container and volume inventories matched before and after all three runs.
- With the supervisor, a temporary Go overlay exercised panic, exit code 7, SIGKILL, SIGTERM
  and RPC termination against real services. Each run opened four listeners. All closed, both
  services exited, the private directory disappeared and the labeled container inventory returned
  to its initial state. No raw service log files were created.
- Reserving the RPC metrics port in a temporary overlay caused setup to exit with code 1
  before any business test ran. The bind diagnostic preceded the two-second debug hold.
  No service or temporary directory survived.
- A temporary runner received SIGTERM during a cold RPC build after the compiler appeared.
  The runner exited with code 1. Its build group and private build directory disappeared.
- After adding the health counters, the Linux suite passed all 22 cases including subtests
  with a one-second local inspection window. The macOS integration run passed all 14 packages
  with tests and left the labeled container inventory unchanged.

## Limits and rollback

The operating system can assign a port to another process between allocation and service binding.
Treat a bind failure as a failed run even when the service keeps running.
Only a recognized failure category, service name and process status are reported for early exits.
M0-03 adds named execution checks and the one-link business scenario. If the runner fails, withdraw
the affected entry point and keep the isolated store tests. Never fall back to development stores.
