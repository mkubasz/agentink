---
id: INK-6
title: Quest Board & Isometric Forest Village UI redesign with impeccable
step: qa
status: doing
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-6-quest-board-and-isometric-forest-village-ui
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-6, step/qa, branch/main, status/doing, area/web, ui]
---
<!-- spec-card -->

# INK-6 — Quest Board & Isometric Forest Village UI redesign with impeccable

## Summary
Redesign the AgentInk embedded browser panel (`internal/web/`) into a cohesive, **workflow-agnostic** **World Map (Projects = Villages)**, **Settlers-style Textured Isometric Pixel-Art Project Village** (modular building sprites including a **Garrison** mission-dispatch dialog with `prompt`/`model`/`effort`/`workflow` copyable command ready for `INK-4`, overhead task progress bars, top remaining-tasks HUD, interactive `Build / Edit Mode` in `localStorage`), and **Wood & Parchment Quest Board** across all views and scroll dialogs over existing `/v1/*` APIs + SSE, keeping Typst e-ink PDFs untouched (`DESIGN.md`, `ADR 0003`, `ADR 0011`, `ADR 0012`).

## Plan

- **Delivers:** Cohesive „Leśny zielnik” World Map (1 Village = 1 Project, smart landing per Q5, 6-slot + All Settlements scaling per Q6), Settlers-style Textured Isometric Pixel-Art Project Village (9 transparent building sprites incl. Garrison Mission Dispatch with `agy` / `Brief only` toggle per Q7, overhead task progress bars, top remaining-tasks HUD, Building Inspector, 5-tool Build/Edit Mode persisted in `localStorage`), workflow-agnostic `WorkflowDefinition` adapter, Wood & Parchment Quest Board, Inbox, Plans, Scroll Dialogs, hardened `internal/web/web.go` static asset serving, and updated `DESIGN.md` splitting flat e-ink Typst PDF rules from tactile Browser Panel craft rules.
- **Built by:** one implementer (`session` mode, `level: medium`).
- **Extra file:** none.
- **ADR:** none (`docs/adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md` governs `internal/web/`; all changes stay inside `internal/web/` and `DESIGN.md`, reversible by `git revert`).
- **Mechanism:** none (zero server-side state outliving a request; custom layouts and UI preferences live solely in browser `localStorage`).

### Tasks

