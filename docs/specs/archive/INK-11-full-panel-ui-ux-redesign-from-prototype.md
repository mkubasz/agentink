---
id: INK-11
title: Full panel UI/UX redesign from prototype (every page and subpage 1:1)
step: done
status: done
mode: subagents
level: medium
branch: main
repo: agentink
vault: Tickets/INK-11-full-panel-ui-ux-redesign-from-prototype
created: 2026-12-18
updated: 2026-12-18
tags: [spec/INK-11, step/done, branch/main, status/done, area/web, ui]
---
<!-- spec-card -->

# INK-11 — Full panel UI/UX redesign from prototype (every page and subpage 1:1)

## Summary
First fix all earlier UX/UI critique findings (F1–F11, responsive mobile, PL/EN consistency, auto-collapsed empty Quest Board columns, botanical rail icons) inside the standalone prototype (`panel-redesign-prototype.html`), then port every page and subpage 1:1 into AgentInk's embedded browser panel (`internal/web/assets/`) over the existing `/v1/*` APIs and SSE while preserving strict CSP, „Leśny zielnik” tokens (`DESIGN.md`), and all `internal/web` tests.

## Plan

- **Delivers:** Full 1:1 UI/UX redesign of all 9 views and 6 `.area-views` subview bars across the standalone prototype (`panel-redesign-prototype.html`, Phase 1) and AgentInk's embedded browser panel (`internal/web/assets/`, Phase 2).
- **Built by:** subagents (4-wave DAG: `Wave 1: T1` → `Q2=A visual sign-off` → `Wave 2: T2 (+ shell-contract.md)` → `Wave 3 parallel: T3 ‖ T4 ‖ T5 ‖ T6a ‖ T6b` → `Wave 4: T7`)
- **Extra file:** `.data/qa/INK-11/shell-contract.md` (emitted by T2 before Wave 3 parallel subagents launch)
- **ADR:** none (reversible UI/UX work inside `internal/web/` obeying accepted `ADR 0012`)
- **Mechanism:** none
- **Decisions:**
  - `Q1 → A` (Full 1:1 parity for `Orders` & `Base Plans`; owner note: backend edits allowed if an additive helper helps, `01MA35KJBDNF89C3T4YS0QCR5Q`).
  - `Q2 → A` (Short visual sign-off checkpoint after Phase 1 `T1` prototype + screenshots before starting Phase 2 `T2–T7`, `01MA35KJC7NPQ6ZKRPNFGW93D3`).
  - `Prototype feedback (2026-12-18)`: (1) `EN | PL` language switcher lives in **Profile** dialog (removed from topbar), default language **`en`**; (2) **Project Village** map is wide (`1.9fr` vs `260–320px` Inspector) when Estate Steward AI chat is closed, and Inspector automatically drops **below** the map (`1fr`) whenever Estate Steward AI chat is open (`.shell-body.has-steward`); (3) **Village Build Mode** uses the new redesign palette without instructional filler text, preserving all 4 tools (`Place | Move | Paint Road | Demolish`), `Style`, `Shuffle Layout`, `Sync with Workflow`, `Reset Layout`, and the 9 illustrated sprite blueprint cards.

### Tasks
1. **T1 (Wave 1):** Revise `panel-redesign-prototype.html` — fix F1–F11 across all 9 views & 6 `.area-views` subviews, remove inline `style=` into CSS classes, add full PL/EN switcher + Light/Dark parity, responsive `390×844` containment + mobile village chips, auto-collapsed empty Kanban columns into drop-target dock, DSL clear/`Esc`/hint, two-click Stop confirm, single topbar Steward trigger, SSE pill, ≥11px labels; verify in `agent_browser` (`1440×900` & `390×844`).
2. **T2 (Wave 2):** Port unified shell (`.top-bar`, `main-nav rpg-rail`, `.page-header`/`.area-views`/`.page-actions`, docked `Estate Steward`, full PL/EN `PANEL_I18N`, responsive `≤980px` Steward overlay & scrollable `.area-views`) into `index.html`, `styles.css`, `steward.js`, `steward/chat-sheet.js`, `steward/i18n.js` preserving all `web_test.go` hooks, and emit `.data/qa/INK-11/shell-contract.md`.
3. **T3 (Wave 3, parallel):** Port `World Map` & `Project Village` (`app/world-map.js`, `app/village.js`, `app/mission-dialog.js`) 1:1.
4. **T4 (Wave 3, parallel):** Port `Missions` (4-tab `.area-views`, collapsible list, DSL, two-click Stop) & `Inbox` (3-tab `.area-views`, grouping bar, inline split answer pane sharing guards with `#question-dialog`, preserving `TestWaitingInboxRow`) (`missions.js`, `mission-timeline.js`, `app/inbox.js`, `app/question-dialog.js`) 1:1.
5. **T5 (Wave 3, parallel):** Port `Quest Board` (`Board | List | Peek`, data-driven `WorkflowDefinition`, auto-collapsed empty columns into drop-target dock) & `Base Plans` (4-tab `.area-views` projected from `/v1/plans` + `/v1/specs` summary fields) (`app/kanban-plans.js`, `app/spec-dialog.js`, `app/workflow-editor.js`) 1:1.
6. **T6a (Wave 3, parallel):** Port `Scout` (4-tab `.area-views`, non-destructive `#scout-sandbox-panel` hiding preserving Marimo iframe) (`scout.js`, `scout/plan-report.js`, `scout/sidebar-panels.js`) 1:1.
7. **T6b (Wave 3, parallel):** Port `Orders` (3-tab `.area-views`, `localStorage` + `Local` badge) & `Knowledge` (2-tab `.area-views` restyling `#kb-tablist`) (`app/orders.js`, `knowledge.js`, `knowledge/graph-view.js`, `knowledge/report-view.js`) 1:1.
8. **T7 (Wave 4):** Wire routing & guarded `1–9`/`Esc` shortcuts in `app.js`, reconcile minor shell CSS/HTML/i18n tweaks, add directory-walk strict-CSP/XSS/no-CDN & `.area-views` tests in `internal/web/web_test.go`, and verify all gates.

