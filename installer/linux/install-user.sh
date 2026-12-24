#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")"
if [ "$(id -u)" = 0 ]; then
    printf 'Run as a regular user, without sudo.\n' >&2
    exit 1
fi
case "${1:-tauri}" in tauri) name=agentink-tauri ;; *) exit 2 ;; esac
lib=$HOME/.local/lib/$name
bin=$HOME/.local/bin
share=${XDG_DATA_HOME:-$HOME/.local/share}
mkdir -p "$lib" "$bin"
install -m 644 LICENSE ACKNOWLEDGMENTS.md "$lib/"
# Names used before agentinkd and agentink-tauri: drop the leftovers of an older install.
rm -f -- "$lib/agentink-service"
rm -rf -- "$HOME/.local/lib/agentink-desktop"
rm -f -- "$bin/agentink-desktop" "$share/applications/agentink-desktop.desktop" \
    "$share/icons/hicolor/128x128/apps/agentink-desktop.png"
for file in agentink-cli agentinkd agentink-tauri; do
    install -m 755 "$file" "$lib/$file.new"
    mv -f "$lib/$file.new" "$lib/$file"
done
ln -sfn "$lib/agentink-tauri" "$bin/agentink-tauri"
mkdir -p "$share/applications" "$share/icons/hicolor/128x128/apps"
install -m 644 icon.png "$share/icons/hicolor/128x128/apps/agentink-tauri.png"
awk -v path="$lib/agentink-tauri" '/^Exec=/{print "Exec=\"" path "\"";next}1' agentink-tauri.desktop > "$share/applications/agentink-tauri.desktop"
printf 'Installed %s/agentink-tauri\n' "$bin"
