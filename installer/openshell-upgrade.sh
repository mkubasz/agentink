#!/usr/bin/env bash
# Upgrade the OpenShell CLI to the latest STABLE release (never a prerelease or draft).
# Usage: openshell-upgrade.sh [--check]   check only, change nothing
#        AGENTINK_OPENSHELL_PREFIX=/usr/local openshell-upgrade.sh   install elsewhere (needs write access)
set -euo pipefail
repo=NVIDIA/OpenShell
prefix=${AGENTINK_OPENSHELL_PREFIX:-$HOME/.local}
case "$(uname -sm)" in
    "Linux x86_64") asset=openshell-x86_64-unknown-linux-musl.tar.gz ;;
    "Linux aarch64") asset=openshell-aarch64-unknown-linux-musl.tar.gz ;;
    "Darwin arm64") asset=openshell-aarch64-apple-darwin.tar.gz ;;
    *) printf 'No OpenShell CLI build for %s\n' "$(uname -sm)" >&2; exit 1 ;;
esac
# /releases/latest never returns prereleases or drafts; double-check anyway.
json=$(curl --proto '=https' -fsSL "https://api.github.com/repos/$repo/releases/latest")
tag=$(printf '%s' "$json" | python3 -c 'import json,sys;d=json.load(sys.stdin);assert not d["prerelease"] and not d["draft"],"prerelease";print(d["tag_name"])')
latest=${tag#v}
current=$(command -v openshell >/dev/null && openshell --version | awk '{print $2}' || echo none)
printf 'installed: %s\nlatest stable: %s\n' "$current" "$latest"
[[ ${1:-} == --check ]] && exit 0
[[ $current == "$latest" ]] && { echo "already up to date"; exit 0; }
tmp=$(mktemp -d); trap 'rm -rf -- "$tmp"' EXIT
base=https://github.com/$repo/releases/download/$tag
curl --proto '=https' -fsSL "$base/$asset" -o "$tmp/$asset"
curl --proto '=https' -fsSL "$base/openshell-checksums-sha256.txt" -o "$tmp/sums"
(cd "$tmp" && grep -F " $asset" sums | sha256sum -c -)
tar -xzf "$tmp/$asset" -C "$tmp"
bin=$(find "$tmp" -type f -name openshell | head -1)
[[ -n $bin ]] || { echo "openshell binary not found in archive" >&2; exit 1; }
mkdir -p "$prefix/bin"
install -m 755 "$bin" "$prefix/bin/openshell"
printf 'installed %s -> %s/bin/openshell\n' "$latest" "$prefix"
if [[ $(command -v openshell) != "$prefix/bin/openshell" ]]; then
    printf 'note: %s comes first on PATH and shadows the new binary\n' "$(command -v openshell)"
fi
