#!/bin/sh
# Keep raw events private. Only summary.txt is suitable for sharing.
set -eu
umask 077
suite=$1
shift
go=${GO:-go}
# A nonempty value also overrides defaults persisted with go env -w.
# Only the Make target selects tags. Never inherit -run or -skip filters.
export GOFLAGS=-tags=
root=${ZERO_LINK_TEST_RESULTS:-.cache/test-results}
unset ZERO_LINK_TEST_RESULTS
mkdir -p "$root"
dir=$(mktemp -d "$root/$suite.XXXXXXXX")
revision=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)
if [ -n "$(git status --porcelain 2>/dev/null)" ]; then revision="$revision-dirty"; fi
printf 'Verifying %s at %s in %s\n' "$suite" "$revision" "$dir"

# Use the same package selection and build flags for discovery and execution.
"$go" list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' "$@" > "$dir/packages" || {
    rc=$?; echo "$rc" > "$dir/list.status"; exit "$rc"
}
if [ "$suite" = bench-quota ]; then
    set -- -run '^TestRedirectQuota$' "$@"
fi
if [ "$suite" = race ]; then
    set -- "-coverprofile=$dir/coverage.out" "$@"
fi
# Keep all three exit codes without relying on a shell-specific pipefail option.
report_status=0
{
    rc=0
    "$go" test -count=1 -json -timeout "${TEST_TIMEOUT:-20m}" "$@" || rc=$?
    echo "$rc" > "$dir/test.status"
} | {
    rc=0
    tee "$dir/events.json" || rc=$?
    echo "$rc" > "$dir/tee.status"
} | {
    rc=0
    "$go" run ./tests/testreport -suite "$suite" -packages "$dir/packages" > "$dir/results" || rc=$?
    # Keep tee and Go alive even if the checker cannot start.
    cat >/dev/null
    exit "$rc"
} || report_status=$?
echo "$report_status" > "$dir/report.status"
test_status=$(cat "$dir/test.status")
tee_status=$(cat "$dir/tee.status")
if [ "$test_status" -ne 0 ] || [ "$report_status" -ne 0 ] || [ "$tee_status" -ne 0 ]; then
    echo "Failed $suite (go test=$test_status, report=$report_status, tee=$tee_status). Inspect $dir/events.json locally." >&2
    if [ "$test_status" -ne 0 ]; then exit "$test_status"; fi
    if [ "$tee_status" -ne 0 ]; then exit "$tee_status"; fi
    exit "$report_status"
fi
{
    printf 'suite=%s revision=%s\n' "$suite" "$revision"
    cat "$dir/results"
} > "$dir/summary.txt"
if [ "$suite" = race ]; then
    "$go" tool cover -func="$dir/coverage.out" > "$dir/coverage.txt" || {
        rc=$?; echo "$rc" > "$dir/cover.status"; exit "$rc"
    }
    tail -n 1 "$dir/coverage.txt"
fi
grep -E '^(lifecycle |packages=)' "$dir/summary.txt"
echo "Named results: $dir/summary.txt"
