---
id: INK-64
title: Share client code across the desktop and tablet shells; one design source; Wails on every platform
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-27
updated: 2026-12-27
tags: [spec/INK-64, area/desktop, area/mobile, area/ui, area/refactor]
---
<!-- spec-card -->

# INK-64 — Share client code across the desktop and tablet shells; one design source; Wails on every platform

## Summary

After [INK-54](INK-54-desktop-shell-owns-the-ui.md) (the shell hosts the UI) and [ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md)
(tablets host the same web UI), the client side has two product lines: **Wails + WebView** shells (desktop now,
tablets possibly) and **Kotlin Multiplatform** (`mobile/`, the contract, device bridges and signing). An audit found
duplicated logic, a desktop shell that only exists for Linux, and one design written down three times. This spec
removes the duplication, fixes the layering so that a feature is written once, and makes the Wails shell
multiplatform by the same rules the KMP project follows (common code first, a thin platform layer, thin app
entry points). It changes structure, not behaviour. The decisions are in
[ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md); the layout is in
[`client-code-sharing`](../architecture/client-code-sharing.md).

## Audit (what is duplicated or coupled today)

| # | Finding | Evidence |
|---|---|---|
| F1 | **The hub-start contract is parsed three times**, in Go, in Tauri (Rust) and in GPUI (Rust). INK-54 changed the line (`shell api at unix://…`); the two Rust shells still parse `browser panel at …` and are silently broken. | `desktop/wails/cmd/agentink/hub_linux.go` `shellSocket`, `desktop/tauri/src/main.rs:39`, `desktop/gpui/src/lib.rs:5` |
| F2 | **The Wails shell is Linux-only by construction.** 4 of its 13 non-test files carry `_linux`; supervision uses `Pdeathsig` and `SIGTERM`, the WebView tweaks use cgo against GTK 4 and WebKitGTK. There is no macOS or Windows shell, although ADR 0055 makes Wails the default application and the mobile plan needs the same code on tablets. | `hub_linux.go`, `main_linux.go`, `fluidui_linux.go`, `webkit_linux.go` |
| F3 | **Platform-neutral logic sits in one `main` package** (1,443 lines): answer delivery, the inbox bridge, the MCP proxy and its tests, hub supervision. A tablet shell or a second window cannot reuse it without copying. | `desktop/wails/cmd/agentink/{answer,inbox,mcp,mcpproxy}.go` |
| F4 | **One design, three sources.** The "Leśny zielnik" tokens are 114 custom properties in `desktop/ui/assets/styles/00-tokens.css`, ~64 colour literals in `AgentInkTheme.kt` (345 lines) and a hand-written `AgentInkTheme.swift`. They drift. | `00-tokens.css`, `mobile/android/ui/components/…/AgentInkTheme.kt`, `mobile/ios/Packages/…/AgentInkTheme.swift` |
| F5 | **Two UIs for the same screens.** The native Compose draft (about 3.5k Kotlin lines: shell, navigation, six draft views) and SwiftUI draft (312 lines) re-implement what the 77k-line web UI already is. ADR 0061 already chose one UI; the drafts are reference material and will rot. | `DraftTabletViews.kt`, `TabletShell.kt`, `TabletNavigation.kt`, `ios/Packages/…` |
| F6 | **The navigation model exists three times** (web UI, Compose, SwiftUI): groups Work/Realm/Resources plus Settings, window classes 600/840/1200 dp. | `TabletDestinations.kt`, `TabletWindowClass.kt`, `desktop/ui/assets/…` |
| F7 | **The hub contract is tested on one side only.** `contracts/*.schema.json` are validated by Go tests; the Kotlin `HubClient` and the shell proxy are not checked against the same fixtures. | `contracts/contracts_test.go`, `HubClientTest` |
| F8 | **Platform glue is mixed with logic inside Kotlin `core`:** the `linuxMain` source set exists only so Gradle can test on Linux; the real targets are Android and Apple. Fine, but undocumented, and `SwiftFacade.kt` lives in `commonMain`. | `core/src/*Main`, `SwiftFacade.kt` |

## What

1. **A Wails-free Go shell library** `desktop/shell/` in the main module, built from today's `cmd/agentink`
   code: hub supervision (start, readiness, stop), the connection profile, `uiserver`, answer delivery, the
   inbox bridge, the MCP proxy. It imports no Wails, GTK or cgo. Only the platform layer and the window code stay in
   `desktop/wails`.
2. **A platform layer per OS behind one small interface** (`Platform`: child-process lifetime, signals, data
   directory, WebView tweaks), implemented in `platform_linux.go`, `platform_darwin.go`, `platform_windows.go`
   (plus a stub for tests). No file name suffix outside this layer.
3. **One hub-start contract**, defined once as a Go function and a JSON line (`{"event":"ready","shell_socket":"…"}`)
   written by the hub, with the old text lines kept for one release. Tauri and GPUI either consume it or are
   retired (Q3).
