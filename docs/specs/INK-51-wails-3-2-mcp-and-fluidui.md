---
id: INK-51
title: Wails 3.2 with the built-in MCP server and a FluidUI native shell
step: analyst
status: todo
mode: session
level: medium
branch: feat/wails-3-2-0
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-51, area/desktop, area/wails]
---
<!-- spec-card -->

# INK-51 — Wails 3.2 with the built-in MCP server and a FluidUI native shell

## Summary
Move the optional Wails shell (`agentink-wails`, `desktop/wails`, ADR 0024) from Wails 3.1.0 to **3.2.0**, which
ships two things this project can use: a built-in **MCP server** (compiled in with `-tags mcp`) that lets an
agent drive and inspect the running window, and **FluidUI**, a native GPU-rendered Go widget toolkit with a
Wails host that creates no webview. The work is cut into three MVPs so each can be accepted alone.

## Why
- 3.2.0 is the current Wails release; staying on 3.1.0 forgets fixes for the Linux shell that ADR 0024 flags
  as sensitive to Wails changes.
- Agents can then test the real panel in the real window (screenshots, DOM, clicks) instead of only the
  browser build, which fits the QA actor of the spec flow and the INK-23 rule about mocks that drift from the
  live panel.
- FluidUI is the only way to get a non-webview shell in Go; whether it is worth adopting is a question to
  answer with a small spike, not by assumption.

## What
**MVP 1 — upgrade.** `desktop/wails/go.mod` requires `github.com/wailsapp/wails/v3 v3.2.0` (done:
`go build`, `go vet` pass; `purego` moves to 0.11.3). Gate: `just wails-test` and a `just wails-preview` run
on Pop!_OS 24.04 show the same panel as before.

**MVP 2 — MCP automation, behind a flag.** A separate development binary built with
`-tags "production mcp"` (`just wails-mcp-build`) and started with `--mcp` (or `WAILS_MCP=1`):
`just wails-mcp` runs `--preview --mcp`. The flag binds loopback only, always sets a bearer token (the
owner's `WAILS_MCP_TOKEN`, or a random one printed to the terminal), and refuses a non-loopback
`WAILS_MCP_HOST`. A binary built with the tag but started without `--mcp` refuses to run (Wails starts the
server unconditionally in `App.Run`); a plain build given `--mcp` says how to build the MCP one. Wails tools:
`app_info`, `windows_list`, `window_control`, `js_eval`, `dom_html`, `dom_query`, `mouse_*`, `keyboard_*`,
`call_bound_method`, `emit_event`, `wait_for_event`, `screenshot_dom`. Decision and limits:
[ADR 0047](../adr/0047-wails-mcp-automation-is-a-development-build.md). Gate: compiled and verified live:
listener on 127.0.0.1 only, `401` without the token, MCP `initialize` and `windows_list` answer with it. The DOM and JavaScript tools work against the panel through the proxy and the runtime-ready announcement described in ADR 0047.

**MVP 3 — FluidUI native window, behind a flag.** `--fluidui` (or `WAILS_EXP_FLUIDUI=1`) opens, beside the web
window, a native FluidUI window with the Inbox read from `GET /v1/inbox` every 5 s (critical first), no webview.
A row opens its question (`GET /v1/questions/{id}`: title, body, options); an open, non-critical decision is answered by
pressing an option button (`POST /v1/questions/{id}/answer`, the same `choice` field the panel sends, actor `fluidui`).
Critical questions, critiques, proposals, handwriting and free text stay in the panel. Off by default. Decision, benchmark and the comparison with GPUI on
components and performance: [ADR 0049](../adr/0049-fluidui-native-window-and-comparison-with-gpui.md); the
fixtures are in `bench/native-ui-benchmark/`. Verified: unit tests (`go test -race`), and a live start on this
machine (hardware OpenGL device verified by the host, no errors). Not verified: how the window looks (no
screenshot of a Wayland window was possible here).

## Out of scope
macOS and Windows shells; replacing the webview panel with FluidUI; answering questions in the native window; shipping `agentink-wails` or its MCP
build in packages (`just packages` stays Tauri only, ADR 0046); exposing the MCP port beyond loopback.

## Clarify
1. *(answered 2026-12-24)* "fluidui" is the FluidUI toolkit of Wails 3.2.0; the owner asked for it as an opt-in flag
   (`WAILS_EXP_FLUIDUI`) and for the same for MCP, with an ADR comparing it with GPUI.
2. *(answered 2026-12-24)* **MCP in CI:** not needed; the MCP build stays local.
3. *(answered 2026-12-24)* **Client config:** commit it as a template, `.mcp.json.example` (endpoint
   `http://127.0.0.1:9099/mcp`, token read from `WAILS_MCP_TOKEN`); a real `.mcp.json` is not committed.
4. *(answered 2026-12-24)* **Next step for FluidUI:** answering from the native window (decisions only). Polling
   stays; SSE is not done. Checked live against a real `agentinkd`: detail read, answer confirmed (`answer: A`).
   The window's appearance is still not checked by eye (no screenshot tool on this Wayland session).

## Plan
1. This spec, ADR 0047 and ADR 0049, the README paragraph, licences in `ACKNOWLEDGMENTS.md` (before code). Done.
2. MVP 1: `go.mod`/`go.sum`, `just wails-test`, preview smoke. Done.
3. MVP 2: `mcp.go` (+ `mcp_on.go`/`mcp_off.go`), `just wails-mcp-build`, `just wails-mcp`; live check. Done.
4. MVP 3: `inbox.go`, `fluidui_linux.go`, `--fluidui`, `just wails-fluidui`; benchmark fixtures and ADR 0049. Done.
5. Gate: `just wails-test`, `just gate`, QA with an MCP client against the preview hub. Done: window and DOM tools work against the panel (see Gate rows).

## Gate rows
| Case | Expected |
|---|---|
| `just wails-test` on 3.2.0 | Green |
| `just wails-build` binary with `--mcp` | Refuses: "this build has no MCP server"; no listener on 9099 |
| `just wails-mcp-build` binary without `--mcp` | Refuses to start |
| `just wails-mcp` | Listener on 127.0.0.1 only; calls without the token get 401 |
| `--fluidui` | Native window opens, hardware OpenGL verified; without the flag, no FluidUI window |
| MCP `windows_list` against the preview hub | Lists the `main` window (verified 2026-12-24) |
| MCP `dom_query`, `dom_html`, `js_eval`, `screenshot_dom` against the panel | Answer (verified 2026-12-24): the shell announces `wails:runtime:ready` and loads the panel through a loopback proxy that widens only `connect-src` to the MCP origin, in the MCP binary only. Without the CSP change `js_eval` times out |
| `just packages` | Unchanged; no Wails or MCP in the artefacts |

## Log
- 2026-12-24 — opened from the owner's request: upgrade Wails to 3.2.0 or newer with FluidUI support, then
  MCP support. Wails 3.2.0 read from the module source (the docs site refuses automated fetches): MCP
  server under `-tags mcp`, `WAILS_MCP_{HOST,PORT,TOKEN,TIMEOUT,HIDE_CURSOR}`; FluidUI under
  `internal/fluidui` and `pkg/fluidui`. MVP 1, 2 and 3 applied the same day: `--mcp` and `--fluidui` flags added at the owner's request; ADR 0049 compares FluidUI with GPUI (benchmark in `bench/native-ui-benchmark`).
