# 0024 — Optional Wails Linux window

- **Status:** proposed
- **Date:** 2026-12-18

## Context
Compare GTK4 window behaviour with the GTK3 Tauri shell in ADR 0022 without
changing the renderer family, duplicating the panel or replacing Tauri.

## Decision
Isolate Wails 3.1 in `ui/wails/go.mod`. Use the same embedded panel and
offline sidecar flags, with a separate profile and an ephemeral loopback
port announced by the adjacent `agentink-service`. Register no Go services. Install
WebKitGTK navigation policy and the desktop marker before loading the panel.

## Alternatives and consequences
Connecting to an arbitrary listener on 11975 would not establish ownership.
The Linux-specific GTK4 adapter needs retesting when Wails changes its widget
tree. Web, CLI and Tauri builds do not require the new module or GTK4.
The Wails binary is a separate development build, not part of `just packages`.
