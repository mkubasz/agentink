---
status: accepted
date: 2026-12-24
---

# 0049 — FluidUI native window in the Wails shell (opt-in), and how it compares with GPUI

## Context
Wails 3.2.0 ships **FluidUI**, an experimental native, GPU-rendered Go widget toolkit (`pkg/fluidui`, window
host `app.Window.NewFluidUIWindow`; Linux uses a GTK4 `GtkGLArea` with OpenGL, no webview). The owner asked for
FluidUI support in `agentink-wails` (INK-51) and for a comparison with GPUI, the toolkit behind `agentink-gpui`
(ADR 0025), on components and performance. Note that `agentink-gpui` today is a GPUI window around a WebView
(`gpui-webview`), so it draws none of its own widgets; the GPUI side below is measured on a native fixture.

## Decision
- `agentink-wails` gains an **opt-in** native window: `--fluidui`, or `WAILS_EXP_FLUIDUI=1`. Off by default; when
  off, no FluidUI window is created. It shows the hub's Inbox (`GET /v1/inbox`, refreshed every 5 s, critical first)
  and answers one narrow case: an open, non-critical `decision` is answered by pressing an option button, sent as
  the panel sends it (`choice` field, confirmed, the question's `rev`). Everything else (critical questions, which
  need a stamp zone; critiques; proposals; free text; handwriting) stays in the panel, because the rest of the
  answer contract is not worth re-implementing in a spike. Open means not `confirmed`, `delivered` or `withdrawn`.
- The same pattern is used for MCP: `--mcp` or `WAILS_MCP=1` in a binary built with `-tags mcp` (ADR 0047).
- FluidUI is **not** adopted as a replacement for the web panel, and `agentink-gpui` is not changed. The
  decision to go further waits for the open points under Consequences.
- Dependencies: Wails 3.2.0 pulls 20 more module lines into `desktop/wails/go.mod` (all MIT, BSD-3-Clause or
  Apache-2.0); they are listed in `ACKNOWLEDGMENTS.md`. The shell binary grows from 15.1 MB to 46.5 MB.

## Comparison with GPUI

Measured on one machine (Pop!_OS 24.04, Intel UHD GT2 via Mesa, Wayland session with Xwayland, one real display),
median of 5 runs after 1 warm-up, fixtures with identical content (200 rows) and no hub:
`bench/native-ui-benchmark/` (`results.json` keeps every run).

| Metric | FluidUI (Go, Wails 3.2.0) | GPUI (Rust, gpui-kit 1.0.0) |
|---|---|---|
| Binary | 46.4 MB | 42.4 MB |
| First render, self-reported | 113 ms (105–191) | 1128 ms (332–1160) |
| PSS after 4 s | 179 MB | 91.6 MB |
| RSS after 4 s | 196 MB | 111 MB |
| Threads / processes | 28 / 1 | 27 / 1 |
| Idle CPU over 8 s | 0.25 % | 0.38 % |
| Backend | GTK4 + OpenGL (hardware, verified by the host at start) | X11 only in our shell (Xwayland) |

How to read it:
- **First render is not comparable.** FluidUI prints when the view is first built, GPUI when it first renders;
  the first happens before GPU initialisation finishes (the host logged its OpenGL device a few seconds into a
  full run). GPUI's spread (332 vs ~1130 ms) is bimodal across runs. Treat both as "starts within about a
  second", not as a ranking.
- **Memory is a real difference** on this fixture: FluidUI uses about twice GPUI's PSS (Go runtime, glyph
  atlas, Ebitengine renderer). Idle CPU is low for both.
- Not measured: scrolling and animation smoothness, input latency, long lists, text-heavy documents, GPU
  memory, power. The fixture is small and one machine was used. The existing shell benchmark
  (`bench/desktop-shell-benchmark`, WebView panel on Tauri, Wails, GPUI) is a different workload and is not
  mixed into this table.

| Components | FluidUI | GPUI |
|---|---|---|
| What the framework provides | A full widget set in `pkg/fluidui`: 140 `New*` constructors (inputs, selects, combobox, tabs, dialogs, sheets, menus, data table and data grid, tree, virtual list/grid, calendar, date and time pickers, rich-text editor, markdown view, charts, terminal, diff view, PDF and maps packages, flow canvas, toasts) plus 1,866 Lucide icons and two skins (Borealis, Australis) | Primitives only (`div`, `uniform_list`, text, canvas, input events); widgets come from `gpui-component` |
| Widget library | Same module, one API, interchangeable skins | `gpui-component` 1.0.0, Apache-2.0: 71 public modules covering buttons, inputs and a code-capable editor, select, combobox, table, virtual list, tree, dock, charts/plot, dialogs, menus, notifications, accordion, tabs, sidebar, resizable. Not in its module list: calendar or date picker, PDF, maps, terminal, rich-text document editor |
| Accessibility | A dedicated accessibility tree and announcements in `pkg/fluidui` | A live-region helper only; no accessibility tree adapter found in `gpui` or `gpui-component` |
| Text input | Go text shaping with a glyph atlas; a rich-text editor widget (IME not tested here) | Own text system, the one Zed's editor uses (IME not tested here) |
| Maturity | Experimental (`WAILS_EXP_FLUIDUI`); its own docs say the API may change | `gpui` 0.3.0 / `gpui-kit` 1.0.0, in production in Zed; this repository already pins it |
| Language and build | Go; cgo, or `-tags purego` with GTK 4.12 at run time | Rust; the first build of the fixture's dependencies took 4 minutes here, a rebuild a few seconds |
| Licence | MIT (like Wails); third-party list in `THIRD_PARTY.md` | Apache-2.0 |
| Linux backend in our use | GTK4 `GtkGLArea` | X11 forced in `agentink-gpui` (`gpui-webview`) |

Reading: FluidUI has the broader ready-made component set (documents, dates, maps, accessibility) and fits the
Go codebase and the existing Wails shell; GPUI has the smaller footprint in memory here and the more mature core,
but the owner would write more widgets (or accept the `gpui-component` set) and the shell stays in Rust.

## Alternatives considered
Make FluidUI the default Wails window (no: experimental, 3× larger binary, panel is HTML); adopt GPUI widgets in
`agentink-gpui` (no benefit until a native view is wanted); drop FluidUI and only upgrade Wails (loses the
cheap way to learn what a native Inbox would cost).

## Consequences
- The Wails binary is larger for everyone, FluidUI or not. If that matters, move the native window behind a
  build tag in a follow-up.
- A native view of the Inbox exists to be judged: startup, memory, text input (IME, handwriting hand-off),
  accessibility, and the OpenGL requirement on machines without a GPU.
- Open points for the owner, in INK-51 Clarify: whether to port answering, whether to keep the 5 s polling or
  add SSE, and whether a FluidUI window should ever replace the webview.
- The benchmark is a snapshot; rerun it with `bench.py` after upgrading Wails or GPUI.
