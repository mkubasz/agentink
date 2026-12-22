#!/usr/bin/env bash
set -euo pipefail

if (( EUID == 0 || $# != 0 )); then
    printf 'Run bash deploy/install-git-flow.sh as your normal user.\n' >&2
    exit 2
fi

version=1.12.3-3
install_dir="$HOME/.local/lib/git-flow/$version"
binary="$install_dir/git-flow"
link="$HOME/.local/bin/git-flow"
if [[ -e "$link" || -L "$link" ]]; then
    if [[ ! -L "$link" || "$(realpath -m -- "$link")" != "$binary" ]]; then
        printf 'Refusing to replace %s; move it aside first.\n' "$link" >&2
        exit 1
    fi
fi

if [[ ! -x "$binary" ]]; then
    if [[ -e "$install_dir" || -L "$install_dir" ]]; then
        printf 'Incomplete installation at %s; move it aside first.\n' "$install_dir" >&2
        exit 1
    fi
    mkdir -p -- "$HOME/.local/lib/git-flow"
    stage="$(mktemp -d "$HOME/.local/lib/git-flow/.stage.XXXXXX")"
    trap 'rm -r -- "$stage"' EXIT
    (cd -- "$stage" && apt-get download "git-flow=$version")
    packages=("$stage"/git-flow_*.deb)
    if [[ ${#packages[@]} != 1 || ! -f "${packages[0]}" ]]; then
        printf 'Expected exactly one git-flow package.\n' >&2
        exit 1
    fi
    dpkg-deb -x "${packages[0]}" "$stage/package"
    [[ -x "$stage/package/usr/bin/git-flow" ]]
    mv -T -- "$stage/package/usr/bin" "$install_dir"
fi
mkdir -p -- "$HOME/.local/bin"
if [[ ! -L "$link" ]]; then
    ln -s -- "$binary" "$link"
fi
"$link" version
