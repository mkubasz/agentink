---
id: INK-57
title: Tablet navigation menu and adaptive shell draft (7-inch and larger)
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-57, step/done, branch/main, status/done, area/mobile, area/ui, area/tablet]
---
<!-- spec-card -->

# INK-57 — Tablet navigation menu and adaptive shell draft (7-inch and larger)

## Summary
Design and build an interactive tablet-first navigation menu and adaptive workspace shell draft
for AgentInk under `mobile/`, combining proven tablet/e-ink navigation primitives from
`unbrainrot-app` (`TabletNavigationRail`, tuckable edge handle for focus/Zen mode,
"Leśny zielnik" parchment/night/e-ink monochrome appearances, Vollkorn + Nunito typography,
dotted rules, left/right dock ergonomics) with AgentInk's existing hub views and visual language
(`internal/web/assets/index.html`, `DESIGN.md`), tailored specifically to **tablets 7 inches
and larger (`smallestWidth >= 600dp`)** following Android Large-Screen / Material 3 Adaptive
guidelines.
Architecture: updates [`mobile-kmp-foundation.md`](../../architecture/mobile-kmp-foundation.md) ·
Decision: [ADR 0060](../../adr/0060-tablet-only-adaptive-navigation-shell.md) (`proposed`).

## Why
[INK-56](../INK-56-kmp-android-ios-client-foundation.md) established the KMP, Android, and iPad
build foundation, but `MainActivity` and `RootView` currently render only a single static
`HubStatusCard`. Before wiring live `inkd` feature slices (Inbox, Quest Board, Missions,
Village, Settings), we need a coherent, ergonomic tablet navigation shell and interactive UI
draft sized strictly for tablets `>= 7"` (`600dp+` — from 7"–8" BOOX / iPad mini up to 13.3"
BOOX Tab X C / iPad Pro), avoiding phone-first compromises.

## Discovery (from `unbrainrot-app` & AgentInk web panel)
- **From `unbrainrot-app` (`TabletNavigation.kt`, `PairedTabletHome.kt`, `TabletComponents.kt`, `WorkspaceAppearance.kt`, `DemoNavigation.swift`):**
  - Left vertical navigation rail with the 96×24 botanical sprig at top, 26dp hand-drawn vector icons, label below, `minHeight = 64dp`, sage active container (`secondaryContainer`) + 3dp moss left indicator bar (`primary`), separated by a crisp 1dp `VerticalDivider` (zero drop shadows).
  - Tuckable rail in focus/reading mode (`RailGrip` on the edge + swipe/tap to reveal + `BackHandler` to dismiss), directly matching AgentInk's Zen Mode concept.
  - Three explicit appearance modes: Light Parchment (default per `DESIGN.md`), Night Parchment (opt-in), and E-Ink Monochrome (`embedded = true`, white/black/grayscale with zero color dependency and grayscale illustration filter).
  - Left/Right dock preference (`ToolbarDock`), `DottedRule` separators, 48dp+ touch targets, `Vollkorn` headings + `Nunito` body/labels (SIL OFL fonts already bundled in this repo under `internal/pages/domain/fonts/`).
- **From AgentInk (`internal/web/assets/index.html`, `internal/web/assets/styles/01-shell.css`, `DESIGN.md`):**
  - 10 primary destinations in `.rpg-rail` separated by dotted dividers:
    - Realm: `Village`, `World Map`
    - Work: `Missions` (count badge), `Inbox` (count badge), `Board`, `Orders` (count badge)
    - Resources: `Scout` (count badge), `Knowledge`, `Plans`
    - Pinned footer: `Settings`
  - Original clean-room 48×48 botanical vector SVGs (`ub-svg`) and sprig (`ub-sprig`) already exist in `internal/web/assets/index.html` and can be converted cleanly into Android Vector Drawables (and SwiftUI paths if iPad draft is included).
  - Top context bar actions: project scope selector, hub connection status pill (`live`/`reconnecting`/`offline`), quick jump/search, Zen mode toggle, and lavender (`#56467F`) Estate Steward button.
- **Android Large-Screen / Tablet Design Guidelines (`>= 7"` / `sw600dp+`):**
  - Enforce tablet-only support in `AndroidManifest.xml` (`<supports-screens android:smallScreens="false" android:normalScreens="false" android:largeScreens="true" android:xlargeScreens="true" android:requiresSmallestWidthDp="600" />`, `android:resizeableActivity="true"`, `configChanges`).
  - Canonical Material 3 tablet window width classes (`>= 600dp` only):
    - **Medium (`600dp – 839dp`, 7"–8" tablets):** compact vertical Navigation Rail + single-pane workspace (avoiding cramped 10-item bottom bars).
    - **Expanded (`840dp – 1199dp`, 10"–11" tablets):** Navigation Rail + adaptive 2-pane (`List + Detail` or `Primary + Inspector`) workspace.
    - **Large / Extra-Large (`>= 1200dp`, 12"–13.3" tablets landscape):** expandable Permanent Navigation Drawer (`~232dp`) or compact rail toggle + generous 2-pane workspace.

