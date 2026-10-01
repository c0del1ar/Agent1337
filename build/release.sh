#!/usr/bin/env bash
# Release build Agent1337 — obfuscasi garble dengan seed tercatat.
#
# Pola seed: acak per build (anti-diff antar rilis), lalu disimpan ke
# build/bin/<output>.seed sehingga binary rilis bisa dibangun ulang
# persis untuk debugging. Override: GARBLE_SEED=<hex> ./build/release.sh
#
# Flag garble:
#   -literals  enkripsi string literal (symbol, path, pesan internal)
#   -tiny      buang DWARF/panic info (binary lebih kecil, trace minim)
#   -seed=<n>  seed eksplisit — deterministik antar build dengan seed sama
#
# Build tag WebKitGTK (webkit2_41) sudah dari wails.json "build:tags".
# Butuh: wails CLI + garble di PATH (go install mvdan.cc/garble@latest).

set -euo pipefail
cd "$(dirname "$0")/.."

command -v wails >/dev/null 2>&1 || { echo "error: wails CLI not in PATH" >&2; exit 1; }
command -v garble >/dev/null 2>&1 || { echo "error: garble not in PATH (go install mvdan.cc/garble@latest)" >&2; exit 1; }

if [[ -n "${GARBLE_SEED:-}" ]]; then
    SEED="$GARBLE_SEED"
else
    # garble hanya memakai 8 byte pertama seed (16 hex chars).
    SEED="$(head -c 8 /dev/urandom | od -An -tx1 | tr -d ' \n')"
fi

mkdir -p build/bin
echo "[release] garble seed: ${SEED}"

wails build -obfuscated -garbleargs "-literals -tiny -seed=${SEED}" "$@"

printf '%s' "$SEED" > build/bin/agent1337.seed
echo "[release] done: build/bin/agent1337 (seed tersimpan di build/bin/agent1337.seed)"
