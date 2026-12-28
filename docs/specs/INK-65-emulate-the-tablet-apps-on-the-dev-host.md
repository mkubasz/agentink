---
id: INK-65
title: Emulate the iPad and Android tablet apps on the dev host, within the limits of Linux
step: analyst
status: todo
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-28
updated: 2026-12-28
tags: [spec/INK-65, area/mobile, area/ui, area/devx]
---
<!-- spec-card -->

# INK-65 — Emulate the iPad and Android tablet apps on the dev host, within the limits of Linux

## Summary

[ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md) makes the
shared web UI the tablet UI, hosted in a WebView, and [ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md)
makes the shell core importable from a tablet wrapper. The owner asked whether both tablets can be emulated on the
Linux development host (Pop!_OS, KVM) according to those guidelines. This spec records the findings of a read-only
survey (2026-12-28) and defines a **three-tier emulation ladder**, so that each tier says what it proves and what it does not.
It decides how we check tablet layout and behaviour; it does not build the wrapper (that is the INK-62 spike).
The decision is in [ADR 0063](../adr/0063-a-three-tier-emulation-ladder-for-the-tablet-apps.md).

## Findings (the survey)

| # | Finding | Evidence |
|---|---|---|
| E1 | **An Android tablet emulator already runs here.** AVD `agentink_tablet` (API 36.1, `google_apis_playstore`, 1280x800 dp), KVM available (`/dev/kvm`, 16 `vmx` threads). The image ships Android System WebView. | `~/.android/avd/`, [`android-tablet-cycle`](../development/android-tablet-cycle/README.md) |
| E2 | **The real UI can be shown on that emulator today without any wrapper.** The desktop shell serves the UI on `127.0.0.1:<port>`; `adb reverse tcp:<port> tcp:<port>` lets the emulator's Chrome open `http://localhost:<port>`, which the shell's loopback Host guard accepts. | `desktop/shell/uiserver`, ADR 0057 |
| E3 | **The Wails v3 Android build is documented but its toolchain is missing.** `wails3 task android:run` builds `libwails.so` and a debug APK with Gradle and starts an emulator. `wails3` is installed (Go 1.27.5, Wails v3.2.0); the SDK has no `ndk/` and no `cmdline-tools` (no `sdkmanager`). | Wails mobile guide, `~/Android/Sdk` |
| E4 | **A real iPad simulator cannot exist on Linux.** The iOS Simulator and Xcode run on macOS only, and Apple's licence forbids macOS on non-Apple hardware; Wails' own docs say "macOS + Xcode required". | Wails mobile guide, Apple licence |
| E5 | **WebKit layout can be approximated on Linux.** Playwright's WebKit engine with an iPad Pro profile (1024x1366, touch) renders with the engine that WKWebView uses. Playwright and its browsers are not installed (a download of several hundred MB). It does not run the app, Keychain or iOS behaviour. | `npx playwright` prompts to download; no Chromium or Chrome on the host |
| E6 | **A tablet shell cannot supervise a private hub.** It is a remote client only, so it needs an authenticated TCP listener and SSE resume (INK-59, INK-60). Until then a full end-to-end run on an emulator is not possible; only a UI preview through the desktop shell is. | [INK-55](INK-55-hub-and-shell-responsibilities-and-tablets.md), ADR 0058 |
| E7 | **The web UI is not tablet-class aware yet.** Its breakpoints are 640/720/860/960/980/1080/1120 px; ADR 0061 asks for 600/840/1200 dp window classes, an e-ink theme and a WCAG AA contrast test. An e-ink variant exists only in the inbox styles. | `desktop/ui/assets/styles/*.css` |
| E8 | **BOOX e-ink behaviour cannot be emulated.** Refresh modes and the stylus bridge need the device. | ADR 0061 |

## What

An emulation ladder with one recipe per tier and a written statement of what each tier proves:

1. **Tier A: Android emulator preview.** `just tablet-android-preview`: starts the desktop shell's UI server (or
   the dev UI server), starts the AVD, runs `adb reverse`, opens the page in the emulator. Proves layout, touch,
   the software keyboard and the Android WebView rendering of the real UI.
2. **Tier B: WebKit iPad profile.** `just tablet-webkit-check`: Playwright WebKit with iPad Pro portrait and
   landscape profiles; takes screenshots and runs the layout assertions (no horizontal overflow, navigation
   reachable, window class applied). Proves layout in the WebKit engine only.
3. **Tier C: native wrapper runs.** After INK-62: `wails3 task android:run` on the emulator (needs the NDK) and the
   iPad simulator on a Mac or macOS CI runner. Proves packaging, bridges and the remote connection.