## Clarify

### Q1. Adaptive tablet navigation layout across 7"+ screen widths (`>= 600dp`)
How should the tablet menu adapt between 7"–8" (`600–839dp`), 10"–11" (`840–1199dp`), and 12"–13.3" (`>= 1200dp`) tablets?
- **A (Recommended):** Android Material 3 Adaptive Rail + Expandable Drawer: compact vertical Navigation Rail (`~92dp`) on 7"–8" (`600–839dp`, single-pane content) and 10"–11" (`840–1199dp`, 2-pane List-Detail), expandable into a permanent side drawer (`~232dp` with group headers and inline badges) on `>= 1200dp` (or via manual toggle), plus Zen tuck-to-edge handle (`RailGrip`). No phone bottom bar.
- **B:** Mirror `unbrainrot-app` literally: vertical rail in landscape / `>= 840dp`, switching to a bottom navigation bar in portrait on 7"–8" (`width < 840dp && portrait`, max 5 primary items + "More").
- **C:** Always a fixed-width vertical rail (`~100dp`) across all `>= 7"` tablets (closest to web `.rpg-rail`, no expandable drawer mode, still with 2-pane content on `>= 840dp` and Zen tucking).
- **Answer:** A — owner confirmed via Inbox (`01MAM3SHY5JR2FTXQQX7SDPT45`, 2026-12-24).

### Q2. Navigation destinations and ordering in the tablet menu
Which AgentInk destinations should appear in the tablet menu and in what order?
- **A (Recommended):** All 10 web destinations in 3 dotted-rule groups, **tablet-work first**: **Work** (`Inbox`, `Board`, `Missions`, `Orders` with count badges) · **Realm** (`Village`, `World Map`) · **Resources** (`Scout`, `Knowledge`, `Plans`) + pinned footer `Settings`; scrollable rail on 7" portrait; compact top bar with project scope, hub status pill, Zen toggle, and Estate Steward button.
- **B:** Exact 1:1 order of the web `.rpg-rail` (`Village`, `World Map` | `Missions`, `Inbox`, `Board`, `Orders` | `Scout`, `Knowledge`, `Plans` | `Settings`) with the same top context bar.
- **C:** Trimmed 5-item primary rail (`Inbox`, `Missions`, `Board`, `Village / World`, `Settings`), tucking `Orders`, `Scout`, `Knowledge`, and `Plans` under a secondary "More" sheet.
- **Answer:** A — owner confirmed via Inbox (`01MAM3SJ30T8RDDWX8MP1QQW67`, 2026-12-24).

