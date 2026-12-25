---
id: INK-40
title: AgentInk desktop and Kubernetes distribution
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
vault: Tickets/INK-40-agentink-desktop-and-kubernetes-distribution
created: 2026-12-18
updated: 2026-12-22
tags: [spec/INK-40, step/analyst, branch/develop, status/todo]
---
<!-- spec-card -->

# INK-40 — AgentInk desktop and Kubernetes distribution

## Summary

Deliver the existing AgentInk workspace as a Tauri 2 application for Linux (Pop!_OS first), macOS and Windows and as a containerized hub for local k3d and operator-managed K3s/Kubernetes. Both editions keep DuckDB embedded in `agentinkd`, never in a separate database service.

## Scope and constraints

This is a requirements draft, not a release record. The target is assumed to be **AgentInk**, not the separate Authentik identity platform. Proposed choices below need review before implementation.

- Preserve the [Go hub and embedded panel](../../internal/app/app.go), CLI, HTTP API, server-sent events (SSE) and existing project formats. Do not fork the UI or rewrite the Go backend in Rust.
- Respect [ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md): the [DuckDB index](../../internal/platform/duckindex/duckindex.go) is disposable. The hub rebuilds it from event logs and workspace files. A database file alone is not a backup.
- “Do not create DuckDB” means no standalone server, sidecar, separate database chart, prebuilt database file or deployment-time database initialization job. `agentinkd` creates or rebuilds its own `hub.duckdb` at runtime. No actual user database is to be created while drafting or building packages.
- One live writer per data directory. No desktop and container process may share a writable data directory. Distributed execution does not imply active-active database writers.

## Desktop edition

### Framework and repository layout

**Tauri 2 (Rust) is the default shell.** Wails v3 is an optional alternative, not a parallel implementation. Build the Rust shell from `desktop/tauri/`. CLI, headless hub and container builds must not require Cargo, Tauri or GUI libraries.

| Planned path | Responsibility |
|---|---|
| `desktop/tauri/Cargo.toml`, `desktop/tauri/build.rs`, `desktop/tauri/tauri.conf.json` | Rust project, build hook and shared Tauri configuration. Use `tauri.linux.conf.json`, `tauri.macos.conf.json` and `tauri.windows.conf.json` for overrides. |
| `desktop/tauri/src/` | Shared entry point, window policy, session lifecycle and sidecar handling. Never open DuckDB in Rust. |
| `desktop/tauri/src/platform/` | Select `linux.rs`, `macos.rs` or `windows.rs` at compile time for native integration only. |
| `desktop/tauri/capabilities/`, `desktop/tauri/icons/` | Minimal window permissions and application icons. |
| `desktop/tauri/binaries/` | Generated, untracked target-specific Go executables. |
| `cmd/agentinkd/`, `cmd/agentink-cli/` | Existing Go hub and CLI sources. Keep private transport selection in the Go platform layer, not the UI. |
| `internal/web/assets/` | Existing HTML, CSS and JavaScript served by `agentinkd`. Load the verified local origin to preserve same-origin API calls and SSE. Do not maintain a second frontend. |
| `deploy/linux/`, `deploy/macos/`, `deploy/windows/` | Platform packaging scripts and installer metadata, separate from shell code. |
| `justfile` | Desktop-specific build, test and packaging recipes, separate from `just build` for `agentink-cli` and `agentinkd`. |

### Sidecar build and runtime contract

