#!/usr/bin/env bash
set -euo pipefail

if (( EUID != 0 || $# > 1 )) || [[ $# == 1 && "$1" != --enable-now ]]; then
    printf 'Usage: sudo bash deploy/install-systemd.sh [--enable-now] (build first with just build)\n' >&2
    exit 2
fi
if [[ "${1:-}" == --enable-now ]]; then
    listeners="$(ss -H -ltn 'sport = :11975')"
    if [[ -n "$listeners" ]]; then
        printf 'Port 11975 is occupied; stop the local hub before switching modes.\n' >&2
        exit 1
    fi
fi

deploy_dir="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_dir="$(dirname -- "$deploy_dir")"
for binary in cli/agentink-cli daemon/agentinkd; do
    if [[ ! -f "$repo_dir/.bin/$binary" || ! -x "$repo_dir/.bin/$binary" ]]; then
        printf 'Missing executable .bin/%s; run just build without sudo first.\n' "$binary" >&2
        exit 1
    fi
done

if [[ ! -d /run/systemd/system ]]; then
    printf 'The system instance of systemd is not running.\n' >&2
    exit 1
fi
for unit in agentinkd.service agentink.service; do
    if systemctl is-active --quiet "$unit"; then
        printf 'Stop %s before replacing the binaries.\n' "$unit" >&2
        exit 1
    fi
done

if [[ ! -d /usr/local/bin ]]; then
    install -d -m 0755 /usr/local/bin
fi
install -o root -g root -m 0755 "$repo_dir/.bin/cli/agentink-cli" "$repo_dir/.bin/daemon/agentinkd" /usr/local/bin/
if [[ -e /etc/systemd/system/agentink.service ]]; then
    # Name used before agentinkd.service.
    systemctl disable agentink.service || true
    rm -f -- /etc/systemd/system/agentink.service
fi
install -o root -g root -m 0644 "$deploy_dir/infrastructure/agentinkd.service" /etc/systemd/system/agentinkd.service
systemctl daemon-reload
if [[ "${1:-}" == --enable-now ]]; then
    systemctl enable --now agentinkd.service
else
    printf 'Installed agentinkd.service; start it with systemctl enable --now agentinkd.service.\n'
fi