### Q3. Draft fidelity and platform scope
How rich should the draft views be, and should this iteration cover Android only or Android + iPad parity?
- **A (Recommended):** Interactive shell + menu + realistic draft content (adaptive 1-pane / 2-pane sample layouts for Inbox decisions, Quest Board, Missions, World/Village, Settings with Light/Night/E-Ink Monochrome + Left/Right rail dock toggles) on **Android (Jetpack Compose)** + matching **iPad (SwiftUI)** navigation shell draft in `mobile/iosApp/`, with automated tests for 7" (`600dp`), 10" (`900dp`), and 13" (`1280dp`) breakpoints.
- **B:** **Android (Jetpack Compose) only** for now (full interactive draft + Robolectric Compose UI tests across 7"/10"/13" sizes); defer iPad SwiftUI parity to a follow-up spec.
- **C:** Navigation chrome & empty placeholder screens only (minimal shell without sample 2-pane draft views), on Android + iPad.
- **Answer:** B — owner confirmed via Inbox (`01MAM3SJ7AKS6FYCGG64E928JW`, 2026-12-24).

### Q4. Git commit sequencing with `INK-56`
`INK-56` (KMP/Android/iOS foundation) is currently green (G1–G4) and uncommitted in the working tree. How should we sequence commits?
- **A (Recommended):** Keep working in the same working tree without committing yet, so you can review `INK-56` and `INK-57` together before committing.
- **B:** Commit `INK-56` cleanly first (excluding unrelated `INK-2` diff), then implement `INK-57` as a separate clean commit on top.
- **Answer:** A — owner confirmed via Inbox (`01MAM3T8PRA608S4N3HAJTENAN`, 2026-12-24).

## Plan
**Delivers:** Android tablet-only (`>= 7"` / `sw600dp+`) adaptive navigation menu & interactive workspace shell draft · **ADR:** [ADR 0060](../../adr/0060-tablet-only-adaptive-navigation-shell.md) · **Architecture:** [`mobile-kmp-foundation.md`](../../architecture/mobile-kmp-foundation.md)

- [x] 1. Design docs: update `INK-57` with Clarify answers and plan, write `ADR 0060` (`proposed`), add entry to `docs/adr/README.md`, and update `docs/architecture/mobile-kmp-foundation.md`.
- [x] 2. Tablet theme, typography, and botanical vector drawables in `:ui:components`: Light Parchment / Night Parchment / E-Ink Monochrome (`DeviceProfile.EINK_ONYX` flat high-contrast mode), `Vollkorn` + `Nunito` SIL OFL variable fonts copied from `internal/pages/domain/fonts/`, `DottedRule`, and clean-room 48×48 botanical vector drawables for all 10 AgentInk destinations + 96×24 sprig.
- [x] 3. Adaptive `>= 7"` tablet navigation & workspace primitives in `:ui:components`: `TabletWindowClass` (`Medium 600–839dp`, `Expanded 840–1199dp`, `Large >= 1200dp`), `TabletNavigationRail` (~92dp, font-scale aware, sage active fill + 3dp moss indicator bar, scrollable with pinned footer), `TabletNavigationDrawer` (~236dp permanent expanded side panel with group headers, inline badges, and collapse toggle), `TabletTopContextBar` (project scope, hub status pill, Zen toggle, lavender Estate Steward button), `ZenRailGrip` + overlay drawer with `BackHandler`, Left/Right dock support, and `AdaptiveTwoPane` (1-pane on Medium, 2-pane List-Detail on Expanded/Large).
- [x] 4. Tablet-only manifest & interactive draft shell in `:androidApp`: `<supports-screens requiresSmallestWidthDp="600" ... />`, `resizeableActivity="true"`, `enableEdgeToEdge()`, keyboard shortcuts (`1–9`, `,`, `Ctrl+\`), and interactive draft views for all 10 destinations (Work: `Inbox`, `Board`, `Missions`, `Orders` · Realm: `Village`, `World Map` · Resources: `Scout`, `Knowledge`, `Plans` · Footer: `Settings` with live Theme/Monochrome/Dock controls) + Estate Steward side sheet.
- [x] 5. Automated breakpoint & interaction unit/UI tests (Robolectric + Compose UI Test): verify `TabletWindowClass` boundaries (`600dp`, `839dp`, `840dp`, `1199dp`, `1200dp`), 7" (`600dp`) compact rail + 1-pane, 10" (`900dp`) compact rail + 2-pane, 13" (`1280dp`) expanded permanent drawer + manual collapse, destination selection & badges, Zen tuck/reveal, Left/Right dock swap, E-Ink Monochrome palette contrast, and Estate Steward sheet toggle.
- [x] 6. Verification gates: run `just mobile-android-test`, `just mobile-check`, and `TMPDIR=/private/tmp just gate`; record exact observed output in Gate table.

### Gate
| # | Check | Place | Command | Result |
|---|---|---|---|---|
| G1 | Android unit + Robolectric Compose UI tests across 7" (`600dp`), 10" (`900dp`), and 13" (`1280dp`) breakpoints + debug APK assemble | local | `just mobile-android-test` | **PASS** (`BUILD SUCCESSFUL`, all `:providers:*`, `:ui:components`, and `:androidApp` unit + Robolectric Compose tests green, debug APK installed & visually verified on `UnbrainrotTablet35_10inch` API 35 emulator, 2026-12-24) |
| G2 | Full mobile suite (KMP `:shared`, Android, SwiftPM iOS package) remains green | local | `just mobile-check` | **PASS** (`BUILD SUCCESSFUL in 18s` `:shared`, `BUILD SUCCESSFUL in 1m 56s` Android, `Build complete! (4,07 sec)` 6/6 SwiftPM tests, 2026-12-24) |
| G3 | Full AgentInk repo gate (Go tests, web tests, lint, Python, provenance) remains green | local | `TMPDIR=/private/tmp just gate` | **PASS** (all Go tests PASS, 347/347 Node web tests PASS, `golangci-lint` 0 issues, `ruff` + `mypy` PASS, `web-check` PASS, `provenance: clean`, 2026-12-24) |

## Log
- 2026-12-24 — spec opened on `main` (workflow: `spec-flow-lean`, level: `medium` — tablet >= 7" navigation menu & adaptive shell draft)
- 2026-12-24 14:27 — 4 tablet menu design decisions waiting in Inbox (ink50-r1)
- 2026-12-24 14:35 — Clarify ink50-r1 confirmed (Q1=A, Q2=A, Q3=B, Q4=A); ADR 0060 and plan ready, starting Android tablet shell implementation
- 2026-12-24 14:51 — G1-G3 green (mobile-android-test, mobile-check, just gate); verified live on 10-inch Android API 35 emulator
- 2026-12-24 15:31 — G1-G3 green, verified on 10-inch Android API 35 emulator, ADR 0060 accepted, MR !1 open
- 2026-12-27 — imported from `upstream/feat/ink-49-50-mobile-tablet-shell` and renumbered from INK-50 (the number was already used here); ADR 0043 and 0044 became 0059 and 0060.
