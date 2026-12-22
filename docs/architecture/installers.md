# Installers layout

`installer/` is organised by operating system, then distribution; anything a
second target needs sits in `installer/common/`.

```
installer/
  common/            agentink.env, install-release.sh, openshell-upgrade.sh
  linux/             build.sh, install.sh, install-user.sh, systemd units, agentink-web-cli
    debian/          build-deb.sh (sourced by build.sh), postinst, prerm, postrm
    archlinux/       PKGBUILD, build.sh
    appimage/        AppRun, AppImage.LICENSE
  macos/             README (release binaries only)
  windows/           README (release binaries only)
```

- `linux/build.sh` builds archives, DEBs and AppImages for `amd64` into
  `.artifacts/packages/linux/ubuntu`; `linux/archlinux/build.sh` repackages the
  Tauri archive with `makepkg`.
- `just` is the only entry point (`packages`, `package-arch`, `release-*`,
  `install-release`, `openshell-*`); no script path is documented elsewhere.
- Behaviour and package contents are unchanged by the move (ADR 0023).
