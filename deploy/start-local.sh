#!/usr/bin/env bash
set -euo pipefail

if (( EUID == 0 || $# != 0 )); then
    printf 'Run bash deploy/start-local.sh as your normal user.\n' >&2
    exit 2
fi
agentink-service="$HOME/.local/bin/agentink-service"
[[ -x "$agentink-service" ]] || { printf 'Run deploy/bootstrap-user.sh first.\n' >&2; exit 1; }
if systemctl --user is-active --quiet agentink-local.service; then
    printf 'agentink-local.service already running.\n'
    exit 0
fi
listeners="$(ss -H -ltn 'sport = :11975')"
if [[ -n "$listeners" ]]; then
    printf 'Port 11975 is occupied; no service was started.\n' >&2
    exit 1
fi

deploy_dir="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
path_option=()
if [[ -x "$HOME/.local/bin/typst" ]]; then
    path_option+=("--setenv=AGENTINK_TYPST=$HOME/.local/bin/typst")
fi
systemd-run --user --unit=agentink-local --description='AgentInk local hub' \
    --working-directory="$deploy_dir/.." "${path_option[@]}" \
    "$agentink-service" --http-listen 127.0.0.1:11975 --http-allow-any=false \
    --webdav-listen off --obsidian-backup off --rex-bin off \
    --enable-agent-launch=false --steward-offline
