#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
bin="$HOME/.local/bin"
share="${XDG_DATA_HOME:-$HOME/.local/share}"
mkdir -p "$bin" "$share/applications" "$share/pixmaps"
install -m 755 agent1337 "$bin/"
install -m 644 agent1337.png "$share/pixmaps/"
# The desktop session may not inherit the interactive shell's PATH.
while IFS= read -r line; do
    if [[ $line == Exec=* ]]; then
        printf 'Exec="%s/agent1337"\n' "$bin"
    else
        printf '%s\n' "$line"
    fi
done < agent1337.desktop > "$share/applications/agent1337.desktop"
