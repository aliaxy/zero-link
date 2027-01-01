#!/usr/bin/env bash
# Make normalizes failures to exit 2. Save the tool's status before that happens.
set -eu
phase=$1
shift
"$@" || {
    rc=$?
    printf '%s %d\n' "$phase" "$rc" > "$ZERO_LINK_TEST_RESULTS/command.status"
    exit "$rc"
}
