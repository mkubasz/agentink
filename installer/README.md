# Installers

Packaging is grouped by operating system and distribution. Files that more than
one target uses live in `common/`.

| Path | Purpose | Status |
|------|---------|--------|
| `common/` | `agentink.env` defaults, `install-release.sh` (copies `agentink-cli`, `agentink-service`, `agentink-desktop` into `~/.local/bin`), `openshell-upgrade.sh` | used by every target |
| `linux/` | `build.sh` (curl archives, DEBs, AppImages, `install.sh`), `install-user.sh`, systemd units, `agentink-web-cli` | shared by the Linux distributions |
| `linux/debian/` | `build-deb.sh`, `postinst`, `prerm`, `postrm` | built by `just packages` |
| `linux/archlinux/` | `PKGBUILD`, `build.sh` | built by `just package-arch` |
| `linux/appimage/` | `AppRun`, runtime licence | built by `just packages` |
| `macos/` | native packaging notes | release binaries only, see `macos/README.md` |
| `windows/` | native packaging notes | release binaries only, see `windows/README.md` |

Target architecture is `amd64` today (`linux/build.sh` refuses other hosts).
Distribution output lands in `.artifacts/{packages,install,release}/<os>/<distro>`.
See `docs/architecture/installers.md` and ADR 0023.
