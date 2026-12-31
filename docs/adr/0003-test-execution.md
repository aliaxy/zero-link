# ADR 0003 · Verify test execution and one short-link lifecycle

## Decision

At `4eb606d`, the separate redirect and stats tests used different links. The HTTP suite
checked seven of the eight routes guarded by authentication. A zero process exit alone
could not establish which tests ran. [M0-03](../20-m0-reproducible-baseline.md#m0-03-verify-the-business-flow-and-test-execution)
keeps the [isolated runner](0002-integration-runner.md) and adds two independent checks.

- [TestLinkLifecycle](../../tests/integration/lifecycle_test.go) follows the same ID and code.
  Require both tokens, fetch the created link, compare both 302 destinations exactly and wait up
  to ten seconds for exactly two visits. Reject excess PV and malformed or failed queries.
  Disable the link and require 403. Compare each day's PV and UV immediately, about every
  300 ms for eight seconds and once more at the end. The [observation window](../../tests/internal/observation/window.go)
  schedules 28 samples at fixed offsets. Each query has a 300 ms deadline. A missed interval
  or a gap over 600 ms between completions fails the test. Each query covers all UTC dates since
  the first redirect. The unauthenticated route table also exercises `PATCH /admin/password`.
- [verify.sh](../../tests/verify.sh) discovers packages with test files using `go list`, then
  runs `go test -count=1 -json` with the same package selection and build flags.
  Verification replaces ambient `GOFLAGS` with `-tags=` so filters and custom build tags
  cannot narrow a suite or enable Docker in the unit and race jobs. Make passes integration tags explicitly.
  The [checker](../../tests/testreport/main.go) pairs named runs with passes and requires a
  completed package for each suite. Every named output must belong to an active test.
  Reject named tests outside the manifest and integration packages in unit or race reports.
  Detect cached runs from Go's package result line so test logs can contain `(cached)`.
  Packages without tests can yield a Go skip or a coverage-only pass. Neither increases the totals.
  A test skip, cached result, missing required name, incomplete
  stream, test failure or failed teardown fails verification. A nonzero test exit takes precedence
  over the checker and recording statuses. The HTTP report also requires the complete redacted
  transcript, consecutive dates, a total of two PV, valid daily UV and valid sample timing.

Each run prints a private directory under `.cache/test-results/`. The named `summary.txt` lists
the revision, packages, test names, separate top-level and subtest counts, and HTTP steps when
applicable. Keep `events.json` private. It contains raw output and can include sensitive data.
The checker streams predefined failure messages and validated local debug cleanup instructions
to stderr during the run. It drains the stream after a failure so teardown can finish.
For a failed check, inspect the events locally alongside the `packages` manifest. To replay a report
from the repository root, set `dir` to the printed directory and select the original suite.

```sh
go run ./tests/testreport -suite e2e -packages "$dir/packages" < "$dir/events.json"
```

## Local verification

The following results came from the M0-03 working tree based on `4eb606d` with Go 1.26.3
on macOS arm64. Counts describe these runs. The checker derives them from each event stream.

| Command                        | Packages | Top-level tests | Subtests |
| ------------------------------ | -------- | --------------- | -------- |
| `make check`                   | 14       | 126             | 104      |
| `make test-race`               | 14       | 126             | 104      |
| `make test-integration` unit   | 14       | 126             | 104      |
| `make test-integration` tagged | 2        | 32              | 33       |
| `make test-e2e`                | 1        | 15              | 10       |

Both Go lint configurations and Buf lint passed. The race run reported 26.8% statement
coverage in `coverage.txt` from `coverage.out`. This measures unit tests only. The tagged
run left the labeled Docker container inventory unchanged. The checker rejected empty, skipped,
truncated, failed and cached inputs. A simulated test exit of 23 took precedence over a checker failure.
The verification commands ran with ambient test filters. The unit and race jobs passed with
an unavailable Docker socket and an ambient integration tag. The E2E job against that socket
failed with a Docker diagnostic. Both `devenv tasks run zero:check` and
`devenv test` passed with the pinned environment.

A temporary Go overlay replaced suite startup with a local HTTP stub to exercise a date
boundary. Two UTC rows with one visit each passed. HTTP 503, a null UV, excess PV, a duplicate
date, trailing JSON and a UV-only change during observation each failed independently.
A simulated 8.2-second stats request failed at the 300 ms deadline.
The overlay simulated the date split. The real service runs stayed within one UTC day.

The first HTTP run revealed that link detail and update use `OK` while stats uses `SUCCESS`.
The corrected assertions follow the existing service contracts. The standalone E2E run produced
this transcript.

```text
lifecycle login status=200
lifecycle create status=200
lifecycle details status=200 destination_match=true
lifecycle redirect_1 status=302 destination_match=true
lifecycle redirect_2 status=302 destination_match=true
lifecycle stats status=200 day=2026-12-31 pv=2 uv=2
lifecycle disable status=200
lifecycle blocked status=403
lifecycle observe status=200 unchanged_ms=8005 samples=28 max_gap_ms=302
```

## Limits and rollback

The daily counts stayed unchanged during this window. The observation cannot establish that the
queue drained or every event was delivered. The E2E run observed two UV from two redirects by one
client. M3 should investigate concurrent deduplication, including the separate existence check and
insert in [RecordVisit](../../services/link-rpc/internal/logic/analyticsservice/recordvisitlogic.go).
M0-04 owns CI publication and retention. If reporting breaks, retain the failed input, keep the
isolated runner and repair or revert the reporting change before accepting a verification run.
