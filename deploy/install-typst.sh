#!/usr/bin/env bash
set -euo pipefail

if (( EUID == 0 || $# > 1 )) || [[ $# == 1 && "$1" != --system ]]; then
    printf 'Usage: bash deploy/install-typst.sh [--system] (run as your normal user).\n' >&2
    exit 2
fi
command -v mise >/dev/null || { printf 'Install mise first.\n' >&2; exit 1; }

tool=typst@0.15.1
mise install "$tool"
typst_bin="$(mise exec "$tool" -- which typst)"
[[ -x "$typst_bin" ]]
user_bin="$HOME/.local/bin/typst"
mkdir -p -- "$HOME/.local/bin"
if [[ ! -e "$user_bin" && ! -L "$user_bin" ]]; then
    ln -s -- "$typst_bin" "$user_bin"
elif [[ ! -L "$user_bin" || "$(readlink -f -- "$user_bin")" != "$(readlink -f -- "$typst_bin")" ]]; then
    printf 'Keeping existing %s; not replacing it.\n' "$user_bin" >&2
fi

if [[ "${1:-}" == --system ]]; then
    system_bin=/usr/local/bin/typst
    if [[ -e "$system_bin" || -L "$system_bin" ]]; then
        if [[ -L "$system_bin" ]] || ! cmp -s -- "$typst_bin" "$system_bin"; then
            printf 'Refusing to replace %s; move it aside first.\n' "$system_bin" >&2
            exit 1
        fi
    else
        sudo install -o root -g root -m 0755 -- "$typst_bin" "$system_bin"
    fi
    "$system_bin" --version
else
    "$typst_bin" --version
fi
