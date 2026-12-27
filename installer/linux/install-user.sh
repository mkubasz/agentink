#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")"
if [ "$(id -u)" = 0 ]; then
    printf 'Run as a regular user, without sudo.\n' >&2
    exit 1
fi
case "${1:-agentink}" in agentink) name=agentink ;; *) exit 2 ;; esac
lib=$HOME/.local/lib/$name
bin=$HOME/.local/bin
share=${XDG_DATA_HOME:-$HOME/.local/share}
mkdir -p "$lib" "$bin"
install -m 644 LICENSE ACKNOWLEDGMENTS.md "$lib/"
# Names used before agentink: drop the leftovers of the agentink-desktop and agentink-tauri installs.
rm -f -- "$lib/agentink-service"
for old in agentink-desktop agentink-tauri; do
    rm -rf -- "$HOME/.local/lib/$old"
    rm -f -- "$bin/$old" "$share/applications/$old.desktop" "$share/icons/hicolor/128x128/apps/$old.png"
done
for file in agentink-cli agentinkd agentink; do
    install -m 755 "$file" "$lib/$file.new"
    mv -f "$lib/$file.new" "$lib/$file"
done
ln -sfn "$lib/agentink" "$bin/agentink"
mkdir -p "$share/applications" "$share/icons/hicolor/128x128/apps"
install -m 644 icon.png "$share/icons/hicolor/128x128/apps/agentink.png"
awk -v path="$lib/agentink" '/^Exec=/{print "Exec=\"" path "\"";next}1' agentink.desktop > "$share/applications/agentink.desktop"
printf 'Installed %s/agentink\n' "$bin"
