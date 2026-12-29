# 0060 — Tablet-only (`>= 7"`) adaptive navigation shell for Android

- **Status:** accepted; the native shell is a reference draft since [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md)
- **Date:** 2026-12-24
- **Spec:** [docs/specs/archive/INK-57-tablet-navigation-menu-and-shell-draft.md](../specs/archive/INK-57-tablet-navigation-menu-and-shell-draft.md) · **Decision points:** Q1, Q2, Q3

## Context
[ADR 0059](0059-kmp-android-ios-client-foundation.md) established `mobile/` with Android `minSdk = 35`, `compileSdk = 37.2`, `:ui:components`, `:providers:*` (including BOOX e-ink detection), and `:androidApp`.
AgentInk's browser panel (`internal/web/assets/index.html`, `DESIGN.md`) exposes 10 top-level views grouped by dotted separators plus a top context bar (project filter, hub status, Zen mode, Estate Steward).
Meanwhile, `unbrainrot-app` proved an e-ink-friendly vertical rail (`TabletNavigationRail` / `PairedRail`) with a tuckable edge grip (`RailGrip`), flat 1 dp borders, sage selection pill + 3 dp moss accent bar, Left/Right dock preference, and three appearances (Light Parchment, Night Parchment, E-Ink Monochrome).

AgentInk's mobile client explicitly targets **tablets 7 inches and larger only** (`smallestWidth >= 600dp`, e.g. 7"–8" BOOX Page / Tab Mini C / Galaxy Tab A9 up to 13.3" BOOX Tab X C), with no phone form factor.

## Decision
1. **Tablet-only Android manifest & windowing contract (`>= 600dp`):**
   - `mobile/androidApp/src/main/AndroidManifest.xml` declares `<supports-screens android:smallScreens="false" android:normalScreens="false" android:largeScreens="true" android:xlargeScreens="true" android:requiresSmallestWidthDp="600" />`, `android:resizeableActivity="true"`, and `android:configChanges="orientation|screenSize|smallestScreenSize|screenLayout"`.
2. **Material 3 Large-Screen adaptive navigation classes (`>= 600dp` only — never a phone bottom bar):**
   - **Medium (`600dp – 839dp`, 7"–8" tablets):** compact vertical Navigation Rail (`92dp`, font-scale aware) + single-pane workspace.
   - **Expanded (`840dp – 1199dp`, 10"–11" tablets):** compact vertical Navigation Rail (`92dp`) + adaptive 2-pane (`List + Detail`) workspace.
   - **Large (`>= 1200dp`, 12"–13.3" tablets):** permanent expanded Navigation Drawer (`236dp` with group headers, full labels, inline badges, and manual collapse toggle back to the compact rail) + 2-pane workspace.
   - **Zen / Focus mode:** tucks navigation off-screen leaving a `RailGrip` edge handle (tap or swipe to reveal as an overlay drawer, `BackHandler` to dismiss).
   - **Stylus/BOOX ergonomics:** configurable Left or Right navigation dock, `>= 48dp` touch targets, `0dp` shadow elevation with crisp `1dp` borders, and explicit Light Parchment / Night Parchment / E-Ink Monochrome themes (`DeviceProfile.EINK_ONYX` defaults to flat e-ink monochrome).
3. **Tablet-work-first destination grouping:**
   All 10 AgentInk destinations live in 3 dotted-rule groups with a pinned `Settings` footer:
   - **Work:** `Inbox` (badge), `Board`, `Missions` (badge), `Orders` (badge)
   - **Realm:** `Village`, `World Map`
   - **Resources:** `Scout` (badge), `Knowledge`, `Plans`
   - **Footer:** `Settings`
4. **Zero new external Gradle dependencies:**
   - Reuse existing Compose Material 3 (`androidx.compose.material3`), clean-room Android Vector Drawables converted from AgentInk's `internal/web/assets/index.html` botanical SVGs, and the repository's existing SIL OFL 1.1 fonts (`Vollkorn-Variable.ttf`, `Nunito-Variable.ttf` from `internal/pages/domain/fonts/`).
5. **Android-first draft iteration:**
   - Implement the interactive tablet shell draft and Robolectric breakpoint tests on Android (`:ui:components` + `:androidApp`) first; iPad SwiftUI parity is deferred to a follow-up spec.

## Alternatives
- **Mirror `unbrainrot-app` portrait bottom bar (`< 840dp && portrait`):** Rejected because AgentInk has 10 top-level destinations; a 5-item bottom bar would force secondary destinations into an overflow sheet on 7"–8" portrait tablets whereas Material 3 recommends a Navigation Rail starting at `600dp`.
- **Fixed narrow rail on all sizes (`100dp`):** Rejected because 13.3" tablets (`>= 1200dp`) benefit from an expandable permanent drawer with group headers and inline counters.
- **Add `material3-adaptive-navigation-suite` / `material-icons-extended`:** Rejected to avoid extra dependency weight and preserve exact "Leśny zielnik" botanical iconography, 3 dp moss selection bar, and e-ink flat styling.

## Consequences
- **Easier:** Clean separation between reusable tablet primitives in `:ui:components` and app draft state in `:androidApp`; fast deterministic Robolectric Compose tests across 7" (`600dp`), 10" (`900dp`), and 13" (`1280dp`) widths without needing an emulator.
- **Harder:** Maintaining custom rail/drawer/split primitives requires disciplined accessibility (`Role.Tab`, `selected`, `heading()`, `>= 48dp` targets, `BackHandler`) and font-scale testing.
- **Must be verified:** Breakpoint switching (`600dp`, `900dp`, `1280dp`), rail/drawer toggle, Zen tuck & reveal, Left/Right dock switching, E-Ink Monochrome theme contrast, and `just mobile-check` + `just gate`.
