---
status: proposed
date: 2026-12-27
---

# 0057 — The desktop shell hosts the UI and proxies the hub API; the hub no longer serves a panel

- **Spec:** [INK-54](../specs/INK-54-desktop-shell-owns-the-ui.md) · **Amends:** [ADR 0046](0046-agentink-web-is-the-kubernetes-web-application.md), [ADR 0027](0027-kubernetes-deployment.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md) (browser-first) · **Builds on:** [ADR 0055](0055-wails-is-the-default-desktop-application.md), [ADR 0043](0043-named-profiles-per-os-user.md) · **Decided by:** the owner's request, 2026-12-27 (details pending Clarify)

## Context
`agentinkd` embeds the panel with `go:embed` (`internal/web/web.go`), serves it from `a.webMux` on a loopback
TCP port and prints `browser panel at http://127.0.0.1:<port>`; the Wails shell starts a private hub, parses
that line and opens the URL (`desktop/wails/cmd/agentink/hub_linux.go`). ADR 0012 called the product
"browser-first", and ADR 0046 kept a browser edition for Kubernetes. The owner now wants one application, the
desktop one, with all UI inside it and no browser application. Tablets (INK-55) cannot start a hub, so their UI
must also be inside the application, which a hub-embedded UI cannot do.

## Decision
1. **The UI belongs to the desktop shell side of the tree.** Its sources live in `desktop/ui/assets/`
   (zero-build, unchanged). The hub no longer embeds, serves or versions them.
2. **The shell runs the web server.** A loopback HTTP listener in the shell process serves the UI assets and
   fonts with the existing strict CSP and a `Host` guard, and reverse-proxies `/v1/*` and `/healthz/*` to the
   hub. The window loads the shell's address. The UI keeps using same-origin relative URLs; nothing about the
   UI code or the CSP changes.
3. **The hub exposes the restricted route set on a Unix socket for the shell.** `a.webMux` (no `/v1/devices*`,
   launch routes behind the local guard) is served on `web.sock` (`0600`, profile directory). In local mode
   the hub's TCP listener is off. The full API stays on `hub.sock` for the CLI.
4. **The hub has no browser surface.** It loses the `/` handler, `--web-dir` and the panel stdout line. Its TCP
   listener, where enabled (Kubernetes, remote use), serves the API only. When local browser access is wanted
   without the Wails window, the separate thin shell `cmd/agentink-web` runs `desktop/shell/uiserver` on
   loopback (`127.0.0.1:8090`) and proxies `/v1/*` to `agentinkd` without embedding UI into `agentinkd`.
5. **Kubernetes becomes an API deployment.** `deploy/k8s` keeps the hub, the volume and WebDAV; the browser
   route and the WebGPU gate of ADR 0046 are dropped. Clients of a cluster hub are desktop and tablet shells
   (INK-55).
6. **Other shells.** The Tauri and GPUI shells stay in the tree, built on request (ADR 0055). They loaded the
   hub's URL, so they show no UI until they take `desktop/ui`; that port is done when the owner asks for them.

Alternatives considered:
- *Keep the panel in the hub as a second, optional surface.* Rejected: keeps the browser application the
  owner does not want and keeps UI releases tied to hub releases.
- *Custom URL scheme (no listener).* Not rejected on principle; streaming responses (SSE) through it are not
  proven on WebKitGTK, so the listener is the default and the scheme a spike (INK-54 Q2).
- *Proxy to the full `hub.sock` API.* Rejected: it would expose the socket-only routes (devices, security.md
  #20) to the WebView.
- *Embed the hub in the shell process.* Rejected here and in ADR 0058.

## Consequences
- Easier: UI changes ship with the shell alone; one place defines the CSP; the hub's attack surface shrinks
  (no TCP port in local mode); the same shell server runs unchanged on a tablet, where only the proxy target
  differs (INK-55).
- Harder: one more process-local server to keep safe (guards copied, not shared by accident, with tests that
  list the 404 routes); two sockets in the hub; every doc and rule that names `internal/web/assets/...` must
  change, including the CLAUDE.md SSE and mock-shape rules; the Node UI tests and the golden SSE test move.
- Breaking: no browser access to any hub, local or cluster. Tauri and GPUI lose their UI until ported.
- Clean cut, as in ADRs 0044 to 0046: no compatibility flag, unless the owner answers Q3 with B.
