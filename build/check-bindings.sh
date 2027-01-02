#!/usr/bin/env bash
# Generate into a fresh directory so removed methods and stale files are visible.
set -euo pipefail
cd "$(dirname "$0")/.."
test "$(wails3 version 2>&1)" = v3.2.0
mkdir -p frontend/dist
test -s frontend/dist/index.html || echo '<!doctype html>' > frontend/dist/index.html
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
wails3 generate bindings -ts -i -d "$tmp/bindings" -f "-tags production${1:+,$1}"
diff -ru frontend/bindings "$tmp/bindings"
