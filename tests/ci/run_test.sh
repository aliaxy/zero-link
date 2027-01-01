#!/usr/bin/env bash
# Exercise the CI entry points with temporary tool substitutes, no network or Docker.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export RUNNER_TEMP="$tmp" GITHUB_OUTPUT="$tmp/outputs" TMPDIR="$tmp"
export REAL_MAKE REAL_GO
REAL_MAKE=$(command -v make)
REAL_GO=$(command -v go)
mkdir "$tmp/bin"
export PATH="$tmp/bin:$PATH"
cat > "$tmp/bin/go" <<'PROBE'
#!/bin/sh
case "$1" in
    env) if [ "$2" = GOVERSION ]; then echo go1.26.3; else echo /tmp/modules; fi ;;
    mod) exit 0 ;;
    run)
        case "$PROBE" in replay|double) exit 137 ;; esac
        exec "$REAL_GO" "$@" ;;
esac
PROBE
cat > "$tmp/bin/make" <<'PROBE'
#!/bin/sh
set -eu
echo secret-marker >&2
case "$PROBE" in
    lint|buf|session-*) exec "$REAL_MAKE" "$@" ;;
    cleanup|drift) exit 0 ;;
    failure|both) exit 23 ;;
    race|invalid-profile) suite=race ;;
    *) suite=e2e ;;
esac
dir=$ZERO_LINK_TEST_RESULTS/$suite.probe
mkdir "$dir"
printf 'example\n' > "$dir/packages"
echo 0 > "$dir/tee.status"
echo 0 > "$dir/test.status"
echo 0 > "$dir/report.status"
case "$PROBE" in
    replay|double)
        touch "$dir/events.json"
        if [ "$PROBE" = double ]; then exit 23; fi ;;
    empty) touch "$dir/summary.txt" ;;
    malformed)
        echo 'suite=e2e' > "$dir/summary.txt"
        echo '{"Action":"start","Package":"example"}' > "$dir/events.json"
        printf 'secret-marker\nverified=true\nlifecycle observe status=200 \n' > "$dir/evidence.txt" ;;
    report)
        echo 19 > "$dir/report.status"
        echo secret-marker > "$dir/evidence.txt"
        exit 2 ;;
    race|invalid-profile)
        echo '{"Action":"run","Package":"example","Test":"TestCount"}' > "$dir/events.json"
        echo 1 > "$dir/test.status"
        printf 'mode: atomic\ngithub.com/aliaxy/zero-link/services/link-api/link.go:25.13,44.2 13 0\n' > "$dir/coverage.out"
        if [ "$PROBE" = invalid-profile ]; then echo secret-marker >> "$dir/coverage.out"; fi
        exit 2 ;;
esac
PROBE
cat > "$tmp/bin/git" <<'PROBE'
#!/bin/sh
if [ "$1" = diff ] && [ "$PROBE" = drift ]; then exit 1; fi
exit 0
PROBE
cat > "$tmp/bin/rm" <<'PROBE'
#!/bin/sh
case "${PROBE:-}" in
    cleanup|both|session-cleanup|session-both) exit 17 ;;
    *) exec /bin/rm "$@" ;;
esac
PROBE
cat > "$tmp/bin/golangci-lint" <<'PROBE'
#!/bin/sh
if [ "$PROBE" = lint ]; then exit 14; fi
PROBE
printf '#!/bin/sh\nexit 15\n' > "$tmp/bin/buf"
printf '#!/bin/sh\necho 1.2.3\n' > "$tmp/bin/nix"
cat > "$tmp/bin/devenv" <<'PROBE'
#!/bin/sh
if [ "$1" = shell ]; then exit 24; fi
echo 1.2.3
PROBE
cat > "$tmp/bin/pnpm" <<'PROBE'
#!/bin/sh
set -eu
case "$PROBE" in session-*) ;; *) exit 27 ;; esac
case "$*" in
    --version) echo 12.9.0 ;;
    '--dir web/admin store path') echo /tmp/store ;;
    '--dir web/admin install --frozen-lockfile')
        if [ "$PROBE" = session-install ]; then exit 13; fi
        touch "$ZERO_LINK_TEST_RESULTS/installed" ;;
    "--dir web/admin run test:session --reporter=json --outputFile=$ZERO_LINK_TEST_RESULTS/session.json")
        test -f "$ZERO_LINK_TEST_RESULTS/installed"
        echo secret-marker > "$ZERO_LINK_TEST_RESULTS/session.json"
        case "$PROBE" in session-test|session-both) exit 23 ;; esac ;;
    *) exit 26 ;;
