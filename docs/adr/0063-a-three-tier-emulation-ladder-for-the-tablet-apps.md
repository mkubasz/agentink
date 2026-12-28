---
status: proposed
date: 2026-12-28
---

# 0063 — A three-tier emulation ladder for the tablet apps

- **Spec:** [INK-65](../specs/INK-65-emulate-the-tablet-apps-on-the-dev-host.md) · **Builds on:** [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md)

## Context
The tablet apps are the shared web UI in a WebView with a thin native wrapper (ADR 0061). The dev host runs
Linux with KVM. An Android tablet emulator works here; an iOS Simulator cannot, because it needs macOS and Xcode
and Apple's licence forbids macOS on other hardware. The wrapper does not exist yet, and a tablet cannot run a
private hub, so a full run on an emulator waits for the remote API (INK-59, INK-60). "Emulation" therefore means
different things at different times, and a single claim of "we test on tablets" would overstate what is proven.

## Decision
1. **Three tiers, each with one recipe and an explicit statement of what it proves.**
   - **Tier A (now):** the real UI served by the desktop shell and opened in the Android emulator's Chrome over
     `adb reverse` (loopback only). Proves layout, touch, keyboard and Android WebView rendering.
   - **Tier B (now, dev-only):** Playwright WebKit with iPad Pro profiles on Linux. Proves layout in the WebKit
     engine; it is an approximation and is never reported as an iPad simulator result.
   - **Tier C (after INK-62 and INK-59/60):** the native wrapper on the Android emulator (`wails3 task android:run`,
     needs the NDK) and on the iPad simulator on a Mac or a macOS CI runner. Proves packaging, bridges and the remote connection.
2. **No claim beyond the tier.** Reports and docs name the tier. Linux never counts as iPad-simulator coverage.
3. **The preview never weakens the guards.** It reaches the shell through `localhost` and `adb reverse`; the Host
   and Origin checks, CSP and loopback binding stay as in ADR 0057.
4. **Playwright is a development tool only,** kept in a separate `package.json` under `desktop/ui/tests/`, never
   in a product build, listed in `ACKNOWLEDGMENTS.md`. Browser downloads need the owner's go-ahead.
5. **Device-only behaviour stays on devices:** BOOX refresh modes, stylus, Keychain and Keystore, store signing.

## Consequences
- The owner gets tablet-sized layout feedback now, before the wrapper exists, on one command per tier.
- iPad confidence from Linux is bounded to WebKit layout; real iPad verification needs a Mac and is scheduled with INK-62.
- The NDK and `cmdline-tools` are installed only when the INK-62 spike starts.
- The UI's lack of window classes, e-ink theme and contrast test becomes visible early, as a gap list.
- A dev dependency (Playwright) enters the tree, outside the shipped product.

## Alternatives considered
- **Claim iPad support from Chrome device mode alone:** Blink is not WebKit; rejected as misleading.
- **Run macOS in a VM or a hackintosh:** forbidden by the Apple licence.
- **Wait for the wrapper before testing anything:** loses weeks of layout feedback that tier A and B give now.
- **A paid device farm:** possible later for real BOOX and iPad hardware, out of scope here.
