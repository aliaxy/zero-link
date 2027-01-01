#!/usr/bin/env bash
# Run inside devenv. Only the summary and checked coverage profile may be published.
set -euo pipefail
umask 077
job=$1
out=$2
mkdir -p "$(dirname "$out")"
mkdir "$out"
export CI=true
export ZERO_LINK_TEST_RESULTS
ZERO_LINK_TEST_RESULTS=$(mktemp -d)
summary="$out/summary.txt"
phase=prepare
rc=0

finish() {
    local status=$? cleanup=0
    trap - EXIT
    if (( rc != 0 )); then status=$rc; fi
    rm -rf -- "$ZERO_LINK_TEST_RESULTS" || cleanup=$?
    if (( cleanup != 0 && status == 0 )); then
        phase=cleanup
        status=$cleanup
    fi
    printf 'cleanup_exit=%d\nphase=%s exit=%d\n' "$cleanup" "$phase" "$status" >> "$summary" || exit 1
    exit "$status"
}
trap finish EXIT

# shellcheck source=tests/ci/jobs.sh
source "$(dirname "$0")/jobs.sh"
if [[ $suite == race ]]; then export CGO_ENABLED=1; fi
printf 'check=%s\n' "$job" > "$summary"
exec >/dev/null 2>&1

# Recover the specific tool failure behind Make's generic status.
make_phase() {
    local name code
    phase=$1
    make "$1" || rc=$?
    if (( rc != 0 )) && [[ -s $ZERO_LINK_TEST_RESULTS/command.status ]]; then
        read -r name code < "$ZERO_LINK_TEST_RESULTS/command.status"
        case "$name" in
            go-lint|go-lint-tagged|buf-lint|actionlint|shellcheck|runner-tests|govulncheck|\
            build-services|infra-config|compose-config|web-install-frozen|web-build|web-test-session)
                if [[ $code =~ ^[1-9][0-9]{0,2}$ ]] && (( code <= 255 )); then
                    if [[ $job == session && $name == "$phase" ]]; then rc=$code; fi
                    phase=$name
                    printf 'command_exit=%s\n' "$code" >> "$summary"
                fi ;;
        esac
    fi
}

case "$deps" in
    go)
        phase=go-mod-download
        go mod download
        phase=go-mod-verify
        go mod verify
        ;;
    pnpm)
        make_phase web-install-frozen
        if [[ $job == session ]]; then printf 'install_exit=%d\n' "$rc" >> "$summary"; fi
        if (( rc )); then exit "$rc"; fi
        ;;
esac
if [[ -n ${SETUP_STARTED:-} ]]; then
    printf 'setup_seconds=%d\n' "$(( $(date +%s) - SETUP_STARTED ))" >> "$summary"
fi
make_phase "$target"

if [[ $job == session ]]; then
    printf 'test_exit=%d\n' "$rc" >> "$summary"
    if (( rc == 0 )); then phase=verify-report; fi
    report=0
    # Keep stdout and stderr private even if the reporting process fails.
    node tests/ci/session-report.mjs "$ZERO_LINK_TEST_RESULTS/session.json" "$summary" || report=$?
    if (( report == 0 )) && ! grep -qx 'verified=true' "$summary"; then report=1; fi
    printf 'report_exit=%d\n' "$report" >> "$summary"
    if (( rc )); then exit "$rc"; fi
    if (( report )); then exit "$report"; fi
fi

# Only retain module-relative source locations and numeric counters. A failed
# run can still provide useful partial coverage, but never report it as complete.
coverage() {
    awk 'NR == 1 { if ($0 != "mode: atomic") exit 1; next }
         !/^github\.com\/aliaxy\/zero-link\/([a-zA-Z0-9_-]+\/)*[a-zA-Z0-9_-]+(\.pb)?\.go:[0-9]+\.[0-9]+,[0-9]+\.[0-9]+ [0-9]+ [0-9]+$/ { exit 1 }
         END { if (NR < 2) exit 1 }' "$dir/coverage.out"
    cp "$dir/coverage.out" "$out/coverage.tmp"
    mv "$out/coverage.tmp" "$out/coverage.out"
    if (( rc )); then
        echo 'coverage=partial' >> "$summary"
        return
    fi
    local total
    total=$(awk '$1 == "total:" && $2 == "(statements)" {print $3}' "$dir/coverage.txt")
    [[ $total =~ ^[0-9]+([.][0-9]+)?%$ ]]
    printf 'unit_coverage=%s\n' "$total" >> "$summary"
}

if [[ -n $suite ]]; then
    shopt -s nullglob
    runs=("$ZERO_LINK_TEST_RESULTS/$suite".*)
    if (( rc == 0 )); then phase=verify-report; fi
    [[ ${#runs[@]} == 1 ]]
    dir=${runs[0]}
    # Use the same priority as verify.sh. Do not overwrite a later tool failure.
    for key in list test tee report cover; do
        if [[ -s $dir/$key.status ]]; then
            code=$(<"$dir/$key.status")
            [[ $code =~ ^[0-9]{1,3}$ ]]
            printf '%s_exit=%s\n' "$key" "$code" >> "$summary"
            if [[ $code != 0 && $phase == "$target" ]]; then
                case "$key" in
                    report) phase=test-report ;;
                    tee) phase=record-events ;;
                    *) phase=go-$key ;;
                esac
            fi
        fi
    done
    # Recheck the original stream. Never concatenate a pre-rendered report.
    # Keep failed test counts, then collect any available partial coverage.
    replay=0
    GOFLAGS=-tags= GOCACHE="$PWD/.cache/go-build" go run ./tests/testreport -public \
        -suite "$suite" -packages "$dir/packages" < "$dir/events.json" >> "$summary" || replay=$?
    printf 'replay_exit=%d\n' "$replay" >> "$summary"
    if [[ $job == race && -s $dir/coverage.out ]]; then
        if (( rc == 0 )); then phase=coverage; fi
        coverage
    fi
    if (( rc )); then exit "$rc"; fi
    phase=verify-report
    if (( replay )); then exit "$replay"; fi
    [[ -s $dir/summary.txt ]]
    grep -qx 'verified=true' "$summary"
    if [[ $job == race ]]; then [[ -s $out/coverage.out ]]; fi
fi
if (( rc )); then exit "$rc"; fi
phase=lock-check
git diff --exit-code HEAD -- devenv.lock go.mod go.sum web/admin/pnpm-lock.yaml
phase=complete