4. A **status table** in the runbook that states, per tier, what it does not prove (Keychain, e-ink, stylus, App Store
   signing).

## Constraints

- No new runtime dependency in the product. Playwright is a **dev-only** tool kept out of the repository's
  runtime; it needs an ADR (done here) and an `ACKNOWLEDGMENTS.md` entry when added.
- Browser downloads happen only on the owner's go-ahead (several hundred MB).
- Nothing in this spec may claim iPad simulator coverage on Linux.
- Strict CSP stays; the preview must not weaken the Host or Origin guards: it uses `localhost` through `adb reverse`, never `0.0.0.0`.
- Emulator runs are headless or windowed at the owner's choice; processes started by an agent are stopped by it (by id).

## Out of scope

- Building the tablet wrapper (INK-62) and the remote API (INK-59, INK-60).
- Emulating BOOX devices; macOS virtualisation; paid device farms.
- The window classes and e-ink theme of the web UI (a separate spec once the ladder shows the gap).

## Clarify

One round, recommended answer first. Unanswered questions are read as the recommended answer.

### Q1. Jak sprawdzamy układ na iPadzie bez Maca?
- **A (zalecane):** Playwright WebKit z profilem iPad Pro (tier B), jako narzędzie deweloperskie poza produktem.
- B: tylko prawdziwy symulator na Macu lub w CI na macOS, bez przybliżenia na Linuksie.
- C: tylko Chrome DevTools w trybie urządzenia (silnik Blink, nie WebKit).

### Q2. Czy instalować Android NDK i cmdline-tools?
- **A (zalecane):** tak, dopiero przy spike'u INK-62; do tego czasu wystarczy tier A.
- B: zainstalować od razu, żeby spike mógł ruszyć.
- C: nie instalować; wrapper tylko natywny w `mobile/`.

### Q3. Gdzie ma żyć receptura podglądu?
- **A (zalecane):** w `justfile` i `mobile/scripts/android-dev.sh` (nowe podkomendy `preview`), z opisem w runbooku.
- B: osobny skrypt w `desktop/`.
- C: tylko opis kroków w runbooku, bez automatyzacji.

### Q4. Kto dostarcza iPad (tier C)?
- **A (zalecane):** właściciel na własnym Macu; agent przygotowuje recepturę i listę kontrolną.
- B: runner macOS w CI (do ustalenia).
- C: odłożone do czasu decyzji o publikacji na iPadzie.

### Answers (owner, in chat, 2026-12-28)

Q1 A (Playwright WebKit iPad profile), Q2 A (NDK and cmdline-tools only at the INK-62 spike), Q3 A (`justfile` and `android-dev.sh`), Q4 A (the owner's Mac).

## Plan

1. Runbook: add a "Tablet emulation ladder" section to `docs/development/android-tablet-cycle/README.md` with the status table (what each tier proves and does not).
2. Tier A: `preview` subcommands in `mobile/scripts/android-dev.sh` and `just tablet-android-preview`; verify on the AVD with a screenshot; stop what the recipe starts.
3. Tier B: dev-only Playwright setup (own `package.json` under `desktop/ui/tests/`, not shipped), iPad Pro profiles, layout assertions, screenshots in `.bin/`; ADR/acknowledgments entry; run once after the owner's go-ahead for the download.
4. Record the gap list against ADR 0061 (window classes, e-ink theme, contrast) as input for a follow-up spec.
5. Tier C: checklist only here; execution belongs to INK-62 and the owner's Mac.

## Gate rows

| Row | Check |
|---|---|
| G1 | The runbook table states, per tier, what is proven and what is not; no iPad-simulator claim for Linux |
| G2 | Tier A recipe starts the AVD, shows the real UI via `adb reverse`, and a screenshot is stored in `.bin/mobile/` |
| G3 | Tier B runs headless on this host with an iPad Pro profile in both orientations and fails on horizontal overflow |
| G4 | No change to the Host/Origin guards; `just gate` stays green |
| G5 | Playwright is absent from product builds and listed in `ACKNOWLEDGMENTS.md` |

## Log

- 2026-12-28 — opened at the analyst step with ADR 0063 (docs only, no code). The survey ran read-only:
  directory listings of the Android SDK and AVDs, `which` for browsers and `wails3`, a Wails mobile documentation
  lookup, and a grep of the UI's media queries. Nothing was installed or started.
- 2026-12-28 — the owner answered Q1–Q4 in chat, all as recommended.
