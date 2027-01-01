# ADR 0005 · Measure one hot redirect on an isolated stack

## Decision

Run `devenv --profile bench shell` at the repository root with a local Docker daemon.
Check `k6 version`, then use `make bench-quota` for the limiter control and
`make bench` for one [M0-05](../20-m0-reproducible-baseline.md#m0-05-build-the-benchmark-harness)
attempt. Do not start Compose or supply an API URL. k6 is optional outside this profile.
The harness needs Go, Docker, k6 and a host `ps` supporting `pcpu` and `rss`.

Both commands use the [supervisor](0002-integration-runner.md) and a new migrated MySQL
and Redis pair. Each attempt builds both services, reserves four loopback ports and writes
private fixtures. Before launching the stores, the worker records the version, CPUs and
memory from its validated local Docker endpoint. After the initial observations,
the runner sends the evidence directory over the private input pipe. The supervisor
runs k6 and timestamps its exit immediately after waiting for it. On owner EOF,
including SIGKILL, it cancels and reaps k6 before stopping the API, RPC and stores.
The Make targets disable debug holds. Never point the workload at a development installation.

## Control and data

[Seed v1](../../tests/benchmark/seed.go) inserts 10,000 active, non-expiring links in
batches of 500 before the RPC filter loads. Codes run from `b100000` to `b109999`.
The seed verifies the row count, active set, distinct codes under the database collation
and the exact hot target. Only k6 calls `/b100000`, which points to
`https://example.org/benchmark/0`. Readiness uses `/readyz` and service metrics.

The control and measurement share the [test fixtures](../../tests/internal/testenv/fixtures.go).
The Redis limiter stays enabled with no trusted proxies. Both set the login quota to 10/minute.
On a separate stack the [example quota](../../etc/link-api.example.yaml) requires
20 consecutive 302s on a different code and a 429 on request 21, all within one second.
Retry a burst that spans windows at most twice after key expiry. The control uses
both `integration` and `bench` tags. The [test verifier](0003-test-execution.md) overrides
ambient Go filters and requires a named run and pass for `TestRedirectQuota`.
Inspect `summary.txt` in the printed `.cache/test-results/bench-quota.*/` directory.
The only tuning change for load is 1,000 redirects/s per IP. Record the configured value from
the supervisor, independently of the workload rate.

Compared with local development, both use generated credentials and salts, temporary
store addresses, test service names, private metrics paths, a 3,600-second token lifetime
and the fixture CORS origin. API request logging, RPC server Stat and client Duration
are disabled to avoid logging request content. No trace exporter is configured.
Other middleware and HTTP limits use go-zero defaults, including 10,000 connections,
1 MiB bodies and a 3 s timeout. Retention, filter capacity and the analytics workers
and queue are unchanged. No service or migration changes are part of this decision.

## Traffic and evidence

The [Go plan](../../tests/benchmark/plan.go) supplies both k6 scenario durations and
the arrival rate, and determines expected counts and resource sampling slots.
The [workload](../../tests/benchmark/workload.js) runs on the host alongside both services.
Two [constant-arrival-rate scenarios](https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/)
issue one GET per iteration at 100/s with 40 preallocated VUs and a maximum of 100 per
scenario. There is no redirect following or retry. The request timeout is 3 s with 5 s
for outstanding iterations. Separate scenario tags and synthetic User-Agent values
attribute late completions to their original phase.

The two windows are [0, 30) and [30, 90) seconds. k6 schedules the first arrival at zero.
At a 10 ms period the final desired ticks are 29,990 and 59,990 ms into each window.
Stop scheduling 5 ms after each final tick to exclude the next boundary. With an executor
timer exactly on the boundary an extra iteration was observed in a dry run. Never truncate,
ignore or rescale extra arrivals. Expect exactly 3,000 and 6,000 starts and completions.

Each `make bench` attempt creates a private directory under `.cache/benchmarks/<run-id>/`. Keep it
local. The [k6 JSON stream](https://grafana.com/docs/k6/latest/results-output/real-time/json/)
and `k6.log` can include local addresses. Inspect `report.json` for version information,
phase counters, measured latency, observations, SQL evidence and outcome. Archive failures
as well as successful runs. Publish only reviewed, sanitized results.

- Count status zero as a transport error. Count every 302 for SQL reconciliation.
  Only a 302 with the exact Location contributes to correct redirects per second.
  Divide by the scheduled window in seconds. Use nearest-rank p50/p95/p99 of measured
  `http_req_duration` in milliseconds, including failed requests and excluding warm-up.
- Sample before load, every 5 s during traffic and after reconciliation. Stage labels
  for resource samples use elapsed host time from the start request. Require one
  ordered sample per interior slot (5 through 85 s), within half a period of its
  target. The 90 s tick may race exit. `ps` reports host-specific
  CPU percentages and RSS in KiB. CPU smoothing varies by OS. The gauge for the analytics
  queue updates every 15 s and misses spikes. Capture goroutines, redirect results,
  RecordVisit and ResolveShortLink RPC codes, analytics outcomes, queue depth and drops.
  Counter vectors such as errors and drops may only appear after their first increment.
  Preserve absent series in each sample. Their absence cannot establish a zero count.
- Query the hot link before traffic and poll MySQL every 500 ms for up to 30 s from
  generator exit. A single statement reads phase counts, all event rows and PV over all
  UTC dates. Report observed 302s minus committed deltas. The daily table cannot attribute
  PV to phases. Require equality of all four comparisons
  and matching event and PV deltas for each UTC date. A zero queue or a successful
  RPC cannot establish that a write committed. Retain the last snapshot and signed gaps
  on timeout. The elapsed wait includes parsing and any sampling still underway
  when k6 exits. Missing or null duration values and malformed counters invalidate
  the stream. On generator failure or incomplete traffic evidence, retain a final SQL
  snapshot where available. A missing or invalid stream leaves `Traffic` null.
  Null resolution and deltas mean comparison was impossible.

A nonzero exit calls for inspection. Reject missed load, drops, wrong responses and missing
required observations. Keep unresolved accounting for M3 investigation. These runs exercise
one fixed rate on one machine. The first clean reference report belongs to M0-06. The
harness does not establish maximum throughput or a stable latency target.

## Harness verification

On the M0-05 working tree based on `b4688c7`, the first dry run exposed an extra
boundary tick and missing metric endpoints in the supervisor handoff. The evaluator
rejected that run. Two subsequent attempts delivered 3,000 warm-up and 6,000 measured
requests each, with exact destinations, no dropped iterations and matching event and
PV totals. The second run retained 20 observations and matched the independent replay
of HTTP counts and measured percentiles. A separate test covers opposing date gaps.

Review exposed a boundary error when a tick just before 30 s was collected just
after 30 s. Assigning the nearest scheduled slot fixed it. Replay rejected missing
interior samples and durations with all 6,000 values removed. A failed generator
left the final SQL counts available with unknown resolution. Killing a separate
runner during real traffic confirmed that k6, both services, the store worker and
the supervisor exited.

The quota control verified twenty 302s followed by a 429 even with a persisted
test skip filter. The isolated store and HTTP tests passed. These checks ran
alongside other development tasks and do not qualify as Baseline A.

## When to reconsider

- Add multiple hot codes or a skewed distribution when measuring cache churn or misses.
- Move k6 to an independent host if generator CPU or dropped iterations limit the offered load.
- Increase instrumentation frequency when short queue spikes matter. Polling a stale
  gauge more often alone cannot recover the peaks.
- Introduce a separate rate sweep when the question becomes saturation or maximum capacity.
  Version any changed protocol and establish a fresh reference before comparing results.

## Rollback

Remove the optional profile, Make targets and benchmark package. Keep the integration
supervisor and remove only its benchmark-specific preparation and observation hooks.
Retain evidence from earlier attempts.
