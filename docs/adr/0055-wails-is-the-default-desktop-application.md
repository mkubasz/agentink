---
status: accepted
date: 2026-12-27
---

# 0055 — Wails is the default desktop application; `.bin/` is grouped by program

- **Builds on:** [ADR 0045](0045-agentinkd-and-named-ui-binaries.md), [ADR 0024](0024-wails-linux.md) · **Decided by:** the owner, 2026-12-27

## Context
ADR 0045 named three desktop editions of equal rank: `agentink-tauri`, `agentink-wails` and `agentink-gpui`.
In practice one of them is the application the owner runs and works on, and the other two are kept as
alternatives. Building all three on every aggregate recipe (`just desktop-build`) costs minutes and needs three
toolchains (the Wails Go module, WebKitGTK for Tauri, the GPUI Kit libraries). The build output also sat in one
flat `.bin/` with names that did not say which program was which.

## Decision
1. **Wails is the default desktop application.** Anything that says "the desktop application" without a name,
   including agent instructions, means the Wails shell in `desktop/wails`. Its executable is named `agentink`
   (no edition suffix).
2. **`.bin/` is grouped by program:**

   | Folder | Contents | Recipe |
   |---|---|---|
   | `.bin/daemon/` | `agentinkd`, the hub | `just build` |
   | `.bin/cli/` | `agentink-cli` and its `-linux-<arch>` builds | `just build`, `just build-linux` |
   | `.bin/desktop/` | `agentink` (Wails, the default) and its private hub `agentinkd` | `just wails-build` |
   | | `agentink-mcp`, the Wails build with the MCP automation server (ADR 0047) | `just wails-mcp-build` |
   | | `agentink-gpui` (on request) | `just gpui-build` |
   | | `agentink-tauri` with its `agentinkd` and `agentink-cli` (on request) | `just tauri-build` |

   `.bin/debug/` and `.bin/go-tools/` keep their names. Every desktop application finds the hub beside its own
   executable, so `.bin/desktop/agentinkd` is shared; each desktop recipe rebuilds it from the same source.
3. **The GPUI and Tauri shells stay in the tree.** Their sources, their `just` recipes (`gpui-build`,
   `gpui-preview`, `gpui-test`, `tauri-build`, `tauri-preview`) and their documentation are unchanged. They are
   built on request only.
4. **Aggregate and automatic builds build Wails only.** `just desktop-build` builds Wails; `just desktop-preview`
   opens it. No recipe that is run without being named (an aggregate, a dependency of another recipe, or a
   rebuild after a change) may call `gpui-build` or `tauri-build`.
5. **Not changed here:** the release pipeline (`just packages`, `release-mac`, `release-windows`, the CI job)
   still builds the Tauri package, because the Wails shell has no installer yet. Moving packaging to Wails is a
   separate decision. `e2e` finds the hub and the CLI through `binary()`, which knows the new folders.

## Consequences
- One toolchain is enough for the everyday desktop loop; the other two are opt-in.
- Scripts and docs that read `.bin/agentinkd` or `.bin/agentink-cli` had to change; older ADRs and archived
  specs keep the old paths as history.
- The name `agentink-wails` survives as the product name in older ADRs (0045, 0047, 0049) and as the MCP server
  key in `.mcp.json.example`; the built file is `agentink`.
