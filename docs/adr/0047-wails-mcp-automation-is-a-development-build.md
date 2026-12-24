---
status: proposed
date: 2026-12-24
---

# 0047 — Wails MCP automation is a development build, loopback only, with a token

## Context
Wails 3.2.0 compiles a Model Context Protocol server into the application when the `mcp` build tag is set. It
starts inside `App.Run()` with no code change and offers tools to evaluate JavaScript, read and query the DOM,
move the mouse, type, call bound Go methods and emit events. It binds `127.0.0.1:9099` by default and requires
a bearer token only for non-loopback addresses. That is a remote-control surface over a window that shows the
owner's inbox, handwriting and project data.

## Decision
- The MCP server exists only in a **separate development binary**: `just wails-mcp-build` adds
  `-tags "production mcp"` and writes `.bin/wails/agentink-wails-mcp`. `wails-build`, the packages and CI never
  pass `mcp`, and a gate row checks that the plain binary opens no listener.
- MCP is off unless asked for: **`--mcp`** (or `WAILS_MCP=1`). With the flag the shell binds the server to
  loopback only (it refuses any other `WAILS_MCP_HOST`), keeps the owner's `WAILS_MCP_TOKEN` or generates a random
  one, and prints the endpoint and token to its own terminal, never to a file. A binary built with the tag but
  started without the flag refuses to run, because Wails starts the server unconditionally in `App.Run`; a plain
  build given `--mcp` fails with the recipe to use.
- `just wails-mcp` runs the MCP build with `--preview --mcp` (a disposable hub profile, nothing from the
  owner's real profile).
- No `.mcp.json` with a token is committed. Agents read the endpoint and token from the terminal output.
- The Wails shell is still optional and outside `just packages` (ADR 0024, ADR 0046).

Alternatives considered: leave the tag on in every Wails build (a standing remote-control port in a shell that
holds real data); write our own automation endpoint in the hub (duplicates what Wails already tests).

## Consequences
- Agents can list and control the real WebKitGTK window (`windows_list`, `window_control`; verified). The DOM and
  JavaScript tools (`dom_query`, `js_eval`, `screenshot_dom`) time out against the panel in this shell: it loads
  the hub's page by URL under a strict CSP and without the Wails runtime, so the injected script cannot answer.
  The CSP is not relaxed for this. A way to get DOM access (for example serving the panel through the Wails
  asset handler) is a separate decision.
- The preview profile means automation never sees real data; testing against a real profile needs a deliberate
  decision of the owner.
- One more recipe pair and a binary to keep out of releases; the gate row guards that.
