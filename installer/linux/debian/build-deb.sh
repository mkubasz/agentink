#!/usr/bin/env bash
# Defines build_deb for installer/linux/build.sh (sourced, not executed).
# shellcheck disable=SC2154 # the variables come from build.sh, which sources this file
# Expects: tmp name edition version app out src common, run from the repository root.
build_deb() {
    local root=$tmp/$name-deb lib deps
    lib=$root/usr/lib/$name
    mkdir -p "$root/DEBIAN" "$lib" "$root/usr/bin" "$root/usr/share/doc/$name"
    install -m 755 "$app/agentink-cli" "$app/agentinkd" "$lib/"
    install -m 644 LICENSE "$root/usr/share/doc/$name/copyright"
    install -m 644 ACKNOWLEDGMENTS.md "$root/usr/share/doc/$name/"
    if [[ $edition == web ]]; then
        install -Dm644 "$src/agentinkd.service" "$root/usr/lib/systemd/system/agentinkd.service"
        install -Dm644 "$common/agentink.env" "$root/etc/$name/agentink.env"
        printf '/etc/%s/agentink.env\n' "$name" > "$root/DEBIAN/conffiles"
        install -m 755 "$src"/debian/{preinst,postinst,prerm,postrm} "$root/DEBIAN/"
        printf '%s\n' '#!/bin/sh' 'exec /usr/lib/agentink-web/agentink-cli --socket /run/agentink-web/agentinkd.sock "$@"' > "$root/usr/bin/agentink-web-cli"
        chmod 755 "$root/usr/bin/agentink-web-cli"
    else
        install -m 755 "$app/agentink-tauri" "$lib/"
        ln -s "../lib/$name/agentink-tauri" "$root/usr/bin/agentink-tauri"
        install -Dm644 "$app/$name.desktop" "$root/usr/share/applications/$name.desktop"
        install -Dm644 "$app/icon.png" "$root/usr/share/icons/hicolor/128x128/apps/$name.png"
    fi
    deps=$(cd "$tmp" && dpkg-shlibdeps -O "$lib"/*)
    deps=${deps#shlibs:Depends=}
    if [[ $edition == web ]]; then deps+=", systemd, init-system-helpers (>= 1.54)"; fi
    # The desktop package was called agentink-desktop before agentink-tauri: take it over on upgrade.
    cat > "$root/DEBIAN/control" <<EOF
Package: $name
Version: $version
Section: utils
Priority: optional
Architecture: amd64
Maintainer: AgentInk <maintainers@localhost>
Depends: $deps
Description: AgentInk $edition edition with embedded local hub
EOF
    if [[ $edition != web ]]; then printf '%s\n' 'Conflicts: agentink-desktop' 'Replaces: agentink-desktop' >> "$root/DEBIAN/control"; fi
    dpkg-deb --root-owner-group -Zxz -z4 --build "$root" "$out/${name}_${version}_amd64.deb"
}
