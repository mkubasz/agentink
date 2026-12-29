---
id: INK-56
title: Kotlin Multiplatform, Android, and iOS client foundation
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
created: 2026-12-24
updated: 2026-12-29
tags: [spec/INK-56, step/done, branch/main, status/done, area/mobile, area/kmp, area/android, area/ios]
---
<!-- spec-card -->

# INK-56 — Kotlin Multiplatform, Android, and iOS client foundation

## Summary
A clean Kotlin Multiplatform, Android and iPad foundation for native AgentInk clients under `mobile/`,
taken from the proven setup of `unbrainrot-app` with no build coupling to it. One Gradle build, a shared
core that reads `agentinkd`'s status, and native UI per platform (Compose and SwiftUI). The iPad app itself
was never built: the owner set the iPad aside for now, and that check moved to INK-58.

## Shipped
- `a7239bb` feat(mobile): KMP/Android/iOS foundation and >=7" Android tablet shell draft (originally `INK-49`, renumbered to `INK-56` on `develop`)
- Reorganized under `mobile/{core,android,ios}` per [ADR 0061](../../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md) and [ADR 0062](../../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md).
- CI: none.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | KMP `:core`: `checkSwiftErrors`, `commonTest` (Android JVM and macOS native), Darwin `PrivateRequestsTest` | local | `just mobile-shared-test` | ✅ `BUILD SUCCESSFUL`, 2026-12-24; again on `988ee49`, 2026-12-29 (and Pop!_OS Linux, 2026-12-27) |
| G2 | Android unit tests of all five modules and the debug APK | local | `just mobile-android-test` | ✅ `BUILD SUCCESSFUL`, 2026-12-24; again on `988ee49`, 2026-12-29 (and Pop!_OS Linux, 2026-12-27) |
| G3 | `Shared.xcframework` (macOS slice) used by SwiftPM's `swift test` | local | `just mobile-ios-test` | ✅ 6 of 6 tests, 2026-12-24; again on `988ee49`, 2026-12-29 |
| G4 | The repository's own gate stays green | local | `just gate` | ✅ 2026-12-24; its parts (tests, lint, provenance) again on `988ee49`, 2026-12-29 |
| G5 | The iPad app builds for the Simulator | a Mac with Xcode and XcodeGen | `just mobile-ios-build` | ⏭ not run — "bez instalacji, na razie ipad omijamy" (owner), 2026-12-29 |

## Decisions
- Q1 Where it lives → top-level `mobile/` with one Gradle build · [ADR 0059](../../adr/0059-kmp-android-ios-client-foundation.md)
- Q2 How much shared code → a thin, tested `agentinkd` status client, no offline store yet · ADR 0059
- Q3 Devices → `minSdk = 35`, iPad only, BOOX and MuPDF repositories ready (against the recommendation) · ADR 0059
- Q4 UI and names → Compose and SwiftUI, `dev.agentink.*` · ADR 0059
- 2026-12-27 Direction updated under [ADR 0061](../../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md): tablets host the shared web UI; `mobile/` keeps the typed KMP core (`:core`) and native device bridges (`:providers:*`), while the Compose/SwiftUI shells stay as reference drafts.
- 2026-12-29 Close without the iPad build and without installing Xcode → G5 moves to [INK-58](../INK-58-android-tablet-improvements-and-port-followups.md)

## Open
- G5, the iPad build, never run anywhere → [INK-58](../INK-58-android-tablet-improvements-and-port-followups.md), section 4

Working notes: `git show a7239bb:docs/specs/INK-49-kmp-android-ios-client-foundation.md`

## Log
- 2026-12-24 — spec opened on `main` (workflow: `spec-flow-lean`, level: `high` — new build toolchain, dependencies, and monorepo layout amending ADR 0002 & clarifying ADR 0011)
- 2026-12-24 13:56 — discovery complete; 4 architectural decisions sent to Inbox (ink49-r1)
- 2026-12-24 14:02 — Clarify ink49-r1 confirmed (Q1=A, Q2=A, Q3=B, Q4=A); ADR 0059, architecture note, and plan written
- 2026-12-24 14:07 — level medium — owner: medium, high not needed
- 2026-12-24 14:20 — G1-G4 green (mobile-shared-test, mobile-android-test, mobile-ios-test, just gate); G5 (just mobile-ios-build) awaits full Xcode.app + xcodegen host
- 2026-12-27 — imported from `upstream/feat/ink-49-50-mobile-tablet-shell` and renumbered from INK-49 (the number was already used here); ADR 0043 and 0044 became 0059 and 0060.
- 2026-12-27 — verified on Pop!_OS (Linux x86_64, JBR 25, SDK platform 37.2): `just mobile-shared-test` (5 tests, 0 failed), `just mobile-android-test` (21 tests, 0 failed, debug APK built), tablet AVD 2560x1600 at 320 dpi (1280x800 dp), install and launch of `dev.agentink.mobile`, screenshot of the Large layout. Runbook: `docs/development/android-tablet-cycle/README.md`.
- 2026-12-29 11:31 — closed; G5 (iPad build) not run, moved to INK-58 — owner: "bez instalacji, na razie ipad omijamy"
- 2026-12-29 — archived via INK-70 alignment (with `HubClient.isLive()` Bearer auth fix A15)
