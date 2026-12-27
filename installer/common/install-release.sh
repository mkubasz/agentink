#!/usr/bin/env bash
# Install agentink-cli, agentinkd and the desktop application (agentink; agentink-tauri on macOS and Windows) from a release directory into ~/.local/bin.
# Usage: install-release.sh <release-dir>  (mac, windows via Git Bash, or any Linux)
set -euo pipefail
dir=${1:?Usage: install-release.sh <release-dir>}
dest=${AGENTINK_PREFIX:-$HOME/.local}/bin
mkdir -p "$dest"
for f in agentink-cli agentinkd agentink agentink-tauri agentink-cli.exe agentinkd.exe agentink-tauri.exe; do
    [[ -f $dir/$f ]] && install -m 755 "$dir/$f" "$dest/$f" && printf 'installed %s\n' "$dest/$f"
done
