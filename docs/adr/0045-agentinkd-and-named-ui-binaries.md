---
status: proposed
date: 2026-12-23
---

# 0045 — Name the hub `agentinkd` and the UI editions `agentink-tauri`, `agentink-wails`, `agentink-gpui`, `agentink-web`

> **Amended by [ADR 0055](0055-wails-is-the-default-desktop-application.md):** the Wails build is the default desktop application and its file is named `agentink`; the build folders are `.bin/daemon`, `.bin/cli` and `.bin/desktop`.

## Context
ADR 0044 named the hub daemon `agentink-service` and the client `agentink-cli`. The hub is already
registered with systemd as `agentinkd.service` (units, installers), so one process has two names. The three
desktop shells have uneven names: the Tauri executable is `agentink-desktop` (while its packages, tarballs
and menu entries are `agentink-tauri`), and the Wails and GPUI shells are `agentink-wails` and
`agentink-gpui`. "Desktop" says nothing about which shell it is and clashes with the word for any shell.
The owner wants the daemon short and consistent with the unit name, and each UI named for its toolkit.

## Decision
- The hub daemon `agentink-service` becomes **`agentinkd`**; its `main` package moves to
  `cmd/agentinkd` (ADR 0002) and the build output is `.bin/agentinkd` (`agentinkd.exe` on Windows).
- **`agentink-cli` stays** the command-line client.
- The UI shells are **`agentink-tauri`** (the Tauri executable, formerly `agentink-desktop`),
  **`agentink-wails`** and **`agentink-gpui`**. Package, tarball, menu entry, icon and executable of the
  Tauri shell now share one name.
- **`agentink-web`** is the fourth edition, the web application for Kubernetes with a WebGPU browser as
  client (ADR 0046, which also drops the former local web package). It has no executable of its own:
  `agentinkd` serves the panel. All four editions talk to the same `agentinkd`.
- Sidecars and neighbours follow: the Tauri `externalBin` and sidecar are `agentinkd` and `agentink-cli`;
  Wails and GPUI look for `agentinkd` next to their executable.
- It is a clean cut as in ADR 0044: no `agentink-service` or `agentink-desktop` symlinks or wrappers, and
  documentation, specs and ADRs are rewritten to the new names, including the historical ones.
- **Unchanged:** the systemd unit `agentinkd.service`, the Go module path, the `internal/ink` context, the
  `AGENTINK_*` variables, the
  persisted actor strings in existing events, and the spec file name
  `INK-40-agentink-desktop-and-kubernetes-distribution.md` (a document title, not a binary).

Alternatives considered: keep `agentink-service` and rename only the unit (two names stay); `agentink-hub`
(a third name for the same process); keep `agentink-desktop` as a generic launcher that picks a shell (a
selector program nobody asked for).

## Consequences
- Anything that names the old executables breaks until rebuilt or reinstalled: hooks written by
  `agentink-cli hook install` that name a path, desktop launchers, systemd drop-ins that override `ExecStart`,
  CI scripts. A running `agentink-service` keeps working until restarted.
- The Tauri sidecar names change (`binaries/agentinkd-<triple>`), so a clean rebuild of `desktop/tauri` is required.
- Package contents change (`/usr/bin/agentink-tauri` replaces `/usr/bin/agentink-desktop`). The desktop DEB
  and the Arch package are renamed too, so they declare `Conflicts` and `Replaces` on `agentink-desktop`
  and the package manager removes the old files. `install-user.sh tauri` deletes the old
  `~/.local/lib/agentink-desktop`, its `bin` link, `.desktop` entry and icon, and both editions delete a
  leftover `agentink-service` from their library directory.
