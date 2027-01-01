# ADR 0004 · Verify pull requests and main on GitHub Actions

## Decision

[M0-03](0003-test-execution.md) checks local execution. A shared build would let a failed
frontend install hide backend failures. The [workflow](../../.github/workflows/ci.yml)
runs seven independent jobs on disposable Linux runners, with fail-fast disabled. Pull requests
and pushes to main use the same checks. Keep repository access read-only and disable persisted
checkout credentials. Deployment, benchmarks and branch protection are outside this change.

Use the CLI revision in `devenv.lock` and the [repository shell](https://devenv.sh/integrations/github-actions/).
Pin each action by commit, including the [Nix installer](https://github.com/cachix/install-nix-action).
Fail on lock drift. Cache Go modules and the pnpm store by platform and lock inputs. A cache hit never skips
a check. Record tool versions, setup duration and cache state per job. Compare equivalent jobs
on the same runner image. A dependency cache miss says nothing about upstream Nix binary caches.

## Local commands

| Job                    | Run in `devenv shell`                              |
| ---------------------- | -------------------------------------------------- |
| Quality                | `make check`                                       |
| Race and coverage      | `CGO_ENABLED=1 make test-race`                     |
| Service build          | `make build-services`                              |
| SPA build              | `make web-install-frozen && make web-build`        |
| Compose                | `make compose-check`                               |
| Isolated E2E           | `make test-e2e`                                    |
| Frontend Session Tests | `make web-install-frozen && make web-test-session` |

`make check` includes actionlint, ShellCheck and the negative tests for the CI wrapper.
For a local reproduction of a job, run `bash tests/ci/run.sh e2e .cache/ci-e2e` in devenv.
Choose a new output directory each time. The runner creates missing parent directories.
The runner discards raw command output.
Use the corresponding Make target for interactive troubleshooting.

Quality runs `make vulncheck` after unit tests. The version in the locked nixpkgs checks the Go
module with tests and the `integration,bench` tags and separately checks the health probe.
Any scanner error or reachable finding blocks Quality. Compose also scans all three shipped
Go binaries from the final Docker stages. See the [scan scope](../10-local-development.md#checking-go-vulnerabilities).
Use `make vulncheck` locally for full source scan details. Version probes run only for tools
used by the job, so a pnpm probe cannot prevent the backend build.

## Evidence

The [runner](../../tests/ci/run.sh) keeps command output private. Record the phase and exit
status even on failure. Use a fresh result directory for every invocation. Publish only fixed
diagnostic categories, counters and the validated transcript. Keep named local results and raw
JSON out of CI artifacts. Retain successful summaries for seven days and failure diagnostics and
unit coverage for fourteen days using [artifact retention](https://github.com/actions/upload-artifact#retention-period).
Replay the original Go event stream through `testreport -public` before publishing. A successful
`verified=true` describes the test stream only. The final phase and exit status describe the job.
Keep tool, test, report, replay and cleanup exit codes separate.
[Frontend Session Tests](../12-testing-strategy.md#frontend-session-tests) uses the same
locked pnpm store as SPA build and a separate installation. Under the CI runner Vitest
writes JSON to the private scratch directory. Derive counts from assertion records and
validate the required test identities and concurrency counters before accepting the run.
Publish only the fixed summary fields. Never include assertion text, file names, raw
JSON, traces, screenshots, credentials or private configuration. The runner reports
installation, test, report and cleanup statuses for the phases attempted and removes
scratch files on exit. The first failing command determines the job result.

For Actions without a numeric exit code, record the step name and its outcome.
Preserve the primary error if cleanup also fails. Retain valid partial profiles from failed race tests with `coverage=partial`.
Unit race detection excludes the separately compiled services.
M3 owns race-enabled shutdown tests.

## Verification

Local checks on macOS arm64 at `6c85869` plus the M0-04 working changes passed five jobs.
Quality and race each ran 128 tests and 114 subtests. Unit coverage was 27.5%.
The isolated HTTP run executed 15 tests and 10 subtests with 28 observation samples.
The SPA used a fresh tree of tracked files. Negative tests covered empty reports,
unexpected free text, partial and invalid profiles, missing parent directories, individual
tool failures and simultaneous command and cleanup failures.

**Initial Quality failure.** With the 2026-12-16 database snapshot, govulncheck 1.3.0 reported
41 reachable findings across nine modules and the Go 1.26.3 standard library.
The scanner returned 3 and Make returned 2 after all unit tests passed.

**Local recovery.** With the same database snapshot, govulncheck 1.11.0 reproduced the
same 41 IDs on the old code. After the Go 1.27.5 upgrade and dependency fixes in `d6c8384`,
the module, probe source and all three shipped Go binaries had no findings.
All six local checks passed with both branches combined. The upgrade predates
[Baseline A](../benchmarks/baseline-a.md), so its performance effect was not measured.

A Docker socket failure produced a nonzero exit, zero tests and a fixed diagnostic.
Replaying the summary step with local success and failure reports preserved both outcomes.
The Darwin host could not build the Linux-specific Nix evaluation dependency.

The [main push for `b4688c7`](https://github.com/aliaxy/zero-link/actions/runs/53125554873)
passed all six jobs on the hosted runner, including Linux bootstrap. M0-04 landed by direct
push. The first real PR came in M0-07, with the same workflow. Both the
[PR run](https://github.com/aliaxy/zero-link/actions/runs/53137213267) and the
[push after merge](https://github.com/aliaxy/zero-link/actions/runs/53138147361) passed.
The [verification record](../21-m0-verification.md#hosted-checks) links each job and records
setup times, cache states, test counts, coverage and artifact checks.

## Rollback

Revert a faulty workflow or cache change. Keep local Make targets available and treat CI as
unverified until both triggers pass again.