4. **One design source.** `desktop/ui/assets/styles/00-tokens.css` stays the source; a generator (`just
   tokens`) emits `AgentInkTokens.kt` and `AgentInkTokens.swift` from it, checked in, with a test that fails when
   they are stale. The native themes keep only what the e-ink bridge needs.
5. **One UI.** The native draft screens are retired once the tablet wrapper hosts the web UI (INK-62 spike);
   until then they stay frozen and are not extended. The navigation model becomes data
   (`contracts/navigation.json`) read by the web UI and by any native chrome.
6. **One contract, tested from both sides.** Shared fixtures under `contracts/examples/` are loaded by Go tests
   and by Kotlin `commonTest` (`HubClient`), so a schema change breaks both.
7. **KMP layering rules written down and enforced** (ADR 0062): `core` has no UI, platform code only in
   `expect/actual` files, app modules only wire.

## Constraints

- Behaviour and wire formats stay the same; `just gate`, `just web-test` and `just mobile-check` stay green at
  every step.
- ADR 0003 provenance, ADR 0055 (GPUI and Tauri build on request only; no aggregate recipe may call them).
- The shell library must stay free of Wails and cgo, so the tablet wrapper (Wails mobile or a native wrapper) can
  import it, and `go test ./...` of the main module needs no GTK.
- No new runtime dependency without an ADR and an `ACKNOWLEDGMENTS.md` entry.
- macOS and Windows shells cannot be built or run on the Linux dev host: they are compiled with
  `GOOS`/`GOARCH` cross-checks (`go vet`, `go build`) and the owner tests them on real machines (Q4).
- Strict CSP stays; no token ever enters JavaScript (ADR 0058).

## Out of scope

- Rewriting the web UI, the hub API, or the BOOX bridge.
- Deciding the tablet wrapper (INK-62) beyond making its shared parts importable.
- Release packaging for macOS and Windows ([ADR 0056](../adr/0056-linux-release-packages-ship-the-wails-application.md) follow-up).
- Porting the FluidUI experiment (Linux, GTK only; it stays behind its build tag and flag).

## Clarify

One round, recommended answer first. Unanswered questions are read as the recommended answer.

### Q1. Gdzie ma mieszkać współdzielony kod powłoki?
- **A (zalecane):** `desktop/shell/` w głównym module, bez Wails i cgo; `desktop/wails` importuje go przez `replace` (jak teraz `uiserver`).
- B: osobny moduł Go `desktop/shell` z własnym `go.mod`.
- C: zostaje w `desktop/wails`, kafelek tabletu go kopiuje.

### Q2. Jak jednoczymy motyw (F4)?
- **A (zalecane):** `00-tokens.css` jest źródłem; generator emituje tokeny Kotlin i Swift, test pilnuje świeżości.
- B: osobny `design/tokens.json` jako źródło, z którego generujemy CSS, Kotlin i Swift.
- C: zostawić trzy ręczne kopie.

### Q3. Co z Tauri i GPUI (F1)?
- **A (zalecane):** zamrożone; naprawiamy tylko parsowanie linii startowej przez wspólny kontrakt albo oznaczamy jako niewspierane w `desktop/README`, bez nowych funkcji.
- B: usunąć oba z drzewa.
- C: pełne wsparcie obu (kosztowne: UI i supervision w Rust).

### Q4. Kto sprawdza macOS i Windows?
- **A (zalecane):** agent robi kompilację krzyżową (`GOOS=darwin|windows go vet/build`) i testy jednostkowe bez UI; właściciel odpala aplikację na swoich maszynach.
- B: dopiero po skonfigurowaniu runnerów CI dla macOS i Windows.
- C: tylko Linux na razie, macOS/Windows po tablecie.

### Q5. Co z natywnymi ekranami roboczymi (F5, F6)?
- **A (zalecane):** zamrozić teraz, usunąć po spike'u INK-62 i działającym wrapperze; nawigacja jako dane już teraz.
- B: usunąć od razu.
- C: rozwijać dalej obok UI webowego.

## Plan

1. ✅ **Contract first (F1, F7).** Hub writes `{"event":"ready",…}`; `desktop/shell/hubstart` parses both forms;
   shared fixtures in `contracts/examples/`; Go and Kotlin tests read them. Tauri/GPUI per Q3.
2. ✅ **Extract the library (F3).** Move `answer`, `inbox`, `mcp`, `mcpproxy`, supervision and `uiserver` to
   `desktop/shell/…` with their tests, one package at a time, keeping `cmd/agentink` building after each move.
3. ✅ **Platform layer (F2).** Define `Platform`, port Linux behind it unchanged, add darwin and windows files
   (process group or job object, graceful stop, data directory), cross-compile checks in a `just
   shell-crosscheck` recipe. No behaviour change on Linux.
4. ✅ **Design tokens (F4).** Generator, generated `AgentInkTokens.kt`/`.swift`, freshness test, `just tokens`
   in `just gate` and `just mobile-check`.
