# AgentInk Desktop: requirements, installation and paths

`develop` · `1a551b6` · 23 December 2026

Choose **`agentink`** (the Wails shell, ADR 0055 and 0056) for the desktop application on Linux; macOS and Windows build the Tauri shell `agentink-tauri`, because the Wails shell is Linux-only. `agentink-web` is the Kubernetes web application, not a prerequisite and not installed on a workstation. The desktop window starts its own local `agentinkd` and loads the built-in panel in the system WebView. Keep `agentink` (or `agentink-tauri`), `agentinkd` and `agentink-cli` together, from the same release and architecture. Windows names end in `.exe`.

## Installing a release

| Platform | Runtime requirements | Distribution and limits |
|---|---|---|
| Ubuntu / Debian | Graphical session, GTK 4, WebKitGTK 6.0 (`libwebkitgtk-6.0-4`). GTK package names vary by release. | Linux x86-64 only. Use `sudo apt install ./agentink_<version>_amd64.deb` with the actual downloaded filename. APT resolves the package's generated dependencies. A user archive and AppImage are alternatives. |
| Arch Linux | `gtk4`, `webkitgtk-6.0` | Install the local package with `sudo pacman -U ./<package>.pkg.tar.zst`. It repackages the Linux amd64 archive. |
| macOS | Graphical login and system WKWebView. Use matching Intel or Apple Silicon binaries. | Native release binaries only. No signed `.app` or `.dmg` installer. |
| Windows | WebView2 Runtime and matching native libraries | Build target only. The hub still needs Windows IPC support. Do not treat the `.exe` files as a working desktop release. No signed MSI or NSIS installer. |

For the Linux user installer, use the generated `install.sh` with `agentink` and the trusted release base URL, not the source template. It needs a POSIX shell, `curl`, SHA-256 verification, `tar`, gzip and standard Unix utilities. For AppImage, mark the file executable and launch it in a desktop session. The host still needs the GUI libraries; if mounting fails, check FUSE support or use the DEB.

The application needs a writable private data directory, local loopback HTTP and a Unix socket on Linux/macOS. It requests `127.0.0.1:0` (an OS-assigned port), not a fixed port or inbound firewall rule. The repository specifies no verified minimum RAM, storage, GPU, CPU speed or OS release. Allow space for project data and the local index in addition to the binaries.

## Installed files

| Installation | Paths |
|---|---|
| Linux user archive | `~/.local/lib/agentink/` contains the three binaries. `~/.local/bin/agentink` links to the launcher. |
| Linux system package | `/usr/lib/agentink/` contains the binaries; `/usr/bin/agentink` is the launcher link. DEB documentation: `/usr/share/doc/agentink/`. Arch license: `/usr/share/licenses/agentink/`. |
| Linux menu integration | `applications/agentink.desktop` and `icons/hicolor/128x128/apps/agentink.png` under `$XDG_DATA_HOME` (default `~/.local/share`) for user installs or `/usr/share` for system packages. |
| AppImage | The downloaded executable stays where you put it. Its temporary mount is not the persistent data directory. |
| `just install-release` | Copies the three release binaries directly into `${AGENTINK_PREFIX:-$HOME/.local}/bin` (Git Bash paths on Windows). Unlike the Linux user archive, this does not create menu entries. Add that directory to `PATH` for terminal use. |

## Persistent data and diagnostics

The profile of the Wails shell is `com.aispiritlabs.agentink.wails` (the Tauri shell on macOS and Windows uses `com.aispiritlabs.agentink`). The shell sets the child process's `HOME` and working directory to the following **hub root**, not the user's normal home:

