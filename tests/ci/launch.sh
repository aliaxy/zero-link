#!/usr/bin/env bash
# The second devenv invocation may fail before the job runner can create its own summary.
set -eu
devenv shell -- bash tests/ci/run.sh "$CHECK" "$RUNNER_TEMP/results" > "$RUNNER_TEMP/run.log" 2>&1 || {
    rc=$?
    printf 'phase=enter-check exit=%d\n' "$rc" > "$RUNNER_TEMP/setup-error.txt"
    exit "$rc"
}
