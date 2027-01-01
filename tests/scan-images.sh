#!/bin/sh
# Export the final stages without starting services or loading images into the daemon.
set -eu

out=$(mktemp -d)
trap 'rm -rf -- "$out"' EXIT

# Report the failing tool to the CI runner before Make normalizes its status.
phase() {
    if [ -n "${ZERO_LINK_TEST_RESULTS:-}" ] && [ -f tests/ci/phase.sh ]; then
        bash tests/ci/phase.sh "$@"
    else
        shift
        "$@"
    fi
}

scan() {
    echo "Checking $1"
    if ! phase build-services test -f "$out/$1" || ! phase build-services test -x "$out/$1"; then
        echo "Missing executable in runtime image: $1" >&2
        exit 1
    fi
    phase govulncheck govulncheck -mode=binary "$out/$1"
}

phase build-services docker buildx build -f services/link-api/Dockerfile --output "type=local,dest=$out/api" .
scan api/app/link-api
phase build-services docker buildx build -f services/link-rpc/Dockerfile --output "type=local,dest=$out/rpc" .
scan rpc/app/link-rpc
scan rpc/bin/grpc-health-probe
