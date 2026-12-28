# Tablet emulation

How the tablet apps are checked on the Linux dev host, and what each check proves. Decision:
[ADR 0063](../adr/0063-a-three-tier-emulation-ladder-for-the-tablet-apps.md); work: [INK-65](../specs/INK-65-emulate-the-tablet-apps-on-the-dev-host.md).

```mermaid
flowchart LR
  ui["Shared web UI (desktop/ui)"]
  shell["Desktop shell: uiserver on 127.0.0.1:port"]
  adb["adb reverse tcp:port"]
  emu["Android emulator (KVM): Chrome and WebView"]
  pw["Playwright WebKit, iPad Pro profile"]
  wrap["Native wrapper (INK-62): Wails mobile"]
  mac["iPad simulator: Mac or macOS CI"]
  ui --> shell
  shell --> adb --> emu
  ui --> pw
  wrap -.-> emu
  wrap -.-> mac
```

| Tier | Runs on | Proves | Does not prove |
|---|---|---|---|
| A: Android preview | Linux, KVM emulator | layout, touch, keyboard, Android WebView rendering of the real UI | the wrapper, remote auth, e-ink |
| B: WebKit iPad profile | Linux, headless | layout in the WebKit engine | iOS behaviour, Keychain, the simulator |
| C: native wrapper | Android emulator (NDK) and a Mac | packaging, bridges, remote connection | BOOX hardware, store signing |

Limits: a tablet shell is a remote client (no private hub), so end-to-end runs wait for INK-59 and INK-60; BOOX
refresh modes and the stylus need the device; the iOS Simulator needs macOS.
