---
id: INK-54
title: The desktop shell owns the UI and its web server; the hub serves only the API
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-27
updated: 2026-12-27
tags: [spec/INK-54, area/desktop, area/hub, area/ui]
---
<!-- spec-card -->

# INK-54 — The desktop shell owns the UI and its web server; the hub serves only the API

## Summary

Today `agentinkd` embeds the "Leśny zielnik" panel (`internal/web`, 295 files, 9.9 MB), serves it on a
loopback TCP port and prints `browser panel at http://127.0.0.1:<port>`; the Wails window opens that URL. The
owner wants no browser application at all: the whole UI lives in the desktop application, and the hub keeps
the API and everything behind it. This spec moves the UI sources, the web server that hosts them and the
generated UI assets (fonts, Scout map scenes, vendored libraries) to the desktop shell. The hub loses its
`/` handler and its browser-facing listener. The follow-up [INK-55](INK-55-hub-and-shell-responsibilities-and-tablets.md)
decides what else should move and how tablets fit; this spec only makes that possible.

## Why

- **One owner for the UI.** A UI that is embedded in the hub is released, versioned and cached with the hub, but
  is used only through shells. Every UI change today rebuilds `agentinkd`, and a shell cannot ship a UI fix
  without a new hub.
- **No browser edition.** ADR 0046 kept a browser edition alive for Kubernetes (`agentink-web`, WebGPU). The
  owner does not want it. With it gone, nothing needs the hub to be a web server.
- **Tablets cannot reach a UI that only a hub serves.** A tablet application cannot start a local hub, so its
  UI must be inside the application and talk to a remote hub. That works only if the UI is no longer the hub's
  asset. INK-55 builds on this.
