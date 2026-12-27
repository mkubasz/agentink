# Installers

Packaging is grouped by operating system and distribution. Files that more than
one target uses live in `common/`.

| Path | Purpose | Status |
|------|---------|--------|
| `common/` | `install-release.sh` (copies `agentink-cli`, `agentinkd` and `agentink` (`agentink-tauri` on macOS and Windows) into `~/.local/bin`), `openshell-upgrade.sh` | used by every target |
| `linux/` | `build.sh` (curl archive, DEB, AppImage and `install.sh` of the Wails application, ADR 0056), `install-user.sh`, `icon.png` | shared by the Linux distributions |
| `linux/debian/` | `build-deb.sh` | built by `just packages` |
| `linux/archlinux/` | `PKGBUILD`, `build.sh` | built by `just package-arch` |
| `linux/appimage/` | `AppRun`, runtime licence | built by `just packages` |
| `macos/` | native packaging notes | release binaries only, see `macos/README.md` |
| `windows/` | native packaging notes | release binaries only, see `windows/README.md` |

Target architecture is `amd64` today (`linux/build.sh` refuses other hosts).
Distribution output lands in `.artifacts/`, with this fixed set of folders (ADR 0056):

```text
.artifacts/
├── bin/                  plain binaries: agentink, agentinkd, agentink-cli (.exe on Windows)
│   ├── linux/ubuntu/
│   ├── linux/archlinux/
│   ├── mac/
│   └── windows/
└── release/              what is distributed: packages, install.sh, SHA256SUMS
    ├── linux/ubuntu/
    ├── linux/archlinux/
    ├── mac/
    └── windows/
```

The layout is defined once in `common/layout.sh` (`ART_DIR`, `ART_BIN`, `ART_RELEASE`, `ART_PLATFORMS`, `art_dirs`, `art_clean`). `linux/build.sh`, `linux/archlinux/build.sh` and the `justfile` all read it, so never spell an `.artifacts` path by hand. `just artifacts-dirs` creates the folders; `just artifacts-clean` deletes the files and keeps the folders.
See `docs/architecture/installers.md` and ADR 0023.
