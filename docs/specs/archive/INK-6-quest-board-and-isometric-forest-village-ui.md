---
id: INK-6
title: Quest Board & Isometric Forest Village UI redesign with impeccable
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-6-quest-board-and-isometric-forest-village-ui
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-6, step/done, branch/main, status/done, area/web, ui]
---
<!-- spec-card -->

# INK-6 — Quest Board & Isometric Forest Village UI redesign with impeccable

## Summary
Redesigned the AgentInk embedded browser panel (`internal/web/`) into a cohesive, workflow-agnostic „Leśny zielnik” **World Map (1 Village = 1 Project)**, **Settlers-style Textured Isometric Pixel-Art Project Village** (9 modular transparent sprites including a **Garrison** standalone Mission Dispatch modal, top remaining-tasks HUD, overhead progress bars, Building Inspector, and 5-tool `Build / Edit Mode` persisted in `localStorage`), and **Wood & Parchment Quest Board** across all views and scroll dialogs over existing `/v1/*` APIs + SSE. Hardened `internal/web/web.go` nested static asset serving (`fs.ValidPath`, `default-src 'none'`, 4 exact MIME types, CLI isolation test) and split flat e-ink Typst PDF rules (`internal/pages/`, untouched) from tactile Browser Panel craft rules in `DESIGN.md` (`ADR 0003`, `ADR 0011`, `ADR 0012`).

## Shipped
- `8058711` feat(web): redesign browser panel into World Map, Settlers Village & Quest Board (INK-6)
- `c0b4787` docs(spec): record green QA gate for INK-6
- Live locally on `http://127.0.0.1:8090` via embedded `internal/web/` in `bin/agentink-service` (Light `#f8f3e6` default + Evening Dark `#15180f` toggle; zero Node/Vite/CDN; ~1.45 MB clean-room artwork pack `< 2 MB`).
- CI: none configured (`docs/specs/README.md`); local `just gate` and `just e2e` green on `8058711`.

| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | Tests, linters, `bin/agentink-cli` isolation from `internal/web`, clean-room provenance (`ADR 0003`) | local | `just gate` | exit 0; all Go & Python tests PASS (incl. `TestWebPackage_NotImportedByCLIBinary`), lint clean, `provenance: clean` | ✅ exit 0 at `8058711`; all Go packages PASS (incl. `TestWebPackage_NotImportedByCLIBinary`), `pytest` 32/32 PASS, `golangci-lint` (main + `e2e`) 0 issues, `ruff` & `mypy` clean, `provenance: clean` |
| G2 | E2E browser/agent/API loop & loopback security untouched (`/v1/devices` 404 on TCP, CSRF 403, 415) | local | `just e2e` | exit 0; `TestE2E` PASS | ✅ exit 0 at `8058711`; `TestE2E_AskToDelivery` PASS, `TestE2E_BrowserLoop` PASS |
| G3 | Typst e-ink PDF templates & OCR contracts untouched | local | `go test ./internal/pages/... -count=1` | exit 0; all `renderpage` / `publishpage` / `ingestink` tests PASS | ✅ exit 0 at `8058711`; `fonts` & `renderpage` PASS |
| G4 | Embedded artwork pack (`< 2 MB`, RGBA alpha on 9 sprites), nested asset MIME/traversal/`index.html` guards, HTML/CSS/JS CSP & XSS invariants, `DESIGN.md` split | local | `go test ./internal/web/... -count=1` | exit 0; all `TestWebHandler_*`, `TestWebPackage_*`, `TestDesignDoc_*` PASS | ✅ exit 0 at `8058711`; all 8 `internal/web` tests PASS |
| G5 | Live `bin/agentink-service` strict-CSP browser check: `0`-project empty state, `7`-project World Map (Q5 landing, Q6 6 pins + directory strip, Settlers bars, crimson beacon, `0/0` no `NaN%`), filter independence, Light `#f8f3e6` + Dark `#15180f`, WCAG AA contrast, keyboard `focus-visible`/ARIA & `prefers-reduced-motion` at `1440×900` & `1024×768` | local (`bin/agentink-service` + `agent-browser`) | Run isolated `bin/agentink-service` (`0` repos then `7` repos incl. blocked spec, CRITICAL question, archived `INK-3`, `0/0` spec); inspect via `agent-browser` | `agent-browser errors` empty; all checks green; screenshots saved under `.data/qa/INK-6/` | ✅ `0`-repo empty state + `1`-repo Village landing + `7`-repo World Map (6 pins `overlaps: []` at `1440×900` & `1024×768`, 7 in `All Settlements`, `overflowX: false`, 2 beacons / 1 critical, zero `NaN%`, filter-independent, Light `#f8f3e6` 13.02:1 / Dark `#15180f` 14.42:1 contrast, `:focus-visible` solid outline, `prefers-reduced-motion` rule, zero errors; `.data/qa/INK-6/qa-g5-{empty,world-1440,world-1024,dark}.png`) |
| G6 | Live Project Village + Settlers HUD + overhead bars + `Oak Archive` archived specs + all 5 Build Mode tools (`Place`, `Move`, `Paint Road`, `Demolish`, `Reset Layout`) + Inspector rename/rebind reload persistence + filter independence | local (`bin/agentink-service` + `agent-browser`) | Enter Project Village, test filter independence, run all 5 Build Mode tools + rename/rebind, reload, verify persistence & `Reset Layout` | Zero errors; layout & custom labels persist across reload; `Reset Layout` restores 9 defaults; dialogs open from Inspector | ✅ 9/9 sprites loaded, overhead bars & HUD filter-independent, `Oak Archive` listed `INK-3`, Inspector opened `#spec-dialog` & `#question-dialog`; `Place` (`9→10`), `Move` (`0,0→1,0`), `Paint Road` (`8→9`), `Demolish` (`10→9`), rename `Herbarium Study→Botanical Lab` + area `web` persisted across `#village` reload, `Reset Layout` restored 9 defaults; zero errors (`.data/qa/INK-6/qa-g6-{village,build}.png`) |
| G7 | Live Garrison Mission Dispatch modal (`agy` & `Brief only` toggle, `prompt`, `model`, `effort`, `workflow`, `#tags`) with apostrophe + newline escaping & clipboard fallback | local (`bin/agentink-service` + `agent-browser`) | Click Garrison, submit `Check why agent's SSE\ndrops after sleep` with `#sse`, test both Q7 modes & Copy | POSIX-escaped single quotes, `workflow`, `#tags`, `project.path` present; copy succeeds with feedback; zero errors | ✅ Garrison sprite opened `#mission-dialog`; `agy CLI` emitted `cd '/private/tmp/ink6-qa/repos/alpha-grove'` + `agent'\''s SSE\ndrops after sleep` + `[Bug Investigation | #sse]`; `Brief only` emitted `[Mission | alpha-grove | Bug Investigation | gemini-2.5-pro | high | #sse]`; Copy showed fallback feedback; zero errors (`.data/qa/INK-6/qa-g7-garrison.png`) |
| G8 | Live Wood & Parchment Quest Board (workflow-agnostic stages, `Side Quests`, CAS move + `409` stale-hash conflict), Inbox (5 grouping modes + CRITICAL stamp guard), Plans, Spec dialog (Title above `#tags`, Markdown, collapsed `Agent Context`, read-only checklist), live SSE DOM update | local (`bin/agentink-service` + `agent-browser`) | Exercise Board move + `409` conflict, all 5 Inbox modes, CRITICAL stamp refusal & approval, Spec dialog, then mutate via API and observe SSE DOM update | All `INK-3` flows, `409` conflict feedback, and live SSE update succeed under strict CSP with zero errors; screenshots in `.data/qa/INK-6/` | ✅ 7 workflow columns + `Side Quests`; Spec dialog Title above `#tags`, Markdown `<strong>`/`<code>`, collapsed `Agent Context`, 5 read-only tasks, CAS move `ALP-1→QA`; external `agentink-cli spec log` triggered `409` (`stale spec_hash`) in `#s-action-error`; `Plans` showed `Dogfooding Hub`; Inbox verified all 5 group modes (`spec`/`area`/`plan`/`project`/`flat`) + CRITICAL stamp refusal & Approve (`3→2`); live `agentink-cli ask` updated DOM via SSE without reload (`2→3`, `sse: live`); zero errors (`.data/qa/INK-6/qa-g8-{board,inbox}.png`) |