- **A smaller attack surface.** With the web handler gone the hub's TCP listener is optional; in local mode the
  hub can listen on Unix sockets only (security.md #20 concerns this listener).

## What

Delivered:

1. **UI sources move** from `internal/web/assets/` to `desktop/ui/assets/` (the frontend, still zero-build,
   same files). `internal/web/tests` (Node) and the Go tests that check the CSP and asset paths move with it.
2. **A shell web server** in the Wails shell (`desktop/wails/cmd/agentink`): a loopback listener in the shell
   process that serves the UI assets and fonts with the existing CSP, and reverse-proxies `/v1/*` and
   `/healthz/*` to the hub. The window loads the shell's URL, not the hub's. The UI code is unchanged because it
   already uses same-origin relative URLs, and `connect-src 'self'` stays valid.
3. **A restricted hub channel for the shell.** The hub serves the existing restricted route set (`a.webMux`:
   no `/v1/devices*`, launch routes behind `LocalLaunchGuard`) on a second Unix socket, `web.sock` (mode
   `0600`, in the profile directory). The shell's proxy dials that socket; the hub's TCP listener is off in
   local mode (`--http-listen off`).
4. **The hub drops the panel:** the `/` handler, `--web-dir`, the `browser panel at …` stdout line and the
   `internal/web` package. Readiness is a probe of `/healthz/ready` on `web.sock`.
5. **Dev loop:** `AGENTINK_UI_DIR` makes the shell serve the UI from disk (the job `--web-dir` did).

Not delivered here: tablets, remote hubs, authentication of the TCP API, other responsibilities
(→ INK-55); a Tauri or GPUI port to the new UI (they stay on request, ADR 0055).

## Constraints

- ADR 0001 import rule and ADR 0002 layout: `main` packages only in `cmd/`. The shell is the `main` package in
  `desktop/wails/cmd/agentink`; reusable server code lives in `desktop/wails/internal/uiserver/` (a Go
  `internal` directory is importable by the shell module only, which is what we want).
- **Security parity, never less:** the shell's listener keeps `HostGuard` (loopback `Host` only), same-origin
  checks on non-GET requests, the same CSP headers, and rejects every path that is not the UI or the proxied
  route families. The `web.sock` route set is the one the TCP panel has today; the proxy must not widen it
  (a test lists the routes that must return 404 through the proxy, `/v1/devices*` first).
- `LocalLaunchGuard` today decides by the request's origin; behind a Unix socket the remote address is
  empty. The guard must accept `web.sock` requests as local and keep refusing the same routes on any TCP
  listener under `--http-allow-any`. A test covers both.
- SSE must stream through the proxy: `ReverseProxy` with `FlushInterval: -1`, no response buffering, and a
  test that reads three events before the hub closes the stream.
- Browser contract rules in CLAUDE.md move with the files: the SSE event registration rule
  (`sse-worker.js` `EVENT_TYPES` and `realtime.js` `DEFAULT_HUB_EVENTS`) and the mock-shape rule now name
  `desktop/ui/assets/...`. Update CLAUDE.md and AGENTS.md in the same commit as the move.
- One live writer, no change to the data directory rules (ADR 0012).
- Strict CSP stays. No inline scripts, no new origins.

## Out of scope

Native (non-web) UI toolkits (ADR 0049 closed that); a bundler or framework for the UI; changing the UI itself
(only paths and the base URL change); the Kubernetes manifests beyond turning the browser route off.

## Clarify

One round. The recommended answer is first. The owner answers in the panel Inbox; an unanswered question uses
the recommended answer and the assumption is recorded in the Log.

### Q1. Where does the UI source live?
- **A. `desktop/ui/` as the single source, embedded by the shell (recommended).** It is a sibling of every
  shell, so Tauri, GPUI and a future tablet shell can take the same files. The Wails module embeds them
  through a thin Go package.
- B. `desktop/wails/ui/`. Simplest embed, but the UI becomes "the Wails UI" and other shells would copy it.
- C. Leave it in `internal/web` and let the shell import it (allowed: the module path shares the prefix).
  Zero move, but the UI stays owned by the hub's tree, which is what the owner wants to end.

### Q2. How does the shell serve the UI to its window?
- **A. A loopback HTTP listener in the shell process (recommended).** SSE and long-lived requests work, the
  CSP and Host guard are reused as they are, and the same server runs on a tablet shell.
- B. The framework's custom URL scheme with no port. No listening socket at all, but streaming responses
  (SSE) through a custom scheme are not proven in WebKitGTK; it needs a spike first.

### Q3. What happens to the panel inside the hub?
- **A. Remove it now: no `/`, no `--web-dir`, no `internal/web` (recommended).** Clean cut, as in ADRs 0044 to
  0046. Tauri and GPUI, which load the hub's URL, stop showing a UI until they take `desktop/ui`.
- B. Keep it behind a flag for one release. Safer for the on-request shells, but it keeps the browser
  application alive, which the owner does not want.

### Q4. How does the shell reach the hub locally?
- **A. A second Unix socket, `web.sock`, serving only the restricted route set (recommended).** No TCP port
  in local mode; the route restrictions of security.md #20 are kept by construction.
- B. Keep the loopback TCP listener, now used only by the shell. Smaller change, but a TCP port stays open
  that any local process can call.
- C. Proxy to the full `hub.sock` API. Simplest, but it exposes `/v1/devices*` and the other socket-only
  routes to the WebView.

## Plan

Phase 0 is design, done before code: ADR 0057, the architecture note
[`desktop-shell-and-hub`](../architecture/desktop-shell-and-hub.md), roadmap and ADR index rows.

1. **Inventory consumers of `/`.** `rg` for the panel URL, `browser panel at`, `--web-dir`, `internal/web`
   in `justfile`, `e2e`, `.mcp.json.example`, `deploy/`, `installer/`, Tauri/GPUI sources and docs. Record each
   in the Log. *Gate:* the list is in the Log.
2. **Red tests first** (TDD): `uiserver` serves `index.html` with the CSP and 404 for traversal and
   `%2e` paths (moved from `internal/web`); the proxy returns 404 for `/v1/devices*`; SSE streams three events;
   `HostGuard` rejects a foreign `Host`.
3. **Hub:** serve `a.webMux` on `web.sock`; make `LocalLaunchGuard` treat it as local; remove the `/` handler,
   `--web-dir` and the panel line. *Gate:* `go test ./internal/app/... ./internal/platform/httpapi/...`.
4. **Move the files** with `git mv` (history kept): assets, Node tests, golden SSE test. Update `justfile`
   (`web-test`, `web-check`), CLAUDE.md, AGENTS.md and the architecture notes that name the old paths.
5. **Shell:** `uiserver` package, start it after the hub is ready, `Window.URL` set to its address, hub
   started with `--http-listen off --web-socket <profile>/web.sock`. Replace the stdout-line parse in
   `hub_linux.go` with a readiness probe.
6. **Kubernetes:** `deploy/k8s` serves the API only; amend ADR 0046 and 0027 in their status lines.
7. **Verify:** `just gate`, `just race` (new goroutines and a proxy), `just wails-build`, then a run of the
   built `.bin/desktop/agentink` with a screenshot of the panel and one real SSE update.

## Gate rows

| Row | Proof | Place |
|---|---|---|
| UI loads in the shell | screenshot of the Inbox view from `.bin/desktop/agentink` | local |
| No browser edition | `curl` to the hub's TCP port (when enabled) returns 404 on `/` | local |
| Restricted routes held | test: `/v1/devices*` is 404 through the proxy | local |
| SSE through the proxy | test with three events, plus one live update in the window | local |
| Same-origin only | test: foreign `Host` is 404, cross-origin POST is 403 | local |
| Packages | `just packages` builds and `install.sh` still verifies | local |
| Tauri / GPUI | not rebuilt (ADR 0055); the Log records that they lack a UI | n/a |

## Log

- 2026-12-27 — opened at the analyst step with ADR 0057 and the architecture note (docs only, no code).
  Assumption: the owner reads "web server (generating the web application, scenes)" as the process that
  hosts the UI assets, including the Scout map scenes, which are static assets plus `/v1` data, not
  server-rendered pages.
- 2026-12-27 — implemented on `feat/ink-54-ui-in-shell` (owner gave no Clarify answers; the recommended
  answers A/A/A/A were used). Deviation from Q1: the UI is a plain package `desktop/ui` in the main module,
  not a nested module, because its production code is stdlib-only and a nested module would only add a
  `replace`. Done: `internal/web` moved to `desktop/ui` (package `ui`); hub serves no `/`, `--web-dir`
  and `AGENTINK_WEB_DIR` are gone; new `--web-socket`/`AGENTINK_WEB_SOCKET` serves the restricted route set
  (`App.ShellHandler`) on a 0600 Unix socket, `LocalLaunchGuard` accepts only requests marked by that
  listener (`httpapi.MarkLocalSocket`); the route golden lost exactly the four panel routes; the hub
  announces `shell api at unix://<path>`. The Wails shell (`desktop/wails/internal/uiserver`) serves the UI
  on a random loopback port with the CSP and Host/Origin guards and proxies `/v1` and `/healthz` to
  `web.sock` with SSE flushed, never forwarding `/v1/devices*`; `AGENTINK_UI_DIR` serves the UI from disk.
  Verified: built `.bin/desktop/agentink`, ran it with `--preview`, curl on the shell port gave `/` 200
  with CSP, `/v1/status` 200, `/v1/devices` 404, foreign Host 403, `/v1/events` connected; `just gate`
  tests, lint (0 issues), provenance clean; race tests on the new code. Not done: a screenshot of the
  window (no capture tool on this host), the Tauri and GPUI shells still parse the old
  `browser panel at` line and so have no UI until they are ported (built on request only, ADR 0055), and
  the `desktop/wails` module is not part of `just go-lint` (its test files carry pre-existing lint hits).
