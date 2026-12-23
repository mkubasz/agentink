# 0041 — Tauri 2 shell and bundled Go hub

- **Status:** proposed
- **Date:** 2026-12-18
- **Spec:** [INK-40](../specs/INK-40-agentink-desktop-and-kubernetes-distribution.md)

## Context
`cmd/agentink-service/main.go:238` initializes the hub before binding its listeners. Starting
another daemon with default settings is not a safe way to discover a live hub.
The daemon already serves the shared panel and announces its bound address.

## Decision
Use Cargo and its lockfile under `ui/tauri/` for Rust dependencies, extending
ADR 0003's manifest-only provenance rule. `tauri-build` stages target-specific
external binaries. Tauri 2 and `tauri-plugin-shell` let Rust start the adjacent
`agentink-service` without giving the WebView shell permissions. Use `tempfile` for a
private disposable profile and Tokio to bound the wait for the child's address.
Restrict navigation to that origin. Do not launch `agentink-cli` as a daemon.

## Alternatives
Wails remains optional. A hardcoded localhost URL does not establish ownership.
Duplicating the embedded panel would split the frontend and its API origin.

## Consequences
Only the UI build requires Rust and the native WebView toolchain. This preview
terminates its disposable child on exit. A persistent edition requires verified
hub reuse, writer exclusion, graceful shutdown and platform-specific IPC first.
