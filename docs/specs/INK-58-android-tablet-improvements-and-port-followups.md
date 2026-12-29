---
id: INK-58
title: Android tablet improvements and unbrainrot port follow-ups
step: backlog
status: todo
mode: session
level: medium
branch: main
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-58, step/backlog, branch/main, status/todo, area/mobile, area/android, area/tablet]
---
<!-- spec-card -->

# INK-58 — Android tablet improvements and unbrainrot port follow-ups

## Summary
Track concrete Android tablet (`>= 7"` / `sw600dp+`) engineering, UX, security, and
e-ink polish improvements identified while porting the KMP/Android foundation
([INK-56](archive/INK-56-kmp-android-ios-client-foundation.md), [ADR 0059](../adr/0059-kmp-android-ios-client-foundation.md))
and building the initial tablet shell showcase
([INK-57](archive/INK-57-tablet-navigation-menu-and-shell-draft.md), [ADR 0060](../adr/0060-tablet-only-adaptive-navigation-shell.md))
from `unbrainrot-app` into AgentInk.

## Why
`INK-56` and `INK-57` intentionally prioritized a clean, decoupled build foundation and an
interactive visual showcase of the tablet skeleton and flow. Several production-readiness,
Android Large-Screen ergonomics, security, and e-ink items were either deferred or surfaced
during porting and live 10-inch emulator verification. Capturing them in one backlog ticket
prevents drift and lets the owner prioritize or split them cleanly into implementation slices.

## Improvement Backlog

### 1. Live `inkd` Integration & Persistence
- Wire `:androidApp` views (`Inbox`, `Board`, `Missions`, `Orders`, `Village`, `World Map`, `Scout`, `Knowledge`, `Plans`, `Settings`) to `:shared` `HubClient` HTTP + SSE endpoints instead of local draft fixtures.
- Add hub pairing flow (QR code scan from browser panel + manual URL fallback) and persist hub endpoint, appearance (`Light` / `Night` / `EInkMonochrome`), dock side (`Left` / `Right`), and per-orientation drawer preference locally (`androidx.sqlite:sqlite-bundled` or DataStore).
- Replace broad `android:usesCleartextTraffic="true"` in `mobile/androidApp/src/main/AndroidManifest.xml` with an explicit `res/xml/network_security_config.xml` scoping cleartext strictly to loopback / local network / Tailscale hosts (as in `unbrainrot-app`).

### 2. Android Large-Screen & Tablet Ergonomics (`>= 7"`, `sw600dp+`)
- **Draggable two-pane divider (`AdaptiveSplit`):** upgrade `AdaptiveTwoPane` from fixed 38%/42% weights to an interactive split handle with 35% / 50% / 65% presets, drag gesture, and TalkBack `ProgressBarRangeInfo` actions (from `unbrainrot-app`'s `TabletComponents.kt`).
- **Edge-swipe reveal on `ZenRailGrip`:** add `detectHorizontalDragGestures` + `systemGestureExclusion` so users can swipe the tucked rail out smoothly with a finger while preventing accidental triggers with a stylus (`fingerWrites` / `PointerType.Stylus` awareness).
- **Per-orientation drawer memory:** remember manual rail/drawer collapse state separately for portrait and landscape orientations.
- **Multi-window & keyboard polish:** verify split-screen / resizeable multi-window transitions, add full hardware keyboard focus traversal + shortcut cheat sheet (`?`), and support launching secondary windows on large tablets (`>= 1200dp`).
- **Motion & e-ink discipline:** respect Android `ANIMATOR_DURATION_SCALE` (`rememberMotionAllowed()`) and wire `:providers:onyx` refresh modes (`OnyxRefreshController`) to real BOOX SDK hooks when stylus/handwriting decision review is added.

### 3. Visual Polish, Theming & Localization
- **Adaptive launcher icon & splash screen:** replace the default Android placeholder icon with a clean-room botanical sprig adaptive icon (`mipmap-anydpi-v26`) and parchment `androidx.core:core-splashscreen` so cold launch matches "Leśny zielnik" immediately.
- **Resource externalization & i18n (`EN | PL`):** move inline Polish UI strings in `DraftTabletViews.kt`, `TabletDestinations.kt`, `TabletNavigation.kt`, and `TabletShell.kt` into `res/values/strings.xml` and `res/values-pl/strings.xml`, with an in-app language selector strictly inside `Settings` (per `DESIGN.md`).
- **Automated contrast verification:** add a unit test (like `unbrainrot-app`'s `NightParchmentContrastTest`) asserting WCAG AA contrast ratios (`>= 4.5:1` text, `>= 3:1` UI graphics) across `Light`, `Night`, and `EInkMonochrome` palettes.
- **Worlds support (ADR 0029):** allow optional `forest` / `edo` / `rome` token packs in `:ui:components` while keeping `EInkMonochrome` flat and authoritative on e-ink devices.

### 4. Build, Testing & iPad Parity Follow-ups
- **Android Lint & Gradle 10 readiness:** add `:androidApp:lintDebug` and `:ui:components:lintDebug` to `just mobile-android-test`, and resolve remaining Gradle deprecation warnings (`--warning-mode all`).
- **Visual regression tests:** add deterministic Robolectric screenshot / bounds checks for 7" (`600×960dp`), 10" (`960×640dp`), and 13" (`1280×800dp`) in Light, Night, and E-Ink Monochrome modes.
- **iPad SwiftUI parity (`mobile/ios/`), set aside by the owner on 2026-12-29:** port the `INK-57` 10-destination adaptive tablet shell to `mobile/ios/Packages/AgentInk/Sources/UIComponents/` and verify `INK-56`'s `G5` (`just mobile-ios-build`, never run) on a Mac with Xcode and XcodeGen.

## Plan
*(To be prioritized and split by the owner before moving to `architect`.)*

## Direction (2026-12-27)

[ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md) makes the
web UI the tablet UI, so this backlog is re-sorted rather than discarded:

- **Moves to the web UI (`desktop/ui`, [INK-54](INK-54-desktop-shell-owns-the-ui.md)):** the three navigation
  groups (Work, Realm, Resources) with Settings pinned at the bottom, the 600, 840 and 1200 dp width classes, a
  draggable two-pane divider, per-orientation drawer memory, Zen mode, the e-ink theme, the automated WCAG AA
  contrast test on every theme's tokens, `EN | PL` strings, motion discipline, visual regression at 7, 10 and
  13 inches.
- **Stays native (`mobile/`):** the BOOX refresh and stylus bridge (`:providers:onyx`) behind an allow-listed
  JavaScript bridge, the pairing and connection check with `HubClient`, the network security config scoped to
  loopback, local network and Tailscale instead of global cleartext, the adaptive launcher icon and splash, the
  Android lint and Gradle 10 readiness items, and WebView privacy (no persistent cache, cookies or credentials
  on Apple).
- **Dropped as product work:** wiring the Compose views to live data and the iPad SwiftUI parity port. The native
  views remain a reference draft.
- **Blocked by:** the authenticated remote listener and SSE resume (INK-59, INK-60); the hub accepts no bearer
  token today.

## Log
- 2026-12-24 — spec opened in Backlog to track Android tablet improvements and `unbrainrot-app` port follow-ups after INK-56 and INK-57
- 2026-12-27 — imported from `upstream/feat/ink-49-50-mobile-tablet-shell` and renumbered from INK-51 (the number was already used here); ADR 0043 and 0044 became 0059 and 0060.
- 2026-12-29 11:35 — from INK-56: G5, the iPad build (`just mobile-ios-build`), never run; owner: "bez instalacji, na razie ipad omijamy"
