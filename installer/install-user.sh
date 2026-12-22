#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")"
if [ "$(id -u)" = 0 ]; then
    printf 'Run as a regular user, without sudo.\n' >&2
    exit 1
fi
case "$1" in web|tauri) name=agentink-$1 ;; *) exit 2 ;; esac
lib=$HOME/.local/lib/$name
bin=$HOME/.local/bin
config=${XDG_CONFIG_HOME:-$HOME/.config}
share=${XDG_DATA_HOME:-$HOME/.local/share}
if [ "$1" = web ]; then
    systemctl --user show --property=Version >/dev/null
    if systemctl is-active --quiet agentink-web.service; then
        printf 'Stop the system agentink-web service first.\n' >&2
        exit 1
    fi
    install -d -m 700 "$config/$name" "${XDG_STATE_HOME:-$HOME/.local/state}/$name"
    mkdir -p "$config/systemd/user"
    if [ ! -e "$config/$name/agentink.env" ]; then
        install -m 600 agentink.env "$config/$name/agentink.env"
    fi
fi
mkdir -p "$lib" "$bin"
install -m 644 LICENSE ACKNOWLEDGMENTS.md "$lib/"
for file in ink inkd; do
    install -m 755 "$file" "$lib/$file.new"
    mv -f "$lib/$file.new" "$lib/$file"
done
if [ "$1" = web ]; then
    install -m 644 agentink-web.user.service "$config/systemd/user/$name.service"
    install -m 755 agentink-web-cli "$bin/agentink-web-cli"
    systemctl --user daemon-reload
    systemctl --user enable "$name.service"
    systemctl --user restart "$name.service"
    i=0
    until "$bin/agentink-web-cli" status >/dev/null 2>&1; do
        i=$((i+1))
        if [ "$i" -ge 20 ]; then
            printf 'Startup failed. See journalctl --user -u agentink-web\n' >&2
            exit 1
        fi
        sleep 1
    done
    "$bin/agentink-web-cli" status
else
    install -m 755 agentink-desktop "$lib/agentink-desktop.new"
    mv -f "$lib/agentink-desktop.new" "$lib/agentink-desktop"
    ln -sfn "$lib/agentink-desktop" "$bin/agentink-desktop"
    mkdir -p "$share/applications" "$share/icons/hicolor/128x128/apps"
    install -m 644 icon.png "$share/icons/hicolor/128x128/apps/agentink-tauri.png"
    awk -v path="$lib/agentink-desktop" '/^Exec=/{print "Exec=\"" path "\"";next}1' agentink-tauri.desktop > "$share/applications/agentink-tauri.desktop"
    printf 'Installed %s/agentink-desktop\n' "$bin"
fi
