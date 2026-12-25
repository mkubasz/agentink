# Native window benchmark: FluidUI vs GPUI

Fixtures for [ADR 0049](../../docs/adr/0049-fluidui-native-window-and-comparison-with-gpui.md). Each shows a
native window with the same content, a header and a scrolling list of 200 rows (two text lines each), with no hub
and no WebView:

- FluidUI: `desktop/wails/cmd/fluidui-bench` (Go, Wails 3.2.0, GTK4 + OpenGL)
- GPUI: `desktop/gpui/examples/native_inbox.rs` (Rust, `gpui-kit` 1.0.0 core `uniform_list`, X11)

`bench.py` reads `/proc` only: first render (printed by the fixture), then, after 4 s, PSS, RSS, threads and
processes of the tree, then CPU over 8 s of idle. One warm-up run is dropped; the median of five is reported;
`results.json` keeps every run.

```
go -C desktop/wails build -tags production -o /tmp/fluidui-bench ./cmd/fluidui-bench
cargo build --release --offline --manifest-path desktop/gpui/Cargo.toml --example native_inbox
python3 bench/native-ui-benchmark/bench.py fluidui=/tmp/fluidui-bench \
  gpui=desktop/gpui/target/release/examples/native_inbox
```

Run in a logged-in desktop session: both need a real display, and the windows appear for about 15 s per run.
