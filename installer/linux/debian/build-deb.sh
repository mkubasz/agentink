#!/usr/bin/env bash
# Defines build_deb for installer/linux/build.sh (sourced, not executed).
# shellcheck disable=SC2154 # the variables come from build.sh, which sources this file
# Expects: tmp name version app out, run from the repository root.
build_deb() {
    local root=$tmp/$name-deb lib deps
    lib=$root/usr/lib/$name
    mkdir -p "$root/DEBIAN" "$lib" "$root/usr/bin" "$root/usr/share/doc/$name"
    install -m 755 "$app/agentink-cli" "$app/agentinkd" "$lib/"
    install -m 644 LICENSE "$root/usr/share/doc/$name/copyright"
    install -m 644 ACKNOWLEDGMENTS.md "$root/usr/share/doc/$name/"
    install -m 755 "$app/agentink" "$lib/"
    ln -s "../lib/$name/agentink" "$root/usr/bin/agentink"
    install -Dm644 "$app/$name.desktop" "$root/usr/share/applications/$name.desktop"
    install -Dm644 "$app/icon.png" "$root/usr/share/icons/hicolor/128x128/apps/$name.png"
    deps=$(cd "$tmp" && dpkg-shlibdeps -O "$lib"/*)
    deps=${deps#shlibs:Depends=}
    # The package was called agentink-desktop, then agentink-tauri: take both over on upgrade.
    cat > "$root/DEBIAN/control" <<EOF
Package: $name
Version: $version
Section: utils
Priority: optional
Architecture: amd64
Maintainer: AgentInk <maintainers@localhost>
Depends: $deps
Description: AgentInk desktop application (Wails) with embedded local hub
EOF
    printf '%s\n' 'Conflicts: agentink-desktop, agentink-tauri' 'Replaces: agentink-desktop, agentink-tauri' >> "$root/DEBIAN/control"
    dpkg-deb --root-owner-group -Zxz -z4 --build "$root" "$out/${name}_${version}_amd64.deb"
}
