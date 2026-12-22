#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
[[ $(uname -sm) == "Linux x86_64" ]] || { printf 'Requires Linux amd64\n' >&2; exit 1; }
art=$PWD/.artifacts
out=$art/packages/linux/ubuntu
src=$PWD/installer/linux
common=$PWD/installer/common
mkdir -p "$out" "$art/install/linux/ubuntu" "$art/release/linux/ubuntu"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
version=${VERSION:-$(awk -F'"' '/^version = / {print $2;exit}' ui/tauri/Cargo.toml)}
[[ $version =~ ^[0-9]+(\.[0-9]+){2}$ ]] || { printf 'Expected VERSION=x.y.z\n' >&2; exit 1; }
AGENTINK_BUILD_VERSION="$version+$(git describe --always --dirty 2>/dev/null || printf local)"
export AGENTINK_BUILD_VERSION
export CARGO_TARGET_DIR="$PWD/ui/tauri/target"
cargo build --locked --release --features custom-protocol --manifest-path ui/tauri/Cargo.toml
release=$CARGO_TARGET_DIR/release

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
for edition in web tauri; do
    name=agentink-$edition
    base=$name-$version-linux-amd64
    app=$tmp/$name.AppDir
    mkdir "$app"
    install -m 755 "$release/agentink-cli" "$release/agentink-service" "$app/"
    install -m 644 LICENSE ACKNOWLEDGMENTS.md "$app/"
    install -m 755 "$src/install-user.sh" "$app/"
    install -m 644 ui/tauri/icons/icon.png "$app/icon.png"
    if [[ $edition == web ]]; then
        install -m 644 "$common/agentink.env" "$src/agentinkd.user.service" "$app/"
        install -m 755 "$src/agentink-web-cli" "$app/"
        title='AgentInk Web Service Installer'
        command=AppRun
        terminal=true
    else
        install -m 755 "$release/agentink-desktop" "$app/"
        title=AgentInk
        command=agentink-desktop
        terminal=false
    fi
    cat > "$app/$name.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=$title
Exec=$command
Icon=$name
Terminal=$terminal
Categories=Development;
EOF
    desktop-file-validate "$app/$name.desktop"
    strip --strip-unneeded "$app/agentink-cli" "$app/agentink-service"
    tar -C "$app" -czf "$out/$base.tar.gz" .
    build_deb
    install -m 644 "$src/appimage/AppImage.LICENSE" "$app/"
    install -m 755 "$src/appimage/AppRun" "$app/"
    ln -s icon.png "$app/$name.png"
    ln -s icon.png "$app/.DirIcon"
    mksquashfs "$app" "$tmp/$name.sqfs" -all-root -noappend -no-progress -quiet -comp zstd
    cat "$tmp/runtime" "$tmp/$name.sqfs" > "$out/$base.AppImage"
    chmod 755 "$out/$base.AppImage"
done

cd "$out"
web=agentink-web-$version-linux-amd64.tar.gz
tauri=agentink-tauri-$version-linux-amd64.tar.gz
sed -e "s/@WEB_FILE@/$web/g" -e "s/@TAURI_FILE@/$tauri/g" \
    -e "s/@WEB_SHA@/$(sha256sum "$web" | cut -d' ' -f1)/g" \
    -e "s/@TAURI_SHA@/$(sha256sum "$tauri" | cut -d' ' -f1)/g" \
    "$src/install.sh" > install.sh
chmod 755 install.sh
sha256sum install.sh "$web" "$tauri" "${web%.tar.gz}.AppImage" "${tauri%.tar.gz}.AppImage" \
    agentink-{web,tauri}_"${version}"_amd64.deb > SHA256SUMS

# Mirror the pieces into the per-purpose layout: installer script and plain binaries.
install -m 755 install.sh "$art/install/linux/ubuntu/install.sh"
install -m 755 "$release/agentink-cli" "$release/agentink-service" "$release/agentink-desktop" "$art/release/linux/ubuntu/"