- [x] 1. **Generate `garrison.png` & embed optimized clean-room artwork pack** *(Q2, Q4)* — generate `garrison.png` via built-in clean-room `image-generator` + local Go alpha slicer (`slice_sprites.go`), optimize 3 scenes (`1344×756` JPEG q=78) and 9 RGBA transparent pixel sprites (`200px` PNG) into `internal/web/assets/{img,sprites}/`. Proof: `go test ./internal/web/... -run '^TestWebHandler_ServesEmbeddedArtworkAndBudget$' -count=1` (verifies all 12 assets serve `200`, valid JPEG/PNG decode, RGBA alpha transparency on all 9 sprites, `public, max-age=86400`, combined `< 2 MB`).
- [x] 2. **Harden `internal/web/web.go` nested asset router, MIME table, traversal guards & CLI isolation test** *(Researcher #3, Critic `blocks` #1/#3)* — upgrade to `GET /assets/{path...}` with raw `fs.ValidPath` (no prior `path.Clean`), explicit `404` on `/assets/index.html` and directories, `Content-Security-Policy: default-src 'none'` on assets, 4 exact MIME types (`.css`, `.js`, `.png`, `.jpg`/`.jpeg`), plus `TestWebPackage_NotImportedByCLIBinary`. Proof: `go test ./internal/web/... -run '^TestWebHandler_ServesPanelAssetsAndInjectedFonts$|^TestWebHandler_RejectsTraversalAndUnknownAssets$|^TestWebPackage_NotImportedByCLIBinary$' -count=1`.
- [x] 3. **Update `internal/web/assets/index.html` for World Map, Village, Quest Board & Garrison dialog** *(Q1, Q3, Q4, Q5)* — semantic CSP-clean HTML (zero inline `style=` / `on*=`, preserving all `INK-3` IDs and `theme-init.js` before `styles.css`, adding `#view-world`, `#view-village`, `#mission-dialog`). Proof: `go test ./internal/web/... -run '^TestWebHandler_IndexHTMLInvariants$' -count=1`.
- [x] 4. **Author tactile „Leśny zielnik” CSS in `internal/web/assets/styles.css`** *(Q1, Q2, Q3, Q6)* — Light `#f8f3e6` default + Evening Dark `#15180f`, global `[hidden] { display: none !important; }`, World Map + All Settlements strip, Pixel-Art Floating Island + Settlers HUD + overhead bars + Build Mode grid overlay, Wood & Parchment Quest Board + `Side Quests`, Inbox/Plans/Scroll Dialogs, `:focus-visible`, `prefers-reduced-motion`, 1440px & 1024px layout. Proof: `go test ./internal/web/... -run '^TestWebHandler_StylesCSPSafeAndTokens$' -count=1`.
- [x] 5. **Implement workflow-agnostic World Map, Settlers Village, Build Mode, Garrison Dispatch & Quest Board in `internal/web/assets/app.js`** *(Q1, Q3–Q7, Critic `blocks` #2, `should` #1–#3)* — decoupled unfiltered `worldSpecs` (incl. archived) + `worldPendingInbox` vs tab filters, `WorkflowDefinition` adapter (with `Other` fallback), smart Q5 landing + `0`-project empty state, Q6 6-slot map + directory strip, CSSOM-only `el()`, 9-blueprint Village + 5-tool Build Mode (`0..7 × 0..7` bounds, 24-cap, cross-tab `storage` sync), Q7 Garrison (`agy` + `Brief only`, POSIX quote escaping, clipboard fallback), and all `INK-3` flows preserved. Proof: `go test ./internal/web/... -run '^TestWebHandler_AppJSSafetyInvariants$' -count=1`.
- [x] 6. **Split e-ink PDF vs Browser Panel tactile rules in `DESIGN.md`** *(Q2, Critic `blocks` #4)* — explicitly scope strict 1px flat / `#ffffff` OCR rules to `internal/pages/` Typst PDFs and document Browser Panel tactile rules under `## Browser Panel Rules (internal/web/)`. Proof: `go test ./internal/web/... -run '^TestDesignDoc_SplitsEinkAndBrowserPanelRules$' -count=1 && go test ./internal/pages/... -count=1 && just provenance`.

### Gate

Verification on final committed tree `8058711`: `PATH="/Users/mkubaszek/go/bin:$PATH" TMPDIR=/private/tmp/ink-test just gate` (exit 0) and `TMPDIR=/private/tmp/ink-test just e2e` (exit 0).

| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | Tests, linters, `bin/ink` isolation from `internal/web`, clean-room provenance (`ADR 0003`) | local | `just gate` | exit 0; all Go & Python tests PASS (incl. `TestWebPackage_NotImportedByCLIBinary`), lint clean, `provenance: clean` | ✅ exit 0 at `8058711`; all Go packages PASS (incl. `TestWebPackage_NotImportedByCLIBinary`), `pytest` 32/32 PASS, `golangci-lint` (main + `e2e`) 0 issues, `ruff` & `mypy` clean, `provenance: clean` |
| G2 | E2E browser/agent/API loop & loopback security untouched (`/v1/devices` 404 on TCP, CSRF 403, 415) | local | `just e2e` | exit 0; `TestE2E` PASS | ✅ exit 0 at `8058711`; `TestE2E_AskToDelivery` PASS, `TestE2E_BrowserLoop` PASS |
| G3 | Typst e-ink PDF templates & OCR contracts untouched | local | `go test ./internal/pages/... -count=1` | exit 0; all `renderpage` / `publishpage` / `ingestink` tests PASS | ✅ exit 0 at `8058711`; `fonts` & `renderpage` PASS |
| G4 | Embedded artwork pack (`< 2 MB`, RGBA alpha on 9 sprites), nested asset MIME/traversal/`index.html` guards, HTML/CSS/JS CSP & XSS invariants, `DESIGN.md` split | local | `go test ./internal/web/... -count=1` | exit 0; all `TestWebHandler_*`, `TestWebPackage_*`, `TestDesignDoc_*` PASS | ✅ exit 0 at `8058711`; all 8 `internal/web` tests PASS |
| G5 | Live `bin/inkd` strict-CSP browser check: `0`-project empty state, `7`-project World Map (Q5 landing, Q6 6 pins + directory strip, Settlers bars, crimson beacon, `0/0` no `NaN%`), filter independence, Light `#f8f3e6` + Dark `#15180f`, WCAG AA contrast, keyboard `focus-visible`/ARIA & `prefers-reduced-motion` at `1440×900` & `1024×768` | local (`bin/inkd` + `agent-browser`) | Run isolated `bin/inkd` (`0` repos then `7` repos incl. blocked spec, CRITICAL question, archived `INK-3`, `0/0` spec); inspect via `agent-browser` | `agent-browser errors` empty; all checks green; screenshots saved under `.data/qa/INK-6/` | ✅ `0`-repo empty state + `1`-repo Village landing + `7`-repo World Map (6 pins `overlaps: []` at `1440×900` & `1024×768`, 7 in `All Settlements`, `overflowX: false`, 2 beacons / 1 critical, zero `NaN%`, filter-independent, Light `#f8f3e6` 13.02:1 / Dark `#15180f` 14.42:1 contrast, `:focus-visible` solid outline, `prefers-reduced-motion` rule, zero errors; `.data/qa/INK-6/qa-g5-{empty,world-1440,world-1024,dark}.png`) |
| G6 | Live Project Village + Settlers HUD + overhead bars + `Oak Archive` archived specs + all 5 Build Mode tools (`Place`, `Move`, `Paint Road`, `Demolish`, `Reset Layout`) + Inspector rename/rebind reload persistence + filter independence | local (`bin/inkd` + `agent-browser`) | Enter Project Village, test filter independence, run all 5 Build Mode tools + rename/rebind, reload, verify persistence & `Reset Layout` | Zero errors; layout & custom labels persist across reload; `Reset Layout` restores 9 defaults; dialogs open from Inspector | ✅ 9/9 sprites loaded, overhead bars & HUD filter-independent, `Oak Archive` listed `INK-3`, Inspector opened `#spec-dialog` & `#question-dialog`; `Place` (`9→10`), `Move` (`0,0→1,0`), `Paint Road` (`8→9`), `Demolish` (`10→9`), rename `Herbarium Study→Botanical Lab` + area `web` persisted across `#village` reload, `Reset Layout` restored 9 defaults; zero errors (`.data/qa/INK-6/qa-g6-{village,build}.png`) |
| G7 | Live Garrison Mission Dispatch modal (`agy` & `Brief only` toggle, `prompt`, `model`, `effort`, `workflow`, `#tags`) with apostrophe + newline escaping & clipboard fallback | local (`bin/inkd` + `agent-browser`) | Click Garrison, submit `Check why agent's SSE\ndrops after sleep` with `#sse`, test both Q7 modes & Copy | POSIX-escaped single quotes, `workflow`, `#tags`, `project.path` present; copy succeeds with feedback; zero errors | ✅ Garrison sprite opened `#mission-dialog`; `agy CLI` emitted `cd '/private/tmp/ink6-qa/repos/alpha-grove'` + `agent'\''s SSE\ndrops after sleep` + `[Bug Investigation | #sse]`; `Brief only` emitted `[Mission | alpha-grove | Bug Investigation | gemini-2.5-pro | high | #sse]`; Copy showed fallback feedback; zero errors (`.data/qa/INK-6/qa-g7-garrison.png`) |
| G8 | Live Wood & Parchment Quest Board (workflow-agnostic stages, `Side Quests`, CAS move + `409` stale-hash conflict), Inbox (5 grouping modes + CRITICAL stamp guard), Plans, Spec dialog (Title above `#tags`, Markdown, collapsed `Agent Context`, read-only checklist), live SSE DOM update | local (`bin/inkd` + `agent-browser`) | Exercise Board move + `409` conflict, all 5 Inbox modes, CRITICAL stamp refusal & approval, Spec dialog, then mutate via API and observe SSE DOM update | All `INK-3` flows, `409` conflict feedback, and live SSE update succeed under strict CSP with zero errors; screenshots in `.data/qa/INK-6/` | ✅ 7 workflow columns + `Side Quests`; Spec dialog Title above `#tags`, Markdown `<strong>`/`<code>`, collapsed `Agent Context`, 5 read-only tasks, CAS move `ALP-1→QA`; external `ink spec log` triggered `409` (`stale spec_hash`) in `#s-action-error`; `Plans` showed `Dogfooding Hub`; Inbox verified all 5 group modes (`spec`/`area`/`plan`/`project`/`flat`) + CRITICAL stamp refusal & Approve (`3→2`); live `ink ask` updated DOM via SSE without reload (`2→3`, `sse: live`); zero errors (`.data/qa/INK-6/qa-g8-{board,inbox}.png`) |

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
