#!/usr/bin/env bash
# Inside the machine, as the probe's account: the toolchain of `just gate` at the
# Mac's versions, then the gate and the Rex rehearsal on a clone of the bundle.
# Arguments: bundle, Go, golangci-lint, Node, Typst and uv versions.
set -euo pipefail
bundle=$1 go=$2 lint=$3 node=$4 typst=$5 uv=$6
export PATH="$HOME/tools/go/bin:$HOME/tools/node/bin:$HOME/tools/bin:$HOME/.local/bin:$PATH"
case $(uname -m) in
  aarch64) a=arm64 ta=aarch64 ;;
  x86_64) a=amd64 ta=x86_64 ;;
  *) echo "vm-gate: unknown processor $(uname -m)" >&2; exit 2 ;;
esac
na=$a; [ "$a" = arm64 ] || na=x64
mkdir -p "$HOME/tools/bin"
cd "$HOME/tools"
# Another version is fetched again. A download that was cut never gets the final name.
fetch() { rm -rf "$1" "$1.part"; mkdir "$1.part"; curl -fsSL "$2" | tar "x$3" -C "$1.part" --strip-components=1; mv "$1.part" "$1"; }
[ "$(go/bin/go env GOVERSION 2>/dev/null)" = "go$go" ] || fetch go "https://go.dev/dl/go$go.linux-$a.tar.gz" z
[ "$(node/bin/node --version 2>/dev/null)" = "v$node" ] || fetch node "https://nodejs.org/dist/v$node/node-v$node-linux-$na.tar.xz" J
bin/golangci-lint version 2>/dev/null | grep -q "version $lint " || curl -fsSL "https://github.com/golangci/golangci-lint/releases/download/v$lint/golangci-lint-$lint-linux-$a.tar.gz" | tar xz -C bin --strip-components=1
[ "$(bin/typst --version 2>/dev/null | cut -d' ' -f2)" = "$typst" ] || curl -fsSL "https://github.com/typst/typst/releases/download/v$typst/typst-$ta-unknown-linux-musl.tar.xz" | tar xJ -C bin --strip-components=1
[ "$(uv --version 2>/dev/null | cut -d" " -f2)" = "$uv" ] || curl -LsSf "https://astral.sh/uv/$uv/install.sh" | sh
command -v just >/dev/null || uv tool install -q rust-just
# OrbStack keeps /tmp in memory, where it counts against the 4 GB; a VPS has it on disk.
export TMPDIR="$HOME/tmp"
mkdir -p "$TMPDIR"
rm -rf "$HOME/agentink"
git clone -q "$bundle" "$HOME/agentink"
cd "$HOME/agentink"
# Each measured gate compiles everything: a warm cache would hide what it needs.
cold() { go clean -cache -testcache; golangci-lint cache clean; }
rc=0
cold
/usr/bin/time -f 'gate: %e s, largest process %M KB' just gate || rc=$?
echo "gate: exit $rc"
if [ "$rc" != 0 ]; then
  rc=0
  cold
  GOFLAGS=-p=2 /usr/bin/time -f 'gate with -p=2: %e s, largest process %M KB' just gate || rc=$?
  echo "gate with -p=2: exit $rc"
fi
rc=0
just smoke-rex-rehearsal || rc=$?
echo "rex rehearsal: exit $rc"
