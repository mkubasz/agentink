---
status: accepted
date: 2026-12-28
---

# 0062 — One client core per technology, thin platform layers, one design source

- **Spec:** [INK-64](../specs/INK-64-share-client-code-across-desktop-and-mobile.md) · **Builds on:** [ADR 0055](0055-wails-is-the-default-desktop-application.md), [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md), [ADR 0059](0059-kmp-android-ios-client-foundation.md), [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md)

## Context
The clients are built with two technologies: Wails with a WebView (the desktop, and perhaps tablets) and Kotlin
Multiplatform (the tablet contract, device bridges and signing). The audit in INK-64 found the hub-start line
parsed in three languages, a Wails shell whose platform-neutral logic is trapped in a Linux-only `main` package,
the design tokens written three times, and two native UI drafts that duplicate the web UI. Both technologies
already have a mechanism for sharing code (Go packages and build tags; Kotlin source sets and `expect/actual`),
but nothing says where logic may live.

## Decision
1. **Two cores, one rule.** Each technology has exactly one platform-neutral core: Go `desktop/shell/` for the Wails
   line, Kotlin `mobile/core` for the KMP line. Logic is written in the core first; a platform layer exists only
   for what the OS forces (child processes and signals, data directories, WebView tuning, HTTP engine, secure
   storage, device bridges).
2. **The Wails core imports no Wails and no cgo.** It sits in the main module so that `go test ./...` runs
   without GTK, and so a tablet wrapper can import it. `desktop/wails` holds the windows, the `Platform`
   implementations (`platform_linux|darwin|windows.go`) and `main`.
3. **The platform layer is one interface per concern**, selected by build tags or `expect/actual`, never by
   scattering `_linux` suffixes through feature code. A feature file that needs `GOOS` is a defect.
4. **One design source:** `desktop/ui/assets/styles/00-tokens.css`. Kotlin and Swift tokens are generated from
   it and checked in; a test fails when they are stale. Native code does not define colours by hand.
5. **One UI, one navigation model.** The web UI is the UI on every shell (ADR 0061). The navigation model is data
   (`contracts/navigation.json`). Native screens are frozen and removed after the tablet wrapper is decided; no new
   native screen is written for something the web UI shows.
6. **One contract, two test suites.** Hub wire formats are defined by `contracts/` and exercised by shared
   fixtures from Go and from Kotlin `commonTest`. The hub announces its readiness as one JSON line parsed by one
   Go function; other shells either consume the same line or are retired.
7. **KMP layering is enforced by the build:** `core` has no UI dependency, `commonMain` has no platform import,
   app modules only compose.
8. **Wails shells target Linux, macOS and Windows with the same core**; platform parity is checked by
   cross-compilation on the Linux host and by the owner on real machines.

## Status
Accepted 2026-12-28 on the INK-64 gate rows G1–G7 (see the spec). Built as decided, with two parts partial:
`contracts/navigation.json` is checked against the web UI and the Compose catalog but the web UI does not load it, and
the Windows and macOS platform files are cross-compiled only. Tauri and GPUI were marked unsupported, not ported.

## Consequences
- A change to supervision, answer delivery or the proxy is made once and tested without a display.
- Adding macOS and Windows means writing two small platform files, not copying the shell.
- The tablet wrapper reuses the shell core whichever way INK-62 goes (Wails mobile or a native wrapper).
- Generated token files appear in the tree and need `just tokens` when the CSS changes.
- Tauri and GPUI either follow the shared readiness contract or are marked unsupported; they stay build-on-request (ADR 0055).
- The Windows platform file uses `golang.org/x/sys/windows` for the kill-on-close job object; the module was already in `go.mod` (indirect, BSD-3-Clause, listed in `ACKNOWLEDGMENTS.md`) and is now a direct dependency.
- One-time cost: moving about 1,400 lines and adding the cross-compile recipe.

## Alternatives considered
- **Leave the shell as it is and copy it for macOS and Windows:** three diverging copies; rejected.
- **A separate Go module for the shell core:** cleaner boundary, but a second `go.mod`, a second tidy and a second lint run for code the main module already compiles; kept as an option if a consumer outside the repository appears.
- **One cross-technology UI framework (Compose Multiplatform for desktop and tablets):** would replace the 77k-line web UI; rejected by ADR 0061.
- **Tokens from a neutral `tokens.json`:** purer, but the CSS is already the production source and has the most consumers; revisit if a fourth consumer appears.
