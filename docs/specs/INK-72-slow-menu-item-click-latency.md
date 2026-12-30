---
id: INK-72
title: Slow menu item click latency
step: qa
status: doing
mode: subagents
level: medium
branch: main
repo: agentink
vault: Tickets/INK-72-slow-menu-item-click-latency
created: 2026-12-29
updated: 2026-12-30
tags: [spec/INK-72, step/qa, branch/main, status/doing]
---
<!-- spec-card -->

# INK-72 — Slow menu item click latency

## Summary
Identify why clicking a navigation menu item in the AgentInk UI now takes several seconds (reproducible root cause with evidence), and prepare a targeted fix that restores responsive view switching without losing live data or breaking desktop/web shells.

## Decisions
- **D1 (Q1) — Long mission timeline loading:** **A** — additive `?tail=200` + `?before=<seq>&limit=200` + `*bool` `has_more_before` on `GET /v1/missions/{id}/activity` with a 200-row initial UI window and top "Load older" button (owner, 2026-12-30).
- **D2 (Q2) — Browser View Transition on primary rail clicks:** **A** — instant switching (`skipAnimation: true`) across both Wails and `agentink-web`, plus non-Linux Wails `agentInkNative = 'wails'` parity in `panel_other.go` (owner, 2026-12-30).

## Plan
**Delivers:** `docs/plans/dogfooding-hub.md` · **Built by:** orchestrator over 2 · **Extra file:** [INK-72-slow-menu-item-click-latency.contract.md](INK-72-slow-menu-item-click-latency.contract.md) · **ADR:** none (no new dependency; neither D1 nor D2 is expensive to reverse)
**Mechanism:** none

- [x] 1. Add lock-free reverse chunk readers `ReadTail` and `ReadBefore` to `activitylog.Store`, optional `*bool` `HasMoreBefore` to `api.MissionActivityPage`, and additive `?tail=` / `?before=` paging + tail-folded Scout expedition `stateOf` to `GET /v1/missions/{id}/activity` in `recordactivity` — D1 · proved by `just test-one ./internal/platform/activitylog TestReadTailAndBefore && just test-one ./internal/agents/recordactivity TestGetTailAndBeforePages`
- [x] 2. Update `desktop/wails/cmd/agentink/panel_other.go` with testable `bindPanelTarget` registering macOS/Windows navigation completion events before `SetURL(panel)`, ignoring `about:blank`, emitting `HandleMessage("wails:runtime:ready")` once to flush `pendingJS`, and injecting `window.agentInkNative = 'wails'; document.documentElement.dataset.shell = 'wails';` on initial load and reloads — D2 · proved by `go -C desktop/wails test -race -count=1 ./cmd/agentink -run '^TestBindPanelTarget$'`
- [x] 3. Add pure `createViewScheduler` (`desktop/ui/assets/core/view-scheduler.js`) and wire dirty-view rendering across all `app.js` render/visibility paths (`switchView`, `renderAllViews`, `refreshAll`, `refreshInbox`, `renderWaitingViews`, `worldController.onChange`, `storage`, `langObserver`, `hashchange`, `enterZenMode`, `exitZenMode`), pausing WebGL in Zen Mode, removing duplicate renders, and setting `skipAnimation: true` on primary rail switches — D2 · proved by `node --test desktop/ui/tests/view-switch.test.mjs`
- [x] 4. Update `mission-timeline.js` (clear `listEl` on `detach()`, `?tail=200` initial window with `has_more_before === undefined` fallback, scroll-preserving "Load older" `?before=` prepend with `tl.initialized`, `tl.gen`, explicit `prevRecord` for `hubGap`, and Zen `<details>` boundary merging) and `missions.js` (test-safe `#view-missions?.hidden` guard, `updateNavBadge()`, single-render `setVisible(true)`, `changes?.hide()` on `setVisible(false)`) — D1 · proved by `node --test desktop/ui/tests/zen-timeline.test.mjs desktop/ui/tests/mission-view.test.mjs`
- [x] 5. Add test-safe visibility guard + `setVisible()`, single rAF `nudgeRenderedLabels`, and persistent canvas reuse in `village.js`; destroy removed sprites/particles (`isDark` re-tint), cache full render signature, and track async-safe `paused` ticker state in `village-renderer.js`; add matching async-safe `paused` ticker control in `scout-map.js` and `scout.js` — D2 · proved by `node --test desktop/ui/tests/village.test.mjs desktop/ui/tests/scout.test.mjs`

