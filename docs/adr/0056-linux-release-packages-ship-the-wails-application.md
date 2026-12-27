---
status: accepted
date: 2026-12-27
---

# 0056 — Linux release packages ship the Wails application

- **Builds on:** [ADR 0055](0055-wails-is-the-default-desktop-application.md), [installers](../architecture/installers.md), [ADR 0046](0046-agentink-web-is-the-kubernetes-web-application.md) · **Decided by:** the owner, 2026-12-27

## Context
ADR 0055 made the Wails shell the default desktop application. The Linux release pipeline (`just packages`,
`just package-arch`, the CI job) still builds and packages the Tauri shell, so the file a user installs is not the
application the owner runs. The Tauri build also pulls a Rust toolchain into the pipeline.

## Decision
1. **The Linux packages contain the Wails application.** `installer/linux/build.sh` builds `agentinkd`,
   `agentink-cli` and the Wails shell with the Go toolchain only (`go build`, CGO on, `-tags production` for the
   shell). The shell is installed as `agentink`; the hub and the CLI sit beside it.
2. **Names drop the edition suffix.** Package and application name `agentink`: `agentink-<v>-linux-amd64.tar.gz`,
   `agentink-<v>-linux-amd64.AppImage`, `agentink_<v>_amd64.deb`, the Arch package `agentink`, the desktop entry
   `agentink.desktop`. The DEB and Arch packages `Conflict` with and `Replace` `agentink-tauri` and
   `agentink-desktop`; `install-user.sh` removes the leftovers of both older installs.
3. **Dependencies change from GTK 3 and WebKitGTK 4.1 to GTK 4 and WebKitGTK 6.0** (Arch: `gtk4`,
   `webkitgtk-6.0`). The DEB computes them with `dpkg-shlibdeps`; the AppImage and the curl archive need the same
   libraries on the host, as before.
4. **The version comes from a `VERSION` file** at the repository root (`x.y.z`; `VERSION=...` in the
   environment still wins). It replaces reading `desktop/tauri/Cargo.toml`, so releasing no longer depends on
   an edition that is built on request. The icon moves to `installer/linux/icon.png`.
5. **CI builds the Linux archive with Go only.** The job installs `libgtk-4-dev` and `libwebkitgtk-6.0-dev` on a
   Debian 13 image (WebKitGTK 6.0 is not in Debian 12) and no longer installs Rust.
6. **`.artifacts/` has two folders:** `.artifacts/bin/<os>/<distro>` holds the plain binaries (`agentink`,
   `agentinkd`, `agentink-cli`; `.exe` and `agentink-tauri` on Windows and macOS) and `.artifacts/release/<os>/<distro>`
   holds what is distributed: packages, `install.sh` or `install-release.sh`, and `SHA256SUMS`. The former
   `packages/` and `install/` folders are gone. The folder set is defined once in `installer/common/layout.sh`
   and read by the `justfile` and every build script; `just artifacts-clean` deletes files and keeps folders.
7. **macOS and Windows are not moved.** The Wails shell exists for Linux only (`main_linux.go`), so
   `release-mac` and `release-windows` keep building the Tauri shell. They are run by name on those systems and
   are not part of any aggregate or automatic build (ADR 0055). A Wails shell for them is a separate decision.

## Consequences
- A release no longer needs Rust, GTK 3 or WebKitGTK 4.1.
- Existing users of the Tauri DEB or Arch package are upgraded in place; a curl or AppImage install is replaced
  by running the new `install.sh`.
- The CI image and the Wails build in packaging are not exercised by the unit tests; `just packages` is the check.
