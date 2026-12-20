#!/usr/bin/env bash
# Install ink, inkd and the desktop shell from a release directory into ~/.local/bin.
# Usage: install-release.sh <release-dir>  (mac, windows via Git Bash, or any Linux)
set -euo pipefail
dir=${1:?Usage: install-release.sh <release-dir>}
dest=${AGENTINK_PREFIX:-$HOME/.local}/bin
mkdir -p "$dest"
for f in ink inkd agentink-desktop ink.exe inkd.exe agentink-desktop.exe; do
    [[ -f $dir/$f ]] && install -m 755 "$dir/$f" "$dest/$f" && printf 'installed %s\n' "$dest/$f"
done