## Decisions
- Q1 Village & World Map model → World Map (`1 Village = 1 Project`) + Settlers-style Project Village with top HUD, overhead task bars, and 5-tool Build Mode in `localStorage` · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) (no new ADR; reversible inside `internal/web/`).
- Q2 Visual craft & e-ink boundary → Textured Isometric Pixel-Art Floating Island + 9 transparent RGBA pixel sprites + Illustrated Parchment World Map + Wood & Parchment Quest Board; `DESIGN.md` splits flat e-ink Typst PDF rules (`internal/pages/`) from tactile Browser Panel rules (`internal/web/`).
- Q3 Consistency & theme → Cohesive „Leśny zielnik” styling across all 5 views and scroll dialogs; Light `#f8f3e6` default + Evening Dark `#15180f` toggle.
- Q4 Garrison & workflow generality → Option A: Garrison Mission Dispatch UI + workflow-agnostic `WorkflowDefinition` adapter (with `Other` fallback) in `INK-6`; generalized `workflow` API + live `rex` execution queued in `INK-4`.
- Q5 Default landing view → Option A: Smart landing (`Project Village` when 1 project, `World Map` when 0 or ≥ 2; URL hash overrides).
- Q6 World Map scaling (>4 repos) → Option A: Up to 6 non-overlapping map pins + compact `All Settlements` directory strip below for all `1..N` projects.
- Q7 Garrison clipboard format → Option A: Two-mode toggle (`agy` CLI default + `Brief only` plain text, POSIX single-quote escaped, saved in `localStorage`, selectable `<textarea readonly>` fallback).

## Open
- Generalized `workflow` API (custom states, rules & transitions beyond `specflow`), live `rex` Garrison mission execution & live agent avatars → `INK-4` (`docs/plans/dogfooding-hub.md`).
- Python LightOCR worker, PDF decision loop & Supernote/Boox reader integration → `INK-5` (`docs/plans/dogfooding-hub.md`).

Working notes: `git show c0b4787:docs/specs/INK-6-quest-board-and-isometric-forest-village-ui.md` · vault `Tickets/INK-6-quest-board-and-isometric-forest-village-ui/` (scratchpad mirror)

## Log
- 2026-12-15 15:18 — spec opened on `main` (allocated `INK-6` to avoid colliding with `INK-4` and `INK-5` reserved in `docs/plans/dogfooding-hub.md`)
- 2026-12-15 15:18 — level medium — owner: medium
- 2026-12-15 15:18 — analyst doing — analyst started
- 2026-12-15 15:18 — analyst blocked — 3 questions waiting on the user (Q1–Q3)
- 2026-12-15 16:14 — analyst doing — answered (owner confirmed textured Pixel-Art Settlers Island + World Map + Build Mode + Wood & Parchment Quest Board across all views)
- 2026-12-15 16:14 — researcher doing — analyst done: scope & visual direction locked via prototypes
- 2026-12-15 16:15 — architect doing — researcher done: existing /v1/* APIs suffice; web.go asset MIME/path & strict CSP CSSOM constraints documented
- 2026-12-15 16:22 — owner scope addendum (Q4 = A): add Garrison building + standalone Mission Dispatch modal (prompt/model/effort/workflow copyable command) and workflow-agnostic stage adapter in INK-6; generalized `workflow` API (custom states, rules & transitions beyond `specflow`) + live Rex dispatch recorded in `INK-4` (`docs/plans/dogfooding-hub.md`)
- 2026-12-15 16:40 — architect blocked — 3 questions waiting on the user (Q5–Q7; fresh hard critic Pass 1 settled: 6 blocks, 5 should, 3 note)
- 2026-12-15 16:48 — architect doing — answered (owner confirmed 5A smart landing, 6A 6 map pins + All Settlements strip, 7A agy/Brief only toggle)
- 2026-12-15 16:48 — developer doing — architect done: 6-task plan & G1–G8 gate table written (medium, ADR: none, Mechanism: none)
- 2026-12-15 17:15 — qa doing — developer done: 8058711 feat(web): redesign browser panel into World Map, Settlers Village & Quest Board (INK-6)
- 2026-12-15 17:26 — done doing — qa done: gate green (G1–G8 all PASS at 8058711, zero console/CSP errors, 9 screenshots in .data/qa/INK-6/)
- 2026-12-15 17:27 — done done — closed (archived to docs/specs/archive/INK-6-quest-board-and-isometric-forest-village-ui.md; docs/plans/dogfooding-hub.md updated; summary deleted)
