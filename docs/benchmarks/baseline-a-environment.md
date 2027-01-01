# Baseline A environment

This manifest accompanies the [M0-06 result](baseline-a.md) for run
`20270101T112532Z-318619925`. It records the inputs needed to repeat the
[fixed-rate protocol](../20-m0-reproducible-baseline.md#baseline-a-protocol).
The measured source is the clean parent of this documentation change.

## Source identity

Both services and the generator supervisor were built from the same checkout.
The service tree IDs include the Dockerfiles and documentation. The benchmark
used native service binaries built by [the supervisor](../../tests/internal/testenv/stack.go).

| Object                                                        | Git SHA or digest                                                  |
| ------------------------------------------------------------- | ------------------------------------------------------------------ |
| Service and harness commit on local main                      | `cb4f99a7a09125f382cea9fd88dfd5692c02ee92`                         |
| Last commit touching services                                 | `d6c83846877f085cbc6a75ce3876699a908cacc6`                         |
| [API tree](../../services/link-api/)                          | `270e83b311d2955742246ea7e8f30a401a75992e`                         |
| [RPC tree](../../services/link-rpc/)                          | `be8859785c51a80a0f7a51b9f8df38c39ce4c957`                         |
| [Harness tree](../../tests/benchmark/)                        | `769bd24fb7a411d88255ccaf442c184bce7f5382`                         |
| [Shared test environment tree](../../tests/internal/testenv/) | `22e36f59a7d01096e1b43f62dd58bca4252f9ed7`                         |
| [Migration tree](../../migrations/)                           | `d58a944129aff8571ef79c0c7d7f64bd16e42ba4`                         |
| [Workload blob](../../tests/benchmark/workload.js)            | `1955da38fe76e219814b2b9b3fa57cf0879789d2`                         |
| Workload SHA-256                                              | `d598b21b99f1dd4abb9a3d48ff2f0dcb0ca3cbe6d3f52cd79dc43d2e37ff0fcc` |
| [Go module](../../go.mod) blob                                | `c894749d8c556227907ab3384e035a2f80211883`                         |
| [Module checksums](../../go.sum) blob                         | `b9e87ed6f0ffb11c80954a258137e93228c878f3`                         |
| [Development lock](../../devenv.lock) blob                    | `270c2592d14e78d11261e4603a74a0c1d91b79de`                         |

### Changes since planning

The planning point was `ed37de48f1eded2fa94f1cbe27e82268552f36c4`.
M0 introduced isolated stores, HTTP verification, CI and the benchmark. The Go
toolchain moved from 1.26.3 to 1.27.5. Among the direct dependencies, gRPC moved
from 1.79.3 to 1.85.1, protobuf from 1.36.11 to 1.36.12 and x/crypto from
0.52.0 to 0.60.0. The module and checksums above preserve the remaining changes.

The API now uses `errors.AsType` for parse errors, promoted JWT claim fields
and `strings.CutLast` to strip the client port. The latter runs on the redirect path.
The RPC Go sources and migrations are unchanged. Both Dockerfiles changed during
security upgrades. Service images were outside this run. Use the measured commit
for comparisons, since there is no matching measurement at the planning point.

## Machine and software

| Component            | Observed value                                                                                        |
| -------------------- | ----------------------------------------------------------------------------------------------------- |
| Host                 | macOS 27.3 (26C62), darwin/arm64, Apple M4                                                            |
| Host resources       | 10 physical and 10 logical CPUs, 17,179,869,184 bytes RAM (16 GiB)                                    |
| Placement            | k6, runner, API and RPC on the same host. MySQL and Redis inside local Docker.                        |
| Docker daemon        | 29.10.2, aarch64, 10 CPUs, 8,424,263,680 bytes                                                        |
| MySQL                | `mysql:8.4`, server 8.4.13                                                                            |
| Redis                | `redis:7.4`, server 7.4.12                                                                            |
| Tooling              | devenv 2.5.0, Go 1.27.5, k6 2.4.0 built with Go 1.27.5                                                |
| Go environment       | GOARM64 v8.0, CGO enabled. GOMAXPROCS, GOMEMLIMIT and GOGC unset in the shell.                        |
| Service dependencies | go-zero 1.10.1, MySQL driver 1.9.3, go-redis v9.18.0, cuckoofilter v0.0.0-20240715131351-a2f2c23f1771 |
| Harness dependencies | Testcontainers for Go 0.43.0, golang-migrate v4.19.1, Moby API 1.54.2 and client 0.4.0                |

Docker totals are shared daemon limits. The [store worker](../../tests/internal/testenv/worker.go)
does not assign per-container CPU or memory limits. Tags can move. Compare the
recorded image IDs below before treating a repeat as matched.

- MySQL image ID `sha256:40cbe63f35f4ebcf8261d4bf3eceabce8a7d0043fef38b36315206a0c91a60ea`
- Redis image ID `sha256:19f8c410eb398a34e767a57c9fd37cb9fb6e8c7b34439db8e8b856d861c10669`

## Effective settings

- [Seed v1](../../tests/benchmark/seed.go) creates 10,000 active, non-expiring links
  in 20 batches before RPC loads its filter. Only k6 requests `b100000`, expecting
  exactly `https://example.org/benchmark/0`. The separate quota control uses `b100001`.
- [The plan](../../tests/benchmark/plan.go) sets 100 arrivals/s, a 30 s warm-up
  and 60 s measurement. Each scenario has 40 preallocated virtual users, a maximum
  of 100 and 5 s graceful stop. One GET per iteration, 3 s timeout, no follow or retry.
  The [boundary rule](../adr/0005-redirect-benchmark.md#traffic-and-evidence)
  stops scheduling after 29,995 and 59,995 ms. Keep the full nominal denominators.
- [Benchmark overrides](../../tests/internal/testenv/benchmark.go) keep Redis enabled.
  The redirect quota is 1,000/s per IP for load and 20/s for control. Both use
  10 logins/min per IP, no trusted proxies and a 3,600 s token lifetime.
- [Fixtures](../../tests/internal/testenv/fixtures.go) use fresh credentials, salts,
  loopback ports and private metric paths. API request logging, RPC server Stat
  and RPC client Duration are disabled. No trace exporter is configured.
  The API inherits go-zero defaults of 10,000 connections, 1 MiB bodies and a 3 s timeout.
- [Analytics](../../services/link-api/internal/middleware/analyticsmiddleware.go)
  uses eight workers, a 2,000-job queue and a 15 s queue gauge.
  RPC filter capacity is 1,000,000. Retention is 90 days for events, 365 for links
  and 730 for daily statistics, in batches of 1,000.

### Request deadlines

The k6 request and the API HTTP server each have a 3 s timeout. After a redirect,
an analytics worker takes a job off the queue and creates a separate 3 s context
around `RecordVisit`. Time spent in the queue is outside that context.

The [fixtures](../../tests/internal/testenv/fixtures.go) leave the go-zero v1.10.1
`zrpc/config.go` defaults in place. Both the RPC client and the RPC server set
2 s timeouts for unary calls, including `ResolveShortLink` and `RecordVisit`.
The earliest applicable deadline wins. The worker's 3 s context therefore does
not give the RPC three full seconds. The [30 s reconciliation window](../../tests/benchmark/database.go)
starts at generator exit and applies to the benchmark's SQL checks.

## Reproduction

Start at the repository root in a clean checkout of the measured revision
(`git checkout --detach cb4f99a7a09125f382cea9fd88dfd5692c02ee92`).
Use the same local Docker daemon for the CLI and Testcontainers. No Compose stack,
manual migration or external API URL is needed. Keep other test and build jobs idle.
The label check covers all zero-link test runs on that daemon. If it finds any
containers, check ownership before proceeding.

Use this checked sequence for new runs. It verifies the initial state and repeats
the checks after each command, including failures. A failed Docker query or a
remaining container stops the sequence. A failing Make target keeps its exit code.

```bash
devenv --profile bench shell -- bash -ec '
set -eu
check_benchmark_state() {
    local containers revision changes
    containers=$(docker ps -aq --filter label=zero-link.test.run) || {
        echo "Cannot verify Docker cleanup" >&2
        return 1
    }
    if [ -n "$containers" ]; then
        echo "Run-labelled containers remain" >&2
        return 1
    fi
    revision=$(git rev-parse HEAD) || return 1
    changes=$(git status --short) || return 1
    echo "$revision"
    if [ "$revision" != cb4f99a7a09125f382cea9fd88dfd5692c02ee92 ] || [ -n "$changes" ]; then
        echo "Expected a clean checkout of cb4f99a" >&2
        return 1
    fi
}

check_benchmark_state
k6 version
for target in bench-quota bench; do
    result=0
    date -u "+%FT%TZ"
    make "$target" || result=$?
    date -u "+%FT%TZ"
    state=0
    check_benchmark_state || state=$?
    if [ "$result" -ne 0 ]; then exit "$result"; fi
    if [ "$state" -ne 0 ]; then exit "$state"; fi
done
'
```

### Original invocation

The following transcript preserves the commands used for Baseline A on
`docs/performance-baseline` at the same SHA as local `main`. Both Docker queries
reported no containers and no query errors were observed. The original empty-output
test and pipeline could mask query failures, and the last count did not affect
the exit status. Use the checked sequence above for future runs.

```text
devenv --profile bench shell -- bash -ec '
set -eu
git rev-parse HEAD
git status --short
test "$(git rev-parse HEAD)" = cb4f99a7a09125f382cea9fd88dfd5692c02ee92
test -z "$(git status --porcelain)"
k6 version
date -u "+%FT%TZ"
make bench-quota
date -u "+%FT%TZ"
test -z "$(docker ps -aq --filter label=zero-link.test.run)"
git rev-parse HEAD
git status --short
test -z "$(git status --porcelain)"
date -u "+%FT%TZ"
result=0
make bench || result=$?
date -u "+%FT%TZ"
git status --short
docker ps -aq --filter label=zero-link.test.run | wc -l
exit "$result"
'
```

The two status checks before the commands and the final status printed nothing.
The [Make targets](../../Makefile)
override stored Go flags, disable debug holds and use the repository build cache.
The [runner](../../tests/benchmark/run.go) supplies k6 with the private URL,
expected destination, rate and durations. A new run generates new IDs and ports.
Use its own output directory when following the [checks](baseline-a.md#verification).
