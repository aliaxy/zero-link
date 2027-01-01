#!/bin/sh
# Exercise the release gate without a daemon or live vulnerability database.
set -eu
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export PATH="$tmp:$PATH" TMPDIR="$tmp" LOG="$tmp/scanned"

cat > "$tmp/docker" <<'EOF'
#!/bin/sh
set -eu
[ "$1 $2" = "buildx build" ]
dest=${6#type=local,dest=}
case "$4" in
    services/link-api/Dockerfile) files=app/link-api ;;
    services/link-rpc/Dockerfile)
        if [ "$FAIL" = build ]; then exit 17; fi
        files="app/link-rpc bin/grpc-health-probe" ;;
    *) exit 2 ;;
esac
mkdir -p "$dest/app" "$dest/bin"
for file in $files; do
    if [ "$FAIL" = "missing:$file" ]; then continue; fi
    touch "$dest/$file"
    if [ "$FAIL" != "nonexec:$file" ]; then chmod +x "$dest/$file"; fi
done
EOF
cat > "$tmp/govulncheck" <<'EOF'
#!/bin/sh
set -eu
[ "$1" = -mode=binary ]
name=${2##*/}
echo "$name" >> "$LOG"
if [ "$FAIL" = "$name" ]; then exit 3; fi
if [ "$FAIL" = scanner ]; then exit 1; fi
EOF
chmod +x "$tmp/docker" "$tmp/govulncheck"

expect() {
    : > "$LOG"
    : > "$tmp/command.status"
    status=0
    ZERO_LINK_TEST_RESULTS="$tmp" FAIL=$1 sh tests/scan-images.sh > "$tmp/output" 2>&1 || status=$?
    if [ "$status" != "$2" ]; then
        echo "Image scan case $1 returned $status, expected $2" >&2
        exit 1
    fi
    if [ -f tests/ci/phase.sh ] && [ -n "${3:-}" ]; then
        grep -qx "$3 $2" "$tmp/command.status"
    fi
    test -z "$(find "$tmp" -mindepth 1 -type d -print)"
}

expect build 17 build-services
expect success 0
printf '%s\n' link-api link-rpc grpc-health-probe | cmp - "$LOG"
expect missing:bin/grpc-health-probe 1 build-services
expect nonexec:app/link-rpc 1 build-services
expect scanner 1 govulncheck
for name in link-api link-rpc grpc-health-probe; do
    expect "$name" 3 govulncheck
done