Build `agentinkd` and `agentink-cli` from the same revision for the **target**, not the build host. Verify the DuckDB/CGO toolchain for each target. Configure Tauri [`bundle.externalBin`](https://v2.tauri.app/develop/sidecar/) with `binaries/agentinkd` and `binaries/agentink-cli`. Stage each as `<name>-<Rust target triple>` with `.exe` on Windows, for example `agentinkd-aarch64-apple-darwin` or `agentinkd-x86_64-pc-windows-msvc.exe`. Fail packaging on missing, mismatched or stale binaries.

Only Rust may start the bundled `agentinkd` by logical name; never resolve it from `PATH` or grant shell execution to web content. `agentink-cli` is an on-demand CLI, not a second daemon. Reuse a compatible hub before spawning. Verify the same-user private endpoint and bind the WebView origin to that verified hub. Use Unix sockets on Linux/macOS and a user-restricted named pipe on Windows. The current [Go listener](../../internal/platform/httpapi/httpapi.go) and [client](../../internal/platform/client/client.go) need a Windows transport before claiming support.

### Linux desktop sessions

Target native Wayland first. Test Pop!_OS with COSMIC and Ubuntu with GNOME. On Arch Linux, test GNOME on Wayland and Hyprland separately using AppImage or Flatpak; this does not require a native Arch package.

Let GTK select the display backend for the active session. Do not force X11 or require XWayland, absolute window placement or a system tray. Match the Wayland app ID to the desktop entry so the compositor can identify the window. Let the compositor control tiling and focus.

### Launch and ownership

1. Provide an `agentink-tauri` executable, launcher entry and icon. Target Pop!_OS on x86-64 first. Use a Tauri window with WebKitGTK on Linux, WKWebView on macOS or WebView2 on Windows, not an external browser.
2. Bundle version-matched `agentinkd`, `agentink-cli` and the existing UI. A packaged user must not need Go, Rust, Node, mise, Git or a source checkout just to open the workspace. “Binary” means one application entry point; it does not require statically linking the WebView or merging the Go and Rust processes.
3. Require `agentinkd` to acquire a per-profile writer lock before opening the index or replacing an endpoint. Verify the private endpoint, version and data directory, not just the HTTP port. An incompatible hub or occupied unrelated port must produce an actionable error without starting a competing writer.
4. If no hub exists, launch a managed child, wait for readiness with a bounded timeout, then show the local UI. Keep loopback, origin, content security and private administration route restrictions. External sites must not inherit desktop capabilities.
5. A second launch requests activation of the existing window using the launcher's activation token when available. If the compositor declines focus, keep the original window and do not start another window or hub. On exit, shut down only a child owned by this session; never stop a pre-existing user or system service. Handle startup failure, child crash and restart without silently creating a new empty profile.

### Data and package formats

Use the [existing XDG convention](../../internal/platform/config/config.go) for native Linux packages: `$XDG_DATA_HOME/agentink/hub.duckdb`, defaulting to `$HOME/.local/share/agentink/hub.duckdb`. On macOS use `~/Library/Application Support/AgentInk/`; on Windows use `%LOCALAPPDATA%\AgentInk\`. Keep `hub.duckdb` in the selected profile, never beside the executable. Enforce owner-only access with Unix permissions or Windows ACLs.

| Deliverable | Installation contract | Verification on a clean host |
|---|---|---|
| Debian package / APT | Produce a versioned `.deb` for `amd64` with declared runtime dependencies, desktop entry and icon. Support local installation via APT. A signed APT repository is a separate publishing decision. | Install, launch from the menu, upgrade, remove and reinstall without deleting the profile. |
| AppImage | Produce an executable x86-64 `.AppImage` containing the launcher, sidecars and redistributable libraries. Document host WebKitGTK, glibc and FUSE requirements or supported alternatives. | Launch without root from a path containing spaces; replace the image and reopen the same profile. |
| Flatpak | Provide an application ID, pinned runtime and SDK, manifest, desktop metadata and installable `.flatpak` bundle. Use portals for selected workspaces, not blanket host filesystem access. | Run on a clean user installation, grant and revoke project access, and verify behavior after relaunch. |
| macOS | Signed and notarized `.app` in a DMG, including signed Go binaries. | Launch from Applications and verify sidecar startup and shutdown. |
| Windows | Signed MSI or NSIS installer with a documented WebView2 prerequisite. | Install under a path with spaces, verify private pipe access, upgrade and uninstall without deleting data. |

Flatpak uses its sandbox's XDG data root, normally `$HOME/.var/app/<app-id>/data/agentink/`. Do not silently share a live native profile. Provide explicit, offline export/import with backup and validation when switching formats. Document access to the CLI and socket for each format. Never treat a package uninstall as consent to purge user data.

## Module coverage

Maximize reuse of existing modules. Publish a capability matrix for **each** artifact, distinguishing built-in functionality, optional integrations, and unavailable features. Show the reason and setup requirements in the UI instead of presenting dead controls.

| Area | Required behavior and dependencies |
|---|---|
| Core workspace | Include the world map, villages, project management, Inbox, answers, specs, Kanban, plans, workflows and Orders. Test file-backed changes in a disposable writable project. |
| Missions and review | Include activity history, SSE updates, session resume, attachments, Markdown, JSON and CodeMirror diffs. Live launch, focus and input require an explicitly enabled compatible runtime. |
| Knowledge and Steward | Include analytics, reports, knowledge search, graph status and offline Steward. Report FTS/DuckPGQ availability separately; document matching extension versions. Online providers and paid calls are opt-in. |
| Scout and experiments | Include expedition planning, journals, reports and lab scaffolding. Live Marimo requires a working OpenShell integration and reachable notebook endpoint. Never substitute unsandboxed execution or mount the host Docker socket into the hub. |
| Documents and devices | Package Typst and required fonts where redistribution allows. Verify PDF rendering. Describe OCR worker, model, WebDAV, watch-folder and device requirements separately; do not equate a stub with live OCR. |
| Automation | Ship `agentink-cli` and document MCP stdio, hooks, project sync and optional Obsidian/Rex integration. Device administration stays on private IPC. Do not expose host commands through a general-purpose desktop bridge. |

## Container edition

Provide a versioned Docker/OCI application image independently runnable with Docker and reused unchanged by both Kubernetes profiles. Build `agentinkd` with CGO and compatible DuckDB libraries. Include `agentink-cli`, embedded web assets, required runtime libraries, CA certificates, Typst and fonts; inventory optional extensions and Python components separately. Do not ship a desktop shell, developer toolchain, user configuration, tokens, project data or populated database in the runtime image.

- Run as a non-root identity with a writable data mount at `/var/lib/agentink`, a private socket at `/run/agentink/agentinkd.sock`, and explicit scratch space. Keep `hub.duckdb` **inside the application container's mounted data directory**. Persist event logs, attachments, reports, and other durable state across container replacement.
- Supply a standalone Docker example under `deploy/` with persistent storage, selected workspace mounts, bounded shutdown and a local-only access path. A published port alone cannot reach a listener bound to container loopback. Verify the transport and Host/Origin handling; do not disable the current request guards.
- Keep registered workspace paths stable and separately recoverable. Document permissions, read-only behavior, backup, restore, upgrade and rollback. Never package an operator's home directory. Use runtime secret mounts or an approved secret store, not build arguments or committed values.
- Provide startup, readiness and liveness checks using `/healthz/ready` and `/healthz/live`. Allow replay and index reconstruction before routing traffic. Drain on SIGTERM, close the index, and tolerate restart without losing acknowledged events.

## Distributed Kubernetes edition

Use one release definition with separate values or overlays under `deploy/`. Proposed topology:

```text
Operator UI                          Pod-local agentink-cli CLI
  | local HTTP port-forward            | private Unix socket
  |                                    |
  v                                    v
AgentInk hub pod, exactly one writer per profile
  agentinkd + embedded web UI + in-process DuckDB
  |-- persistent volume: event logs, artifacts, hub.duckdb
  |-- selected persistent project workspaces
  `-- bounded job interface --> independent workers on eligible nodes
                             --> results returned to agentinkd for persistence
```

Distribute **work**, not writes to the same DuckDB file. A single pod on a multi-node cluster is a deployment milestone, not proof of distributed execution. The distributed acceptance scenario requires a real cross-node job with a synthetic input, bounded retries, idempotent result handling and recovery after worker loss. Workers receive scoped inputs and return results; they never open `hub.duckdb`, append to the event log or mount the hub's private state.

The [proposed local worker contract](../adr/0007-worker-as-a-local-service.md) assumes a local socket or loopback and shared paths. A remote job interface is new work requiring its own reviewed trust boundary, authentication, cancellation, data transfer and retry contract. Do not publish the existing local worker API as a cluster service by default.

### Deployment profiles

| Profile | Provisioning and access | Storage and lifecycle |
|---|---|---|
| Local k3d | Create a dedicated cluster named `agentik` and namespace `agentik`. Provide a repeatable multi-node test configuration, local image import, explicit context selection and loopback-only access. | Use a documented local storage class, test pod replacement and distinguish persistence across pod restart from cluster deletion. Teardown must target only the managed test cluster and require explicit confirmation for data loss. |
| K3s / Kubernetes | Support a dedicated new K3s cluster identified as `agentik` on operator-provided hosts, or an explicitly selected existing Kubernetes context. Create or reuse namespace `agentik` in that target only. Never create a nested cluster or silently modify the current context. | Accept an operator-supplied storage class, image registry, resource limits and node placement. Validate persistent volumes, backups, upgrade and rollback. Document the different recovery limits of node-local and movable storage. |

- Use a single-replica StatefulSet or equivalent non-overlapping rollout. Prefer `ReadWriteOncePod` where supported. `ReadWriteOnce` alone is not a writer lock; require a verified exclusive writer guard before opening files, including during failover. Disable horizontal scaling of the hub. If fencing cannot be established, fail closed rather than force a replacement writer.
- Default to no public ingress, no host networking, no privileged containers, no wildcard RBAC and no automatic service-account token unless required. Separate hub and worker identities. Any shared or remote UI access needs an explicit authentication, TLS and authorization decision.
- Preserve loopback semantics for initial operator access. Validate probe reachability from the actual probe location; use in-container checks for loopback-only listeners. Prove SSE and write operations work over the chosen access path. Never forward the private administration socket publicly.
- Require idempotent provisioning, explicit cluster and namespace checks before changes, bounded readiness waits, diagnostics, and distinct uninstall and data-purge operations. Keep persistent claims on normal uninstall. Do not represent the single writer as highly available.

## Acceptance criteria

These are future verification scenarios, not recorded passes. Use synthetic data and retain redacted evidence by artifact, target OS, architecture, version and image digest.

| ID | What must be demonstrated |
|---|---|
| D1 | Each packaged format starts from a system launcher or executable without opening an external browser. Core navigation, answer submission, SSE and a PDF render work without a development checkout. |
| D2 | Second launch, existing hub, unrelated occupied port, child crash and quit preserve the correct profile and leave no orphaned managed writer. |
| D3 | Across upgrades and offline migration, project and event counts match. With the hub stopped, losing only the disposable index in a test profile does not lose durable records. Verify Flatpak portal denial and private storage. |
| D4 | For each listed Wayland session, record the compositor and actual GTK backend. Verify native Wayland launch (XWayland does not count), relaunch, resize or tiling, fractional scaling, clipboard and file selection. Record unavailable sessions as untested. |
| D5 | On each target OS, verify installed binary architecture and version, launch without `agentinkd` on `PATH`, check private IPC and confirm exit stops only the owned child. Reject a missing or wrong-target sidecar during packaging. |
| C1 | The same OCI digest runs standalone and on both cluster profiles. Replacing the container preserves acknowledged changes. No database service or database initialization job exists. |
| K1 | Provision k3d twice without duplication, verify the named namespace, replace the hub pod, and demonstrate that simultaneous writer startup is refused before index initialization. |
| K2 | On an approved K3s/Kubernetes target, verify namespace isolation, storage, restart, backup/restore and rollback. An invalid context must fail without modifying another cluster. |
| K3 | Demonstrate cross-node execution and worker interruption. Exactly one accepted result is visible after retry, and workers have no access to hub storage. |
| R1 | Publish a per-format module matrix, package checksums, dependency and license inventory, build instructions and operator runbooks. Run repository gates plus packaging smoke tests; distinguish unavailable live integrations from passes. |

## Open

- Confirm the product spelling and whether `agentik` is intentional for both cluster and namespace. Authentik integration is not assumed.
- Confirm the minimum Pop!_OS/Ubuntu versions, CPU architectures, Flatpak application ID, signing ownership and whether APT requires a hosted repository.
- Confirm whether the requested home location means the existing XDG default or a literal `$HOME/usr/` subdirectory.
- `agentink-web` is the Kubernetes-only web application and its browser must support WebGPU (ADR 0046). Define the cluster-mode switch in the hub and the panel's "browser not supported" screen when `navigator.gpu` is missing, and say what WebGPU is used for.
- Select the first distributable job, worker transport, and recovery policy. Approve the K3s host inventory, storage provider and any shared endpoint before rollout.

## Plan

Pending architecture review. No packages, live clusters, namespaces or databases are created by this specification.

## Log
- 2026-12-18 — Drafted on `develop` at high level: desktop packaging, persistent state, permissions and multi-node deployment cross existing boundaries. Repository draft only; Manager board and ticket not verified.
- 2026-12-18 — Owner selected Wails v3 for the desktop shell and retained Tauri as an optional alternative. Added the proposed repository layout.
- 2026-12-18 — Added Wayland coverage for Pop!_OS, Ubuntu and Arch Linux, including separate GNOME and Hyprland checks on Arch.
- 2026-12-18 — Superseded the Wails-first decision: Tauri 2 under `desktop/tauri/` is the default, Wails remains optional. Added macOS and Windows targets and the bundled Go sidecar contract.
- 2026-12-22 — renumbered from INK-14 to INK-40, because `main` uses INK-14 for another spec; earlier commits still say INK-14.
