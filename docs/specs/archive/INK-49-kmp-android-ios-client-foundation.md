---
id: INK-49
title: Kotlin Multiplatform, Android, and iOS client foundation
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
created: 2026-12-24
updated: 2026-12-29
tags: [spec/INK-49, step/done, branch/main, status/done, area/mobile, area/kmp, area/android, area/ios]
---
<!-- spec-card -->

# INK-49 — Kotlin Multiplatform, Android, and iOS client foundation

## Summary
A clean Kotlin Multiplatform, Android and iPad foundation for native AgentInk clients under `mobile/`,
taken from the proven setup of `unbrainrot-app` with no build coupling to it. One Gradle build, a shared
core that reads `inkd`'s status, and native UI per platform (Compose and SwiftUI). The iPad app itself was
never built: the owner sets the iPad aside for now, and that check goes to INK-51.

## Shipped
- `a7239bb` feat(mobile): KMP/Android/iOS foundation and >=7" Android tablet shell draft (INK-49, INK-50)
- On the branch `feat/ink-49-50-mobile-tablet-shell`, GitLab MR !1, not merged into `main` at the close.
- CI: none.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | KMP `:shared`: `checkSwiftErrors`, `commonTest` (Android JVM and macOS native), Darwin `PrivateRequestsTest` | local | `just mobile-shared-test` | ✅ `BUILD SUCCESSFUL`, 2026-12-24; again on `988ee49`, 2026-12-29 |
| G2 | Android unit tests of all five modules and the debug APK | local | `just mobile-android-test` | ✅ `BUILD SUCCESSFUL`, 2026-12-24; again on `988ee49`, 2026-12-29 |
| G3 | `Shared.xcframework` (macOS slice) used by SwiftPM's `swift test` | local | `just mobile-ios-test` | ✅ 6 of 6 tests, 2026-12-24; again on `988ee49`, 2026-12-29 |
| G4 | The repository's own gate stays green | local | `just gate` | ✅ 2026-12-24; its parts (tests, lint, provenance) again on `988ee49`, 2026-12-29 |
| G5 | The iPad app builds for the Simulator | a Mac with Xcode and XcodeGen | `just mobile-ios-build` | ⏭ not run — "bez instalacji, na razie ipad omijamy" (owner), 2026-12-29 |

## Decisions
- Q1 Where it lives → top-level `mobile/` with one Gradle build · [ADR 0043](../../adr/0043-kmp-android-ios-client-foundation.md)
- Q2 How much shared code → a thin, tested `inkd` status client, no offline store yet · ADR 0043
- Q3 Devices → `minSdk = 35`, iPad only, BOOX and MuPDF repositories ready (against the recommendation) · ADR 0043
- Q4 UI and names → Compose and SwiftUI, `dev.agentink.*` · ADR 0043
- 2026-12-29 Close without the iPad build and without installing Xcode → G5 moves to INK-51

## Open
- G5, the iPad build, never run anywhere → [INK-51](../INK-51-android-tablet-improvements-and-port-followups.md), section 4
- The merge of MR !1 → the owner

Working notes: `git show a7239bb:docs/specs/INK-49-kmp-android-ios-client-foundation.md`

## Log
- 2026-12-24 — spec opened on `main` (workflow: `spec-flow-lean`, level: `high` — new build toolchain, dependencies, and monorepo layout amending ADR 0002 & clarifying ADR 0011)
- 2026-12-24 13:56 — discovery complete; 4 architectural decisions sent to Inbox (ink49-r1)
- 2026-12-24 14:02 — Clarify ink49-r1 confirmed (Q1=A, Q2=A, Q3=B, Q4=A); ADR 0043, architecture note, and plan written
- 2026-12-24 14:07 — level medium — owner: medium, high not needed
- 2026-12-24 14:20 — G1-G4 green (mobile-shared-test, mobile-android-test, mobile-ios-test, just gate); G5 (just mobile-ios-build) awaits full Xcode.app + xcodegen host
- 2026-12-29 11:31 — closed; G5 (iPad build) not run, moved to INK-51 — owner: "bez instalacji, na razie ipad omijamy"