| Platform | Hub root |
|---|---|
| Linux | `${XDG_DATA_HOME:-$HOME/.local/share}/com.aispiritlabs.agentink/hub/` |
| macOS | `~/Library/Application Support/com.aispiritlabs.agentink/hub/` |
| Windows | `%APPDATA%\com.aispiritlabs.agentink\hub\` (expected Tauri location, not a verified installation) |

Relative to that root, `data/` holds persistent hub state, `data/inkd.lock` protects it against concurrent writers and `hub.sock` is the local control socket. Unix hub directories use mode `0700`. To check a running desktop hub, use `agentink-cli --socket "<hub-root>/hub.sock" status`, substituting the absolute path. Stop the application before backing up `data/`. Do not copy a live socket or point a second service at the same directory.

`--preview` uses a system temporary directory named `agentink-preview-*`, removed on normal exit. To check persistence, launch **without** `--preview`, close the window and reopen it. Switching from Web to Desktop does not migrate data.

## Building from source

Run `just` from the repository root. The project pins Go **1.27.5** and `just` **1.60.0** in [`mise.toml`](../../mise.toml). Install Git and a target-compatible C/C++ toolchain; the Linux release needs no Rust. macOS and Windows also need stable Rust with Cargo, and the [Tauri build script](../../desktop/tauri/build.rs) sets `CGO_ENABLED=1` for the Go binaries (DuckDB). First builds need network access or populated dependency caches.

| Host | Additional build and packaging dependencies | Commands and output |
|---|---|---|
| Linux | Debian-family baseline: `build-essential`, `pkg-config`, `libgtk-4-dev`, `libwebkitgtk-6.0-dev`, `libssl-dev`. Packaging: Bash, `curl`, `coreutils`, `tar`, `gzip`, `dpkg-dev`, `desktop-file-utils`, `binutils`, `squashfs-tools`. Arch: `base-devel` including `makepkg`. | `just packages` → `.artifacts/release/linux/ubuntu/` (packages and `install.sh`; the plain binaries go to `.artifacts/bin/linux/ubuntu/`). `just package-arch` requires exactly one `agentink` archive there → `.artifacts/release/linux/archlinux/`; its plain binaries are mirrored under `.artifacts/bin/linux/archlinux/`. |
| macOS | Xcode Command Line Tools (Clang and SDK); native Go and Rust toolchains. | `just release-mac` → `.artifacts/bin/mac/` (binaries) and `.artifacts/release/mac/` (installer script) |
| Windows | Git Bash, Rust MSVC target, Visual Studio C++ Build Tools and Windows SDK, Go-compatible CGO compiler such as MinGW-w64, WebView2. | `just release-windows` → `.artifacts/bin/windows/` and `.artifacts/release/windows/`. IPC limitation still applies. |

`just wails-build` builds the default desktop application and `just wails-preview` runs a disposable session; `just tauri-build` and `just tauri-preview` do the same for Tauri, on request. `just install-release` installs an already built native release. Linux packaging requires an x86-64 Linux host even though [sidecar staging](../../desktop/tauri/src/sidecar.rs) recognizes both `x86_64` and `aarch64` for Linux GNU, Apple Darwin and Windows MSVC. For offline AppImage packaging, `APPIMAGE_RUNTIME` can point to the pinned Type 2 runtime; the build verifies its digest.

### Repository map

- [`desktop/tauri/`](../../desktop/tauri/): `Cargo.toml`, `Cargo.lock`, `tauri.conf.json`, `icons/icon.png`, `src/main.rs` (startup), `src/sidecar.rs` (targets), `build.rs` (Go staging). Generated files: `binaries/<name>-<target-triple>[.exe]`, `target/debug/`, `target/release/`.
- [`cmd/agentinkd/`](../../cmd/agentinkd/), [`cmd/agentink-cli/`](../../cmd/agentink-cli/), [`internal/web/assets/`](../../internal/web/assets/): hub, CLI and embedded panel. Go dependencies: `go.mod` and `go.sum`. `.bin/` is local build output, not the installed desktop profile.
- [`installer/linux/`](../../installer/linux/): `build.sh`, `install.sh`, `install-user.sh`, `debian/build-deb.sh`, `archlinux/PKGBUILD`, `archlinux/build.sh`, `appimage/AppRun`. Shared copy helper: [`installer/common/install-release.sh`](../../installer/common/install-release.sh). Native packaging notes: [macOS](../../installer/macos/README.md), [Windows](../../installer/windows/README.md). Build entry points: [`justfile`](../../justfile).

**Not required for the standard desktop window:** a separate systemd service, external database, Node.js, Python, Docker, OpenShell or a model provider. The [desktop launcher](../../desktop/tauri/src/main.rs) disables WebDAV, Obsidian backup, Rex, rendering and agent launching, and starts Steward offline. Installing extra tools alone does not enable those features. Tauri and GPUI are alternatives built on request, not dependencies of the Wails application; Wails uses GTK 4 and WebKitGTK 6.
