#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
[[ $(uname -sm) == "Linux x86_64" ]] || { printf 'Requires Linux amd64\n' >&2; exit 1; }
art=$PWD/.artifacts
out=$art/packages/linux/ubuntu
src=$PWD/installer/linux
mkdir -p "$out" "$art/install/linux/ubuntu" "$art/release/linux/ubuntu"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
version=${VERSION:-$(tr -d '[:space:]' < VERSION)}
[[ $version =~ ^[0-9]+(\.[0-9]+){2}$ ]] || { printf 'Expected VERSION=x.y.z\n' >&2; exit 1; }
AGENTINK_BUILD_VERSION="$version+$(git describe --always --dirty 2>/dev/null || printf local)"
export AGENTINK_BUILD_VERSION
# Go only (ADR 0056): the hub, the CLI and the Wails shell. CGO is on for DuckDB and GTK.
release=$tmp/release
mkdir "$release"
ldflags="-X main.Version=$AGENTINK_BUILD_VERSION"
CGO_ENABLED=1 go build -trimpath -ldflags "$ldflags" -o "$release/agentinkd" ./cmd/agentinkd
CGO_ENABLED=1 go build -trimpath -ldflags "$ldflags" -o "$release/agentink-cli" ./cmd/agentink-cli
CGO_ENABLED=1 go -C desktop/wails build -trimpath -tags production -ldflags "$ldflags" -o "$release/agentink" ./cmd/agentink

# Pin the Type 2 runtime by asset ID and digest, never trust a moving tag.
digest=617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46
if [[ -n ${APPIMAGE_RUNTIME:-} ]]; then
    cp "$APPIMAGE_RUNTIME" "$tmp/runtime"
else
    curl --proto '=https' -fsSL -H 'Accept: application/octet-stream' \
        https://api.github.com/repos/AppImage/type2-runtime/releases/assets/657374641 -o "$tmp/runtime"
fi
printf '%s  %s\n' "$digest" "$tmp/runtime" | sha256sum -c -

source "$src/debian/build-deb.sh"

mkdir "$tmp/debian"
printf 'Source: agentink\n' > "$tmp/debian/control"
name=agentink
base=$name-$version-linux-amd64
app=$tmp/$name.AppDir
mkdir "$app"
install -m 755 "$release/agentink-cli" "$release/agentinkd" "$release/agentink" "$app/"
install -m 644 LICENSE ACKNOWLEDGMENTS.md "$app/"
install -m 755 "$src/install-user.sh" "$app/"
install -m 644 "$src/icon.png" "$app/icon.png"
cat > "$app/$name.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=AgentInk
Exec=agentink
Icon=$name
Terminal=false
Categories=Development;
EOF
desktop-file-validate "$app/$name.desktop"
strip --strip-unneeded "$app/agentink-cli" "$app/agentinkd"
tar -C "$app" -czf "$out/$base.tar.gz" .
build_deb
install -m 644 "$src/appimage/AppImage.LICENSE" "$app/"
install -m 755 "$src/appimage/AppRun" "$app/"
ln -s icon.png "$app/$name.png"
ln -s icon.png "$app/.DirIcon"
mksquashfs "$app" "$tmp/$name.sqfs" -all-root -noappend -no-progress -quiet -comp zstd
cat "$tmp/runtime" "$tmp/$name.sqfs" > "$out/$base.AppImage"
chmod 755 "$out/$base.AppImage"

cd "$out"
archive=$base.tar.gz
sed -e "s/@FILE@/$archive/g" -e "s/@SHA@/$(sha256sum "$archive" | cut -d' ' -f1)/g" \
    "$src/install.sh" > install.sh
chmod 755 install.sh
sha256sum install.sh "$archive" "$base.AppImage" "${name}_${version}_amd64.deb" > SHA256SUMS

# Mirror the pieces into the per-purpose layout: installer script and plain binaries.
install -m 755 install.sh "$art/install/linux/ubuntu/install.sh"
install -m 755 "$release/agentink-cli" "$release/agentinkd" "$release/agentink" "$art/release/linux/ubuntu/"
