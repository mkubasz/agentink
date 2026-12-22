#!/usr/bin/env bash
set -euo pipefail

if (( $# != 0 || EUID == 0 )); then
    printf 'Run bash deploy/bootstrap-user.sh as your normal user.\n' >&2
    exit 2
fi
command -v mise >/dev/null || { printf 'Install mise first.\n' >&2; exit 1; }

deploy_dir="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd -- "$deploy_dir/.."
for binary in agentink-cli agentink-service; do
    target="$HOME/.local/bin/$binary"
    if [[ -e "$target" || -L "$target" ]]; then
        if [[ ! -L "$target" || "$(realpath -m -- "$target")" != "$PWD/bin/$binary" ]]; then
            printf 'Refusing to replace %s; move it aside first.\n' "$target" >&2
            exit 1
        fi
    fi
done

mise install
mise exec -- just go-tools
mise exec -- just install
bash "$deploy_dir/install-typst.sh"
