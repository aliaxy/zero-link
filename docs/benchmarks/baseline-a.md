# Baseline A · Hot-link redirects

**Accepted for M0-06.** At 100 requests/s, all 6,000 measured responses returned
HTTP 302 with the exact destination. Measured p99 was **2.264 ms**. Across both
phases the database recorded all 9,000 expected events and 9,000 daily page views.

This is one fixed-rate reference on `cb4f99a`. See the [environment manifest](baseline-a-environment.md)
for the full revision, dependency versions, machine, settings and repeat commands.
The [comparison plan](../19-evolution-implementation-plan.md#performance-comparisons)
calls for matched controls in M4. This run cannot establish saturation throughput,
run-to-run variation or a stable latency objective.

## Attempts and scope

All times below are UTC on 2027-01-01. Both commands ran sequentially on the clean
merged commit. No other project tests or builds were scheduled during measurement.

| Command            | Evidence ID                  | Command window    | Disposition                            |
| ------------------ | ---------------------------- | ----------------- | -------------------------------------- |
| `make bench-quota` | `bench-quota.T5zXXjZl`       | 11:25:06–11:25:32 | Control passed on an independent stack |
| `make bench`       | `20270101T112532Z-318619925` | 11:25:32–11:27:23 | Accepted on attempt 1                  |

The control recorded a named pass for [TestRedirectQuota](../../tests/benchmark/quota_test.go).
Requests 1–20 returned 302 and request 21 returned 429 within one second. Its link
and stores were separate from the load run. The benchmark requested generator start
at `11:25:49.849027Z` and the supervisor observed exit at `11:27:19.933902Z`.
There were no retries or discarded M0-06 attempts. Earlier [harness checks](../adr/0005-redirect-benchmark.md#harness-verification)
used a development working tree and are excluded.

## HTTP results

The [workload](../../tests/benchmark/workload.js) sent one GET to the same seeded
short code per iteration. Redirect following was off. Only a 302 with the exact
Location counts toward correct throughput. Every 302 counts toward reconciliation.

| Metric                                             |       Warm-up |   Measurement |
| -------------------------------------------------- | ------------: | ------------: |
| Scheduled seconds                                  |            30 |            60 |
| Scheduled / started                                | 3,000 / 3,000 | 6,000 / 6,000 |
| Completed requests / iterations                    | 3,000 / 3,000 | 6,000 / 6,000 |
| HTTP 302 / exact Location                          | 3,000 / 3,000 | 6,000 / 6,000 |
| Wrong Location / other statuses / transport errors |     0 / 0 / 0 |     0 / 0 / 0 |
| Dropped k6 iterations                              |             0 |             0 |
| Correct redirects/s                                |           100 |           100 |

The 6,000 measurement-only `http_req_duration` values gave **p50 1.375 ms**,
**p95 1.922 ms** and **p99 2.264 ms**. These are client-side HTTP durations
through the redirect response. They exclude the destination fetch and asynchronous
database completion. The k6 console combines both phases, so its p95 differs.

## Committed visits

The [SQL snapshot](../../tests/benchmark/database.go) covered the hot link across
all UTC dates. The [ledger](../../tests/benchmark/accounting.go) subtracts the
committed increment from the observed 302 count.

| Comparison         | Observed 302s | Initial | Final | Signed gap |
| ------------------ | ------------: | ------: | ----: | ---------: |
| Warm-up events     |         3,000 |       0 | 3,000 |          0 |
| Measurement events |         6,000 |       0 | 6,000 |          0 |
| All events         |         9,000 |       0 | 9,000 |          0 |
| Daily PV           |         9,000 |       0 | 9,000 |          0 |

The only affected UTC day was 2027-01-01. Its event delta minus PV delta was
zero. Phase labels come from the synthetic User-Agent on event rows. The daily
table has no phase label. Reconciliation resolved in **178 ms** of the 30 s budget,
including k6 output parsing. The interval measures when equality was confirmed.
Individual write latencies were outside this protocol. Equal totals cannot rule out offsetting duplicates and
losses. There is no observed count discrepancy to escalate to M3.

## Resource observations

All 20 [samples](../../tests/benchmark/collect.go) were present. Between the
initial and final snapshots, the [runner](../../tests/benchmark/run.go) labelled
five slots as warm-up and 13 as measurement, including the optional 90 s tick.
The maximum absolute deviation from the 5 s schedule was 1.071 ms.

The ranges below use [host time slots](../adr/0005-redirect-benchmark.md#traffic-and-evidence)
relative to the generator start request. HTTP counts and latency use k6 scenario
tags. The 30 s sample began at `11:26:19.849125Z`, during warm-up traffic and
63.755 ms before the first measurement request at `11:26:19.912880Z`. Among the
13 measurement slots, this sample sets both RSS minima and the RPC goroutine
maximum. Keeping it preserves the sampling protocol. The HTTP percentiles still
include only the 6,000 requests tagged by k6 as measurement.

| Service | Metric     | Initial | Measurement min–max |  Final |
| ------- | ---------- | ------: | ------------------: | -----: |
| API     | CPU (%)    |    15.1 |            9.9–15.8 |    6.9 |
| API     | RSS (KiB)  |  41,072 |       52,752–54,064 | 54,064 |
| API     | Goroutines |      26 |               66–67 |     26 |
| RPC     | CPU (%)    |     1.2 |           17.3–27.2 |   12.0 |
| RPC     | RSS (KiB)  |  46,320 |       55,280–56,176 | 56,176 |
| RPC     | Goroutines |      23 |               24–31 |     25 |

CPU percentages use the host's `ps` smoothing. Ranges describe observed samples
only. The final RPC scrape reported 9,000 redirect hits, 9,000 successful
ResolveShortLink calls, 9,000 successful RecordVisit calls and 9,000 successful
analytics events. Those four series were absent initially. No other RPC codes
or redirect results appeared in the captured series.

The queue gauge was absent at the initial, 5 s and 10 s samples. All 17 subsequent
readings were zero. Its 15 s refresh can hide spikes. The API analytics drop counter
and RPC analytics error series were absent throughout, so their counts are **unknown**.
These optional series are distinct from the verified k6 iteration counts.
All [required observations](../../tests/benchmark/metrics.go) were available.

## Verification

Both commands exited successfully. No run-labelled containers remained after either
command. The working tree remained clean. Independent replay of the private JSON
stream and SQL snapshots confirmed the following checks.

1. Group `bench_started`, `bench_completed`, `http_reqs` and `iterations` by
   scenario. Count `response=302` and `exact=true` together. The measured rate is
   6,000 / 60 = 100 correct redirects/s.
2. Sort the measurement durations numerically. The [nearest-rank rule](../../tests/benchmark/traffic.go)
   selects one-based positions 3,000, 5,700 and 5,940.
3. For each phase, subtract final minus initial events from its 302 count.
   Repeat for both totals using 3,000 + 6,000 = 9,000. Check the event and PV
   deltas on each date separately.
4. Verify the clean revision and workload hash, each interior sample slot and
   the final resolution. If a mismatch emerges, retain this ID, withdraw it from
   comparisons and record any replacement as a separate attempt.

The ignored directory `.cache/benchmarks/20270101T112532Z-318619925/` contains
the local evidence. The following SHA-256 digests identify this attempt only.
Keep raw streams, diagnostics and private endpoints out of version control.

| Local artifact | SHA-256                                                            |
| -------------- | ------------------------------------------------------------------ |
| `report.json`  | `8778ca97de787de77633fc1ec0ac8d28ea13ee413141d2588ea4f8ad994756da` |
| `k6.json`      | `f3823e995796b11e044b18a94605aade772dd004e178816e2cb3c78c0e4bb523` |
| `k6.log`       | `3958685bd6acf5c99bfb5d24b129f137b6d36d7b8ddee8efd45850fcbaecaf5c` |
