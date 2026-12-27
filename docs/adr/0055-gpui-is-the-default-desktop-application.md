---
status: accepted
date: 2026-12-27
---

# 0055 — GPUI is the default desktop application, and its executable is `agentink`

- **Builds on:** [ADR 0045](0045-agentinkd-and-named-ui-binaries.md), [ADR 0025](0025-gpui-kit.md) · **Decided by:** the owner, 2026-12-27

## Context
ADR 0045 named three desktop editions of equal rank: `agentink-tauri`, `agentink-wails` and `agentink-gpui`.
In practice one of them is the application the owner runs and works on, and the other two are kept as
alternatives. Building all three on every aggregate recipe (`just desktop-build`) costs minutes and needs three
toolchains (WebKitGTK for Tauri, the Wails Go module, the GPUI Kit libraries).

## Decision
1. **GPUI is the default desktop application.** Anything that says "the desktop application" without a name,
   including agent instructions, means the GPUI shell in `desktop/gpui`.
2. **Its executable is named `agentink`** (no edition suffix). `just gpui-build` writes
   `.bin/gpui/agentink` and, beside it, the private hub `.bin/gpui/agentinkd`. The Cargo package keeps the name
   `agentink-gpui`, so the library crate and `Cargo.lock` do not change; only the binary target is renamed.
3. **The Tauri and Wails shells stay in the tree.** Their sources, their `just` recipes (`tauri-build`,
   `tauri-preview`, `wails-build`, `wails-preview`, `wails-mcp-build`, `wails-mcp`, `wails-fluidui`,
   `wails-test`) and their documentation are unchanged. They are built on request only.
4. **Aggregate and automatic builds build GPUI only.** `just desktop-build` builds GPUI; `just desktop-preview`
   opens GPUI. No recipe that is run without being named (an aggregate, a dependency of another recipe, or a
   rebuild after a change) may call `tauri-build` or `wails-build`.
5. **Not changed here:** the release pipeline (`just packages`, `release-mac`, `release-windows`, the CI job)
   still builds the Tauri package, because the GPUI shell has no installer yet. Moving packaging to GPUI is a
   separate decision.

## Consequences
- One toolchain is enough for the everyday desktop loop; the other two are opt-in.
- The name `agentink-gpui` survives only as the Cargo package and in old ADRs (0025, 0045, 0049), which are
  history. ADR 0045 keeps `agentink-tauri` and `agentink-wails` as is.
- The profile directory of the GPUI shell (`com.aispiritlabs.agentink.gpui`) is not renamed, so existing data
  stays where it is.
