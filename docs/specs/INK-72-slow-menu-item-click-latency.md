---
id: INK-72
title: Slow menu item click latency
step: done
status: done
mode: subagents
level: medium
branch: main
repo: agentink
vault: Tickets/INK-72-slow-menu-item-click-latency
created: 2026-12-29
updated: 2026-12-30
tags: [spec/INK-72, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-72 — Slow menu item click latency

## Summary
Diagnosed why clicking navigation menu items in the AgentInk UI took several seconds (reproducible root causes: unbounded full-history timeline fetch + 177,857-node DOM retention, unconditional `renderAllViews()` teardown across all hidden panels, and browser `document.startViewTransition()` + always-on 60 fps PixiJS WebGL tickers) and shipped a targeted fix restoring single-frame view switches (`24.0–41.9 ms`, 0 Long Tasks) without losing live SSE updates, project filter scoping, or desktop/web shell parity.

## Shipped
- `1e9f5bb` perf(ui): bound mission timeline and lazy-render active views (INK-72)
- `c3a2ee8` docs(spec): record QA gate results for INK-72
- Local verification (`just gate` + `just wails-test` + `just build` + isolated loopback `agentinkd`/`agentink-web` Metal GPU browser QA); CI: none configured (local-only repo, push waits for owner).

| Behaviour | Where | Command | Result |
|---|---|---|---|
| `activitylog.Store` (lock-free reverse chunk `ReadTail`/`ReadBefore`, >64 KiB lines, torn trailing lines) and `GET /v1/missions/{id}/activity` additive `?tail=`/`?before=` paging with `*bool` `has_more_before` and tail-folded expedition state | local | `just test-one ./internal/platform/activitylog TestReadTailAndBefore && just test-one ./internal/agents/recordactivity TestGetTailAndBeforePages` | ✅ confirmed: TestReadTailAndBefore 4/4 PASS (0.107s), TestGetTailAndBeforePages 7/7 PASS (0.164s) |
| Active-only dirty view scheduling across all `app.js` refresh/SSE/theme/lang/storage/hash/Zen/Spotlight/Navigate paths, WebGL pause in Zen Mode, instant rail switching (`skipAnimation: true`) | local | `node --test desktop/ui/tests/view-switch.test.mjs desktop/ui/tests/core.test.mjs` | ✅ confirmed: 17/17 PASS (226ms) |
| Bounded `?tail=200` timeline + older-hub fallback + scroll-preserving "Load older" (`?before=`) + `detach()` DOM cleanup + Zen tool-group merge + test-safe `#view-missions` hidden guard | local | `node --test desktop/ui/tests/zen-timeline.test.mjs desktop/ui/tests/mission-view.test.mjs desktop/ui/tests/mission-cleanup.test.mjs desktop/ui/tests/mission-waiting.test.mjs desktop/ui/tests/mission-launch.test.mjs desktop/ui/tests/delivery-failed.test.mjs` | ✅ confirmed: 90/90 PASS |
| Village & Scout hidden guards, persistent canvas reuse, single rAF label nudge, PixiJS sprite/particle destroy + dark-mode re-tint, render-signature cache, async-safe ticker pause | local | `node --test desktop/ui/tests/village.test.mjs desktop/ui/tests/scout.test.mjs desktop/ui/tests/spotlight.test.mjs` | ✅ confirmed: 24/24 PASS |
| Non-Linux Wails `bindPanelTarget` (`wails:runtime:ready` flush + guarded `agentInkNative = 'wails'` injection on load/reload), binary builds, and full repository gate | local | `just wails-test && just build && just gate` | ✅ confirmed: just wails-test, just build, just gate all PASS |
| Live isolated loopback `agentinkd` + `agentink-web` Metal GPU browser check with 5,000-record mission (Village → Missions → Kanban → Scout → Inbox → Missions, Load older, live SSE, project filter) | local, isolated browser on loopback `agentinkd` + `agentink-web` | by hand: isolated loopback `agentinkd` + `agentink-web` seeded with 5,000-record mission | ✅ confirmed (.data/qa/INK-72/g6-evidence.json): 1 ?tail=200 fetch (200 rows), leave emptied #mtl-list to 0 children, Load older ?before=4801 (200->400), live SSE seq 5001 (401 rows), project filter beta=0/alpha=1, click-to-paint 24.0-41.9 ms, 0 Long Tasks |

## Decisions
- **D1 (Q1) — Long mission timeline loading:** **A** — additive `?tail=200` + `?before=<seq>&limit=200` + `*bool` `has_more_before` on `GET /v1/missions/{id}/activity` with a 200-row initial UI window and top "Load older" button (owner, 2026-12-30) · ADR: none
- **D2 (Q2) — Browser View Transition on primary rail clicks:** **A** — instant rail switching (`skipAnimation: true`) across both Wails and `agentink-web`, plus non-Linux Wails `agentInkNative = 'wails'` parity in `panel_other.go` (owner, 2026-12-30) · ADR: none

## Open
- Pre-existing unrelated test flake outside INK-72 paths: `desktop/shell/sessionclient/rig_test.go:199` (`fakeClock.Sleep` 64-entry channel `f.asked` can deadlock on `Client.Close` in `TestServerRestartThenResumeWithReplay` under heavy parallel host CPU load; passes 3/3 with `GOMAXPROCS=4`) → follow-up test hygiene fix.
- Rebuild and restart the live host `agentinkd` / `agentink-web` processes (`just install`) so the active browser session picks up commit `1e9f5bb`.

Working notes: `git show c3a2ee8:docs/specs/INK-72-slow-menu-item-click-latency.md` · vault `Tickets/INK-72-slow-menu-item-click-latency/`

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
- 2026-12-30 09:57 — qa done: gate green (G1-G6 + gate confirmed)
- 2026-12-30 09:58 — closed
