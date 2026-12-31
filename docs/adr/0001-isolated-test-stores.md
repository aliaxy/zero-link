# ADR 0001 · Disposable stores for integration tests and benchmarks

**Decision** — Each suite or benchmark owns a fresh MySQL 8.4 and Redis 7.4 pair.
The caller starts the pair once, uses its connection settings and closes it after its
service processes exit. See [M0-01](../20-m0-reproducible-baseline.md#m0-01-isolate-the-stores).

## Context

The existing [suite](../../tests/integration/suite_test.go) accepts development addresses.
[RPC startup](../../services/link-rpc/internal/svc/servicecontext.go) scans the database and
starts retention work before a test can check the target. A separate database name alone
would still share Redis keys, Pub/Sub and the risk of a misdirected cleanup.

## Alternatives

- Shared Compose is convenient for manual development. Fixed names, ports and persistent
  volumes make concurrent runs and a reproducible empty start difficult.
- Per-run Compose projects would need independent port, volume and service discovery rules.
- In-memory substitutes cannot exercise MySQL migrations or actual Redis connectivity.

## Decision and trade-offs

Use Testcontainers for Go inside the root module. Keep the shared helper under `tests/internal`
so only code under `tests/` can import it. Build the helper with `integration || bench` and
gate Docker-backed tests with `integration`. Ordinary unit tests exclude the entire package.
The [Zed project settings](../../.zed/settings.json) pass `-tags=integration,bench` to
gopls for cross-file navigation without changing the build flags used by the shell or CI.
Version 0.43.0 removes a registry rate-limit diagnostic in 0.42.0 that could print Docker
credentials. Check the configured and resolved daemon endpoints before creating containers.
Allow a local Unix socket or a loopback TCP endpoint. Reject non-local host overrides.
Prime Docker discovery with a ten-second budget or the caller's earlier deadline.
Publish only dynamically allocated loopback ports, verify the run label and mapped endpoints,
and issue per-run credentials. Ignore application DSNs from the shell. Apply the repository's
existing migrations through golang-migrate and check the clean version and active seed user.
Keep multi-statement support on the migration connection only. Own the migration pool and
connection explicitly so a failed driver initialization can release both. After the driver
accepts the connection, closing the driver releases it.

The race detector reproduced concurrent access to the internal stop flag in golang-migrate
4.19.1 when cancellation occurred during the first migration read. Run one step at a time,
verify its clean version and check cancellation between steps. A step already in progress
can finish before cancellation is returned. Bound migration SQL execution to 15 seconds.

Validate the reaper port before starting any container. Keep cleanup independent of the
startup context. If Docker loses a create response, inspect the per-run name, verify its
run label and delete by immutable ID together with anonymous volumes. Never remove a
container with an unverified owner. Use the Testcontainers reaper as a fallback.

Testcontainers 0.43.0 can wait for a reaper lookup without observing cancellation.
The original goroutine wrapper returned on timeout but failed a goroutine leak check.
Run the [container worker](../../tests/internal/testenv/worker.go) in a child process
of the same tagged executable. The parent passes passwords through a private input pipe.
The worker returns verified endpoints and IDs and holds the handles until the pipe closes.
The parent still applies migrations and checks connectivity. On startup cancellation it
terminates and waits for the child, then checks both container names with a separate
ten-second budget per name. Cleanup can still fail if Docker is unreachable.
Keep Compose and normal unit tests independent.
The cost is a Docker requirement for tagged runs, image pulls, and additional Go module dependencies.

## Evidence and review

Run these checks from the repository root in the devenv shell.

| Command                                                                                                    | Local result                                               |
| ---------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| `make test`                                                                                                | Passed in 12 packages with tests. No Docker dependency.    |
| `go test -race -count=1 ./...`                                                                             | All 12 packages with tests passed.                         |
| `go test -count=1 -tags=integration ./tests/internal/testenv/...`                                          | All nine tests passed.                                     |
| `go test -race -shuffle=on -count=1 -tags=integration ./tests/internal/testenv/...`                        | All nine tests passed in shuffled order. No race reported. |
| `go test -race -count=2 -tags=integration -run '^TestCancelDuringMigration$' ./tests/internal/testenv/...` | Both cancellation runs passed.                             |
| `make lint` and `golangci-lint run --build-tags=integration ./tests/internal/testenv/...`                  | No issues.                                                 |
| `go build -tags=bench ./tests/internal/testenv/...` and `go mod tidy -diff`                                | Build passed and module files were current.                |

The [store tests](../../tests/internal/testenv/stores_test.go) passed locally with Go 1.26.3
on macOS arm64, OrbStack, MySQL 8.4.13 and Redis 7.4.12. Both starts applied the repository
migrations despite invalid ambient addresses. The second contained neither the reserved code
nor the Redis key written by the first. An invalid in-memory migration left no containers
with its run label before process exit. The Docker volume inventory matched before and after
the suite. The same label query found two live containers before cleanup and none after it.
Simulated manual removal of one container did not prevent cleanup of the other.
The [Docker checks](../../tests/internal/testenv/docker_test.go) rejected a remote host masked
by a loopback override and an invalid reaper port. Fresh subprocesses simulated stalled
discovery, a lost create response, a stalled reaper lookup, a mismatched run label and
a rate-limit error. The tests checked cleanup ownership and volume removal and looked
for a synthetic Docker credential in the output. The stalled reaper case also checked
for leaked goroutines with goleak.
These checks cover the [store lifecycle](../../tests/internal/testenv/stores.go).
Service wiring and the HTTP suite remain M0-02 work.

Revisit if cold starts dominate CI time, CI cannot provide local Docker, or parallel suites
need a different resource budget. Any replacement must preserve independent ownership and teardown.
For rollback, revert the helper and its dependency changes together. Remove only resources
identified by the affected run ID. No shared schema changes are required.

## Local debugging

For local inspection, prefix the tagged test command with `ZERO_LINK_TEST_DEBUG_HOLD=30s`
and add `-v`. Each acquired set stays available before cleanup for the requested duration
(up to five minutes). The diagnostic prints the run ID and a removal command limited to
those containers. The process stays alive during the hold so the reaper remains enabled.
CI ignores the option. Leave enough time in the test timeout for every hold.
