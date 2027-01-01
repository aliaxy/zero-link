#!/usr/bin/env bash
# Shared by tools.sh and run.sh. Keep setup, cache and Make selection together.
suite=
case "$1" in
    quality)  deps=go;   suite=unit; target=check ;;
    race)     deps=go;   suite=race; target=test-race ;;
    services) deps=go;               target=build-services ;;
    spa)      deps=pnpm;             target=web-build ;;
    session)  deps=pnpm;             target=web-test-session ;;
    compose)  deps=none;             target=compose-check ;;
    e2e)      deps=go;   suite=e2e;  target=test-e2e ;;
    *) exit 64 ;;
esac
# The callers read these variables after sourcing this file.
# shellcheck disable=SC2034
readonly deps suite target
