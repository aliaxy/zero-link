#!/usr/bin/env bash
# Resolve cache paths from the locked shell, not from the runner's preinstalled tools.
set -euo pipefail

version() {
    local name=$1 number
    shift
    number=$("$@" | grep -Eo '[0-9]+\.[0-9]+(\.[0-9]+)?' | sed -n '1p')
    [[ -n $number ]]
    printf '%s=%s\n' "$name" "$number"
}

scanner_version() {
    govulncheck -version | sed -n '/^Scanner:/p'
}

# shellcheck source=tests/ci/jobs.sh
source "$(dirname "$0")/jobs.sh"
exec > "$RUNNER_TEMP/tools.txt"
version nix nix --version
version devenv devenv --version
case "$1" in
    quality)
        version golangci-lint golangci-lint version
        version buf buf --version
        version actionlint actionlint -version
        version shellcheck shellcheck --version
        version govulncheck scanner_version
        ;;
    race) version cc cc --version ;;
    e2e) version docker docker --version ;;
    spa|session)
        version node node --version
        version pnpm pnpm --version
        ;;
    compose)
        version docker docker --version
        version compose docker compose version --short
        ;;
esac
printf 'deps=%s\n' "$deps" >> "$GITHUB_OUTPUT"
case "$deps" in
    go)
        version go go env GOVERSION
        path=$(go env GOMODCACHE)
        ;;
    pnpm) path=$(pnpm --dir web/admin store path) ;;
    none) exit 0 ;;
esac
[[ $path == /* && $path != *$'\n'* ]]
printf 'path=%s\n' "$path" >> "$GITHUB_OUTPUT"
