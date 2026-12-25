# 0025 — Optional GPUI Kit desktop window

- **Status:** proposed
- **Date:** 2026-12-18

## Context
Compare a third window implementation without duplicating the panel or
coupling the existing builds to the Rust graphics stack.

## Decision
Isolate GPUI Kit and gpui-webview in `desktop/gpui`. Use Wry with `url` to
restrict navigation to the adjacent hub's announced loopback origin. Do not
provide an IPC bridge or open secondary windows. Use `dirs` for persistent
data, `tempfile` for preview sessions and `rustix` for Unix termination.
Follow the offline hub flags from ADR 0024. On Linux use `gdk` to synchronize
the GTK display before tearing down the parent X11 window.

## Alternatives and consequences
A native GPUI rewrite would remove WebKit but duplicate the UI. The
[WebView integration](https://gpui-kit.com/docs/webview/) instead preserves
the panel and requires X11 or XWayland on Linux. Fractional scaling may
differ from native Wayland. Other platforms and packaging need separate
validation; this development build does not replace Tauri or Wails.
