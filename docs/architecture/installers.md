# Installers layout

`installer/` is organised by operating system, then distribution; anything a
second target needs sits in `installer/common/`.

```
installer/
  common/            install-release.sh, openshell-upgrade.sh
  linux/             build.sh, install.sh, install-user.sh
    debian/          build-deb.sh (sourced by build.sh)
    archlinux/       PKGBUILD, build.sh
    appimage/        AppRun, AppImage.LICENSE
  macos/             README (release binaries only)
  windows/           README (release binaries only)
```

- `linux/build.sh` builds archives, DEBs and AppImages for `amd64` into
  `.artifacts/release/linux/ubuntu` (the plain binaries go to `.artifacts/bin/linux/ubuntu`); `linux/archlinux/build.sh` repackages the
  archive with `makepkg`.
- `just` is the only entry point (`packages`, `package-arch`, `release-*`,
  `install-release`, `openshell-*`); no script path is documented elsewhere.
- Behaviour and package contents are unchanged by the move (ADR 0023).

## Editions

Only the desktop application is packaged (ADR 0046): the Wails shell `agentink` on Linux (ADR 0056), and the Tauri shell on macOS and Windows, where there is no Wails shell. `agentink-web` is the Kubernetes application and is not
built here; installs of the former local `agentink-web` package are removed with the package manager, and
the DEB and Arch packages `agentink` replace `agentink-tauri` and `agentink-desktop`.