### Gate Table
| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | Revised prototype fixes F1–F11, zero inline `style=`, all 9 views & 6 `.area-views` subviews, Light/Dark & PL/EN at `1440×900` & `390×844` | local (`agent_browser` on prototype HTML) | `rg -c 'style='` = `0`; cycle all 9 views + 6 `.area-views` + Light/Dark + PL/EN + Kanban dock + DSL + Stop | `errors` empty; `overflowX: false`; screenshots in `.data/qa/INK-11/` | ✅ `rg -c 'style='` = `0`; `errors: []`; `overflowX: false` on all 9 views at `1440×900` & `390×844`; PL↔EN, collapsed Kanban dock (`Zwinięte (1) + Researcher 0`), DSL hint, mobile 5 village chips verified; screenshots in `.data/qa/INK-11/t1-*.png` |
| G2 | Strict CSP, zero `innerHTML`, zero inline `style=`, zero external CDNs across all non-vendor `internal/web/assets/` files, CLI isolation, `.area-views` & `DESIGN.md` split | local | `TMPDIR=/tmp go test ./internal/web/... -count=1` | exit 0; all tests PASS | ✅ exit 0; all 28 `internal/web` tests PASS (incl. `TestWebHandler_INK11StrictCSPWalkAndAreaViewsInvariants`) |
| G3 | Frontend unit tests | local | `just web-test` | exit 0; all Node unit tests PASS | ✅ exit 0; 17/17 PASS |
| G4 | Full Go + Python test suite, linters & clean-room provenance | local | `just gate` | exit 0; tests, lint & `provenance: clean` PASS | ✅ `TMPDIR=/tmp just test` PASS (all Go pkgs + 46 Python `worker` + 5 `scout-lab` + 17 Node); `just provenance` clean; `golangci-lint run --new-from-rev=HEAD ./internal/web/...` = `0 issues` (pre-existing repo-wide lint backlog outside `INK-11`) |
| G5 | Typst e-ink templates & backend `/v1/*` E2E untouched | local | `TMPDIR=/tmp go test ./internal/pages/... -count=1 && TMPDIR=/private/tmp just e2e` | exit 0; `pages` & `e2e` PASS | ✅ exit 0; `fonts`, `renderpage`, `TestE2E_AskToDelivery`, `TestE2E_BrowserLoop`, `TestE2E_INK4_Orchestration` PASS |
| G6 | Live rebuilt `bin/agentink-service` desktop `1440×900` 1:1 visual & functional parity across all 9 views & 6 `.area-views` + Light `#f8f3e6` default / Dark `#15180f` + PL/EN + dialogs + DSL/Stop/Steward | local (`bin/agentink-service` + `agent_browser`) | Isolated `bin/agentink-service` on `127.0.0.1:18091`; verify Light default, `lang=en`, language toggle in `#profile-dialog`, all 9 views & 6 `.area-views`, Village Steward-open stacking, Kanban collapsed dock (`3` pills) | `overflowX: false`; zero mixed-language chrome; screenshots in `.data/qa/INK-11/` | ✅ `initialLang: "en"`, `initialTheme: "light"`, `topbarHasLangToggle: false`, `profileHasLangToggle: 2`, `overflowViews: []` across all 9 views & 6 `.area-views`, Village closed (`940px` + right inspector) vs Steward open (`is-steward-open`, inspector stacked below), Kanban dock `3` pills, `qa-g6-desktop-*.png` |
| G7 | Live rebuilt `bin/agentink-service` mobile `390×844` responsiveness across all 9 views + open `Estate Steward` | local (`bin/agentink-service` + `agent_browser`) | Resize to `390×844`; inspect all 9 views (`World Map`, `Village` chips, `Missions`, `Inbox`, `Board`, `Orders`, `Scout`, `Knowledge`, `Plans`) + open Steward overlay | `overflowX: false`; all primary actions reachable | ✅ `overflowViews: []` (`390 === 390` on all 9 views), `stewardMobileOverflow: false`, `mobileVillageChips: 9`, `qa-g7-mobile-*.png` |

