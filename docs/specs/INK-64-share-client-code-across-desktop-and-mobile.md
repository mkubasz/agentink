---
id: INK-64
title: Share client code across the desktop and tablet shells; one design source; Wails on every platform
step: done
status: done
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-27
updated: 2026-12-28
tags: [spec/INK-64, area/desktop, area/mobile, area/ui, area/refactor]
---
<!-- spec-card -->

# INK-64 — Share client code across the desktop and tablet shells; one design source; Wails on every platform

## Summary

The client side had two product lines with duplicated code: a Linux-only Wails shell with its logic trapped in one `main` package,
the hub-start line parsed in three languages, the design written three times and a native UI that repeated the web UI.
This spec moved the shell logic into a Wails-free Go core with a platform layer for Linux, macOS and Windows, made one hub readiness
contract, generated the Kotlin and Swift tokens from the CSS, shared contract fixtures between Go and Kotlin and fenced the KMP core
with a layering check. Decisions: [ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md).

## Shipped
- `fa6524a` feat(shell): one hub readiness contract with a single parser
- `8a5df0a` `7be888d` `17afaec` refactor(shell): `uiserver`, `hubclient` and `mcpdev` moved to `desktop/shell/`
- `13c1f4b` refactor(shell): supervisor and platform layer, Wails app split per OS
- `a2f2b98` `6f9d6be` feat(tokens): Kotlin and Swift tokens generated from `00-tokens.css`
- `cc539ee` `a115e12` `30f59e8` navigation and hub-status contracts shared by Go and Kotlin tests
- `6bc8357` refactor(mobile): `SwiftFacade` to `appleMain`, `:core:checkCoreLayering`
- Live on `develop` after the merge of `feat/ink-64-client-code-sharing` and `feat/mobile-tablet-import` (done 2026-12-28, local).
- CI: not run; the branch was not pushed when the spec closed.

## Gate rows

| Row | Check | Result |
|---|---|---|
| G1 | `just gate`, `just web-test`, `just mobile-check` green after every step | ✅ `just gate` 0; `just web-test` 349/349; `just mobile-check` 22 Android tests, 0 failures (SwiftPM skipped, not macOS) |
| G2 | `go list -deps ./desktop/shell/...` shows no Wails, GTK or cgo package | ✅ `go list -deps` shows 0 Wails, GTK or cgo packages |
| G3 | `GOOS=darwin go build ./desktop/shell/... && GOOS=windows go build ./desktop/shell/...` pass | ✅ darwin and windows builds pass; `just shell-crosscheck` in the gate |
| G4 | `just tokens` leaves no diff; the freshness test fails on a doctored token | ✅ `just tokens` leaves no diff; a doctored `AgentInkTokens.kt` makes the freshness test FAIL |
| G5 | Kotlin `HubClientTest` and Go contract tests read the same `contracts/examples/` fixtures | ✅ `hub-status` is decoded by Go and by Kotlin `HubContractFixtureTest`; `hub-ready` and navigation are Go (plus Android for navigation) |
| G6 | `.bin/desktop/agentink` on Linux behaves as before (window, SSE, answer delivery, inbox) | ✅ built `.bin/desktop/agentink` at `f5a1393`: `/` 200 with CSP, `/v1/status` 200, `/v1/devices` 404, foreign Host 403, `/v1/events` connects, clean stop (curl; no window screenshot) |
| G7 | No new copy of the hub-start parser (`grep -rn "shell api at\|browser panel at"` finds one Go owner and the hub's writer) | ✅ one Go parser (`desktop/shell/hubstart`); the old line survives only in Tauri and GPUI, frozen and marked unsupported (Q3-A) |

## Decisions
- D1 Where does the shell core live? → `desktop/shell/` in the main module, no Wails or cgo · [ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md)
- D2 One design source? → `00-tokens.css`; Kotlin and Swift are generated and checked for freshness · [ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md)
- D3 Tauri and GPUI? → frozen, marked unsupported in `desktop/README.md`, never built (ADR 0055)
- D4 macOS and Windows? → cross-compiled here; the owner runs them
- D5 Native draft screens? → frozen, to be removed after the tablet wrapper is decided (INK-62)

(The owner gave no Clarify answers; the recommended answers were used.)

## Open
- Windows job object and CTRL_BREAK stop, and the macOS shell, were never run on real machines → the owner's Windows and Mac runs; macOS Wails needs cgo.
- The web UI is checked against `contracts/navigation.json` but does not load it; its shortcut numbers differ from the tablet's → a follow-up spec once INK-62 shows which chrome stays.
- Retire the native draft screens (F5, plan step 7) → INK-62 (a proposal in [INK-55](INK-55-hub-and-shell-responsibilities-and-tablets.md), not yet opened).
- Apple side (`appleMain`, SwiftPM, the xcframework) not compiled on Linux → a Mac run.
- `Accent` and `ReaderDesk` colours have no CSS token and stay by hand.
- The Tauri and GPUI shells still parse the legacy readiness line; the hub keeps writing it for one release → remove the legacy line when those shells are retired.
- `just go-lint` lacks `golangci-lint` in fresh worktrees (the binary is in the main checkout's `.bin/go-tools`) → a recipe fix, not taken here.
- Not run: the vault close (`obs`, card move, `bump done`, post-mortem): this host has no Obsidian vault and INK-64 never had a ticket there.

Working notes: `git show f5a1393:docs/specs/INK-64-share-client-code-across-desktop-and-mobile.md`
