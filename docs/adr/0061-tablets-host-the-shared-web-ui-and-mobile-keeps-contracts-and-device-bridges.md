---
status: proposed
date: 2026-12-27
---

# 0061 — Tablets host the shared web UI; `mobile/` keeps the client contract and the device bridges

- **Specs:** [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md), [INK-56](../specs/INK-56-kmp-android-ios-client-foundation.md), [INK-58](../specs/INK-58-android-tablet-improvements-and-port-followups.md) · **Builds on:** [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md), [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md) · **Amends:** [ADR 0059](0059-kmp-android-ios-client-foundation.md) (decision 5, native UI per platform), [ADR 0060](0060-tablet-only-adaptive-navigation-shell.md) (the native navigation shell becomes a reference draft) · **Decided by:** the owner's direction, 2026-12-27

## Context
The `mobile/` workspace (ADR 0059, 0060) builds a native client: a Kotlin Multiplatform core with a typed
`HubClient`, an Android Compose tablet shell with draft views on sample data, an iPad SwiftUI skeleton and a
BOOX provider seam. ADR 0057 and 0058 chose one UI, hosted by the shells, for every platform. Reimplementing
the ten views twice more (Compose and SwiftUI) would leave three UIs to maintain, and the web UI already holds
the work that is expensive to redo (the Scout map, the review tool, Markdown, the Inbox flow).

## Decision
1. **One UI.** Tablets show the shared web UI (`desktop/ui`, ADR 0057) in a WebView. The native Compose and
   SwiftUI views are a reference draft: kept, tested, not extended with new screens.
2. **`mobile/` stays and changes purpose.** It is the home of what a WebView cannot do or must not do:
   - the **device bridges**, above all the BOOX/Onyx layer (e-ink refresh modes, stylus input) exposed to the
     UI through a narrow, allow-listed JavaScript bridge, and the generic tablet provider;
   - the **hub client contract** (`HubClient`, `HubConfig`, status types) as the native side's single typed
     view of the API, used for pairing, connection checks and background work;
   - the **Apple privacy invariants** (no URL cache, cookies or credential storage) applied to the WebView's
     data store, not only to the Ktor engine, with a test that proves it;
   - build, signing and packaging of the tablet applications.
3. **What the web UI takes from the native draft** (as requirements for `desktop/ui`, tracked in INK-58):
   - tablets of **7 inches and larger only** (`smallestWidth >= 600dp`), no phone layout;
   - navigation in three groups, **Work** (Inbox, Board, Missions, Orders), **Realm** (Village, World Map) and
     **Resources** (Scout, Knowledge, Plans), with **Settings** pinned at the bottom, and the same three width
     classes (600, 840 and 1200 dp);
   - an **e-ink theme** (flat, no shadows, 1 dp rules) selected automatically on a BOOX device, with an
     **automated contrast test** (WCAG AA) on every theme's tokens, the web equivalent of the Compose test.
4. **Remote access is a precondition for both variants.** The native client already sends
   `Authorization: Bearer`, but the hub validates no bearer token today. The authenticated remote listener and
   SSE resume of ADR 0058 (INK-59, INK-60) come first.
5. **Which wrapper hosts the WebView is decided by the spike (INK-62).** Candidates: Wails mobile (Go proxy and
   server shared with desktop, experimental), the native wrapper in `mobile/` (WebView plus a native HTTP
   proxy, reuses the foundation, a third proxy implementation), Tauri mobile. The token must stay out of
   JavaScript in every case. This ADR does not pick the framework.
6. **A native UI stays possible.** If the owner later puts stylus handwriting or e-ink latency above the cost
   of a second UI, the native draft and `HubClient` are the starting point; that would be a new ADR.

Alternatives considered:
- *Finish the native Compose and SwiftUI UIs.* Best stylus and e-ink feel, but two more UIs for ten views each
  and a second place for every UI change; against the owner's one-UI direction.
- *Delete `mobile/`.* Loses the privacy guards, the BOOX seam, the typed client and a working Android and iPad
  build that already passes its gates.
- *Compose Multiplatform UI.* Already rejected in ADR 0059 (it drops the SwiftUI and SwiftPM loop) and still
  a second UI.

## Consequences
- Easier: one UI change reaches desktop, iPad and Android; the e-ink and navigation work is not lost.
- Harder: the WebView cannot control the e-ink refresh by itself, so a native bridge with a small, audited
  JavaScript surface is required; the proxy question (who adds the token) is open until the spike.
- The native draft views (`DraftTabletViews`, 793 lines) and `TabletShell` stay as reference and as the test
  bed for the width classes; they are not shipped as the product UI.
- Verification of anything in `mobile/` needs Android tooling (JDK 25 for the Gradle daemon, the Android SDK) or
  macOS with Xcode; `just gate` stays independent of them (ADR 0059).