5. ◐ **Navigation as data (F6).** (contract and conformance tests done; the web UI is checked against it, not yet generated from it) `contracts/navigation.json`, loaded by the web UI; Kotlin and Swift read the same file
   until the native chrome is gone.
6. ✅ **KMP layering (F8).** `SwiftFacade` moves to `appleMain`; a Gradle check forbids UI dependencies in `core`
   and platform imports in `commonMain`; layering note in the runbook.
7. ⏸ **Retire the drafts (F5)** (frozen; waits for INK-62) after INK-62, per Q5.
8. **Docs and ADR status.** `client-code-sharing` note, `docs/development/` runbook, `desktop/README`.

## Gate rows

| Row | Check |
|---|---|
| G1 | `just gate`, `just web-test`, `just mobile-check` green after every step |
| G2 | `go list -deps ./desktop/shell/...` shows no Wails, GTK or cgo package |
| G3 | `GOOS=darwin go build ./desktop/shell/... && GOOS=windows go build ./desktop/shell/...` pass |
| G4 | `just tokens` leaves no diff; the freshness test fails on a doctored token |
| G5 | Kotlin `HubClientTest` and Go contract tests read the same `contracts/examples/` fixtures |
| G6 | `.bin/desktop/agentink` on Linux behaves as before (window, SSE, answer delivery, inbox) |
| G7 | No new copy of the hub-start parser (`grep -rn "shell api at\|browser panel at"` finds one Go owner and the hub's writer) |

## Log

- 2026-12-27 — opened at the analyst step with ADR 0062 and the architecture note (docs only, no code). The
  audit numbers come from `wc -l`, `grep` and the directory listings of the INK-54 and mobile worktrees.
- 2026-12-27 — implementation started on `feat/ink-64-client-code-sharing` (from `feat/ink-54-ui-in-shell`). The owner gave no
  Clarify answers; the recommended answers were used: Q1-A (`desktop/shell/` in the main module), Q2-A (tokens generated from
  `00-tokens.css`), Q3-A (Tauri and GPUI frozen and marked unsupported in `desktop/README.md`, not built), Q4-A (macOS and
  Windows are cross-compiled only; the owner runs them), Q5-A (native draft screens frozen, not deleted).
- 2026-12-27 — steps 1–3 done. The hub writes `{"event":"ready","shell_socket":...}` plus the legacy line; `hubstart` is the only
  parser, tested on `contracts/examples/hub-ready/cases.json`. Moved out of `desktop/wails` into `desktop/shell/`: `uiserver`,
  `hubclient` (answer, inbox, `PollInbox`), `mcpdev` (MCP decision and CSP proxy), `supervisor` (hub start/stop) and `platform`
  (`Platform` interface with Linux, macOS, Windows, generic and Stub implementations). `desktop/wails` now has one neutral
  `main.go`, `panel_linux.go` (GTK) and `panel_other.go`. `just shell-crosscheck` (in `just gate`) builds and vets the library
  for darwin and windows (amd64, arm64) and the Wails app for windows; macOS Wails needs cgo and was not built here. The Windows
  job object and CTRL_BREAK stop use `golang.org/x/sys/windows` (already in `go.mod`, now direct) and are unverified on a real
  Windows machine. The moved code is now linted by the main module (it was not before) and is clean.
- 2026-12-27 — steps 4–6 done. `internal/platform/designtokens` + `cmd/tokensgen` + `just tokens` generate
  `contracts/tokens/AgentInkTokens.{kt,swift}` and the mobile copies from `00-tokens.css` (hex `-l`/`-d` tokens only); a Go
  freshness test fails when they are stale. Switching the Compose palette to the tokens exposed one drifted colour
  (`GameStrong` was `#9A6708`, the CSS says `--gold-deep` `#8B5A08`); the CSS wins. `Accent` and `ReaderDesk` have no CSS token and
  stay by hand. `contracts/navigation.json` holds groups, destinations, shortcuts and window classes; `contracts/navigation_test.go`
  ties every destination to a real `data-view` of the web UI, and the Android `NavigationContractTest` ties the Compose catalog to the
  same file. Deviation: the web UI does not yet *load* the file at runtime (its navigation is static HTML with different shortcut
  numbers: Village is 1 on the desktop, Inbox is 1 on tablets); it is checked, not generated. The shared fixtures
  `contracts/examples/hub-ready` and `hub-status` are read by Go tests; Kotlin decodes `hub-status` in `HubContractFixtureTest`
  (there is no Kotlin consumer of the readiness line, so `hub-ready` is Go only). `SwiftFacade.kt` moved to `appleMain`; the Gradle task
  `:core:checkCoreLayering` fails the build on platform imports in `commonMain` or UI/Android dependencies in `core`, and runs before
  every test task. The Apple side could not be compiled on this Linux host (SwiftPM, `appleMain` and the xcframework need macOS).