## Log
- 2026-12-18 00:25 — spec opened on `main` (Obsidian not running; actor notes & summary mirrored in `.data/qa/INK-11/`)
- 2026-12-18 00:25 — level medium — spec: full UI/UX redesign of every panel view & subview inside existing internal/web/ boundaries, no tripwires
- 2026-12-18 00:26 — analyst doing — analyst started
- 2026-12-18 00:26 — researcher doing — analyst done: scope locked (Phase 1 polish prototype F1–F11 across all 9 views & subviews; Phase 2 1:1 port to internal/web/ over existing APIs)
- 2026-12-18 00:27 — researcher doing — researcher started
- 2026-12-18 00:28 — architect doing — researcher done: inventoried all 9 live views & 6 subview tab bars vs prototype, ADR 0012/0017/0018/0019 & INK-6 constraints, and 26 web_test.go invariants
- 2026-12-18 00:30 — mode switched to subagents by owner (`$spec INK-11 subagents`); architect started
- 2026-12-18 00:32 — hard critic Pass 1 settled (4 blocks, 5 should, 2 note → 8-task 4-wave DAG + shell-contract.md + full CSP walk)
- 2026-12-18 00:33 — architect blocked — 2 decision questions (Q1–Q2) sent to Inbox via `agentink-cli ask` (`ink-11-architect-r1`)
- 2026-12-18 00:35 — architect doing — answered (Q1=A "Możesz edytować backend", Q2=A pause after Phase 1 prototype)
- 2026-12-18 00:35 — developer doing — architect done: 8-task 4-wave plan & G1–G7 gate table written (medium, subagents, ADR: none, Mechanism: none); starting Wave 1 (T1 prototype polish)
- 2026-12-18 00:44 — developer paused at Q2=A checkpoint — T1 & G1 PASS (`rg -c 'style='` = 0, 9/9 views & 6/6 `.area-views` verified at `1440×900` & `390×844`, zero console errors, zero overflow); awaiting owner visual sign-off before Wave 2 (`T2`) → Wave 3 parallel (`T3–T6b`) → Wave 4 (`T7`)
- 2026-12-18 00:59 — prototype tweaked per owner sign-off: EN/PL in Profile (default `en`), Village Inspector drops below map when Steward AI chat is open, redesigned Build Mode bar without helper text; owner approved ("lecimy")
- 2026-12-18 01:33 — developer & qa done — Wave 2 (`T2` + `shell-contract.md`), Wave 3 parallel (`T3 ‖ T4 ‖ T5 ‖ T6a ‖ T6b`), Wave 4 (`T7`), and all gates `G1–G7` PASS (`28/28` `internal/web`, `17/17` `just web-test`, `e2e` PASS, live rebuilt `bin/agentink-service` verified on `1440×900` & `390×844`)
- 2026-12-18 11:36 — spec closed & archived — post-QA polish landed (slim Estate Steward header `41px` with window/trash/⤢/✕ icons, collapsible `provider: model` + brain-effort shortcut & unified composer, Missions 1:1 layout with `Profile: all` & DSL card above Activity, monolithic `styles.css` split into `internal/web/assets/styles/00–09*.css` bundled in `internal/web/web.go`)

## Post-mortem (concise)
- **What worked:** Splitting Phase 1 (prototype polish + visual sign-off) from Phase 2 (`shell-contract.md` + 5 parallel view workers + final integration) delivered all 9 views & 6 `.area-views` bars cleanly with zero CSP violations.
- **Lessons carried forward:**
  1. Never append new spec CSS to a single file — add rules directly to the matching module under `internal/web/assets/styles/00–09*.css`.
  2. Never auto-collapse desktop sidebars (`Runs`, `Collection`) when opening docked Steward on `>= 1280px` viewports.
  3. On macOS, run `just e2e` with `TMPDIR=/private/tmp` (physical path, short Unix sockets).