Verification: `agentink-cli check run INK-72 gate` (`just gate` at `1e9f5bb`) — ✅ confirmed (all Go, Python, 476 Node UI tests, golangci-lint 0 issues, ruff/mypy, web-check, provenance, shell-crosscheck, flow-test 116/116 bash + zsh).

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | `activitylog.Store` (lock-free reverse chunk `ReadTail`/`ReadBefore`, >64 KiB lines, torn trailing lines) and `GET /v1/missions/{id}/activity` support additive `?tail=` and `?before=` paging with `*bool` `has_more_before` (omitted on legacy `?after=` calls) and tail-folded expedition state, while preserving `?after=&limit=` and `?q=&kind=` behavior | local | `just test-one ./internal/platform/activitylog TestReadTailAndBefore && just test-one ./internal/agents/recordactivity TestGetTailAndBeforePages` | ✅ confirmed: TestReadTailAndBefore 4/4 PASS (0.107s), TestGetTailAndBeforePages 7/7 PASS (0.164s) |
| G2 | Clicking `.nav-tab` renders only the active view when dirty, marks skipped views dirty on every SSE/refresh/theme/lang/storage/hash update, keeps shared header/badges/project filters synced, pauses WebGL in Zen Mode, avoids duplicate Zen-exit and Missions renders, and switches instantly (`skipAnimation: true`) | local | `node --test desktop/ui/tests/view-switch.test.mjs desktop/ui/tests/core.test.mjs` | ✅ confirmed: 17/17 PASS (226ms) |
| G3 | Mission timeline loads a bounded tail window (`?tail=200`), falls back on older hubs when `has_more_before` is absent, prepends older pages via "Load older" (`?before=`) preserving scroll offset, `hubGap` chronology, and Zen tool groups, clears `#mtl-list` DOM on `detach()`, stops `changes` watchers when hidden, and `missionsController.render()` skips hidden `#view-missions` DOM rebuilds without breaking existing mission test suites | local | `node --test desktop/ui/tests/zen-timeline.test.mjs desktop/ui/tests/mission-view.test.mjs desktop/ui/tests/mission-cleanup.test.mjs desktop/ui/tests/mission-waiting.test.mjs desktop/ui/tests/mission-launch.test.mjs desktop/ui/tests/delivery-failed.test.mjs` | ✅ confirmed: 90/90 PASS |
| G4 | Village and Scout skip hidden-panel renders (without breaking `spotlight.test.mjs`), destroy removed PixiJS sprites and particles (preserving `TEXTURE_CACHE` and re-tinting on dark mode), skip unchanged terrain rebuilds, avoid redundant canvas re-parenting, and pause 60 fps PixiJS tickers when hidden (even across async init) | local | `node --test desktop/ui/tests/village.test.mjs desktop/ui/tests/scout.test.mjs desktop/ui/tests/spotlight.test.mjs` | ✅ confirmed: 24/24 PASS |
| G5 | Non-Linux Wails ignores `about:blank`, flushes `wails:runtime:ready`, injects `window.agentInkNative = 'wails'` / `dataset.shell = 'wails'` on initial load and reloads, builds `agentinkd`/`agentink-cli`/`agentink-web`, and passes `just wails-test` and the full repository gate (`just gate`) | local | `just wails-test && just build && just gate` | ✅ confirmed: just wails-test, just build, just gate all PASS |
| G6 | Live browser check on isolated local loopback `agentinkd` + `agentink-web` (single-owner, no login, seeded with a 5,000-record mission activity file; `.nav-tab` at `desktop/ui/assets/index.html:80-226`, `#mtl-list` at `index.html:621`): switching Village → Missions → Kanban → Scout → Inbox → Missions renders bounded `#mtl-list` (~200 rows, 1 tail request) on open, empties `#mtl-list` to 0 children after leaving Missions, prepends prior rows on "Load older", preserves live SSE updates and project filter scoping, and completes tab switches without multi-second long tasks (pre-fix baseline failed at 5.58 s / 177,857 nodes / 677 ms leave / 285–2,821 ms View Transition; structural invariants determine pass on busy/software-rendered hosts) | local, isolated browser on loopback `agentinkd` + `agentink-web` | by hand: start isolated `agentinkd` + `agentink-web` seeded with a 5,000-record mission, open loopback URL (no login), click Village → Missions → Kanban → Scout → Inbox → Missions, verify bounded `#mtl-list` on open, 0 children after leaving Missions, "Load older" prepend, live SSE event delivery, and prompt tab switching; save observed measurements to `.data/qa/INK-72/` | ✅ confirmed (.data/qa/INK-72/g6-evidence.json): 5,000-record mission opened with 1 ?tail=200 fetch (200 rows), leave emptied #mtl-list to 0 children, Load older prepended ?before=4801 (200->400), live SSE delivered seq 5001 (401 rows), project filter beta=0/alpha=1, click-to-paint 24.0-41.9 ms across all 6 views, 0 Long Tasks |

## Log
- 2026-12-29 23:30 — spec opened on `main`
- 2026-12-29 23:31 — level medium — spec: bug with unknown cause; requires analyst framing and three-finder researcher root-cause investigation
- 2026-12-29 23:31 — analyst started
- 2026-12-29 23:32 — analyst done: framed slow menu click latency as medium unknown-cause bug
- 2026-12-29 23:32 — researcher started
- 2026-12-30 00:01 — researcher done: isolated 3 frontend causes (94MB/177k-node mission timeline, unconditional renderAllViews, startViewTransition+WebGL)
- 2026-12-30 00:04 — architect started
- 2026-12-30 00:24 — 2 questions waiting on the user (Q1, Q2)
- 2026-12-30 08:52 — answered Q1 A, Q2 A
- 2026-12-30 08:54 — architect done: 5-task plan (D1 A tail/before paging, D2 A instant rail switches) across 2 disjoint slices
- 2026-12-30 08:54 — developer started
- 2026-12-30 09:52 — developer done: 1e9f5bb perf(ui): bound mission timeline and lazy-render active views (INK-72)
- 2026-12-30 09:52 — gate started