esac
PROBE
cat > "$tmp/bin/node" <<'PROBE'
#!/bin/sh
case "$PROBE" in session-*) ;; *) exit 27 ;; esac
if [ "$1" = --version ]; then echo 22.0.0; exit 0; fi
test "$1" = tests/ci/session-report.mjs && test -s "$2" || exit 28
case "$PROBE" in
    session-report|session-both) echo secret-marker; exit 19 ;;
    session-silent) exit 0 ;;
esac
echo verified=true >> "$3"
PROBE
printf '#!/bin/sh\nexit 27\n' > "$tmp/bin/docker"
chmod +x "$tmp/bin/"*

check_failure() {
    local probe=$1 job=$2 expected=$3 status=0 out="$tmp/nested/$1"
    PROBE=$probe bash tests/ci/run.sh "$job" "$out" > "$tmp/log" 2>&1 || status=$?
    if (( status == 0 )) || ! grep -qx "phase=$expected exit=$status" "$out/summary.txt"; then
        echo "unexpected CI outcome for $probe" >&2
        exit 1
    fi
    if grep -q secret-marker "$tmp/log" "$out/summary.txt"; then exit 1; fi
}
check_failure failure e2e test-e2e
grep -qx 'phase=test-e2e exit=23' "$tmp/nested/failure/summary.txt"
check_failure empty e2e verify-report
check_failure malformed e2e verify-report
check_failure replay e2e verify-report
grep -qx 'phase=verify-report exit=137' "$tmp/nested/replay/summary.txt"
check_failure double e2e test-e2e
grep -qx 'replay_exit=137' "$tmp/nested/double/summary.txt"
grep -qx 'phase=test-e2e exit=23' "$tmp/nested/double/summary.txt"
check_failure drift services lock-check
check_failure cleanup services cleanup
grep -qx 'cleanup_exit=17' "$tmp/nested/cleanup/summary.txt"
check_failure both e2e test-e2e
grep -qx 'phase=test-e2e exit=23' "$tmp/nested/both/summary.txt"
check_failure report e2e test-report
grep -qx 'report_exit=19' "$tmp/nested/report/summary.txt"
check_failure race race go-test
grep -qx 'coverage=partial' "$tmp/nested/race/summary.txt"
test -s "$tmp/nested/race/coverage.out"
check_failure invalid-profile race go-test
grep -q '^tests=1 subtests=0' "$tmp/nested/invalid-profile/summary.txt"
test ! -e "$tmp/nested/invalid-profile/coverage.out"
check_failure lint quality go-lint
grep -qx 'command_exit=14' "$tmp/nested/lint/summary.txt"
check_failure buf quality buf-lint
grep -qx 'command_exit=15' "$tmp/nested/buf/summary.txt"

check_failure session-install session web-install-frozen
grep -qx 'install_exit=13' "$tmp/nested/session-install/summary.txt"
check_failure session-test session web-test-session
grep -qx 'test_exit=23' "$tmp/nested/session-test/summary.txt"
check_failure session-report session verify-report
grep -qx 'report_exit=19' "$tmp/nested/session-report/summary.txt"
check_failure session-silent session verify-report
grep -qx 'report_exit=1' "$tmp/nested/session-silent/summary.txt"
check_failure session-cleanup session cleanup
grep -qx 'cleanup_exit=17' "$tmp/nested/session-cleanup/summary.txt"
check_failure session-both session web-test-session
for line in 'phase=web-test-session exit=23' 'report_exit=19' 'cleanup_exit=17'; do
    grep -qx "$line" "$tmp/nested/session-both/summary.txt"
done
PROBE=session-ok bash tests/ci/run.sh session "$tmp/nested/session-ok"
grep -qx 'phase=complete exit=0' "$tmp/nested/session-ok/summary.txt"
test ! -e "$tmp/nested/session-ok/session.json"
PROBE=session-ok bash tests/ci/tools.sh session
grep -qx 'deps=pnpm' "$GITHUB_OUTPUT"
grep -qx 'path=/tmp/store' "$GITHUB_OUTPUT"

bash tests/ci/tools.sh services
grep -qx 'path=/tmp/modules' "$GITHUB_OUTPUT"
rc=0
CHECK=services bash tests/ci/launch.sh || rc=$?
[[ $rc == 24 ]]
grep -qx 'phase=enter-check exit=24' "$tmp/setup-error.txt"
