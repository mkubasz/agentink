---
id: INK-12
title: Orders & Base Plans Go backend persistence and final prototype UI parity polish
step: done
status: done
mode: subagents
level: high
branch: main
repo: agentink
vault: Tickets/INK-12-orders-plans-backend-and-panel-parity-polish
created: 2026-12-18
updated: 2026-12-18
tags: [spec/INK-12, step/done, branch/main, status/done, area/web, area/api, ui]
---
<!-- spec-card -->

# INK-12 — Orders & Base Plans Go backend persistence and final prototype UI parity polish

## Summary
Closed the remaining two gaps left after `INK-11`: (1) final prototype parity refinements across the browser panel (horizontal Quest Board collapsed bar above columns, desktop default-open `Orders` Collection sidebar, and live `Estate Steward` Spotlight wired to Steward's `spotlight_in_panel` tool and Viz Studio `Highlight in Panel`), and (2) durable Go backend persistence for `Orders` (`internal/orders/`, atomic `0600` `<data>/orders.json`, `/v1/orders*`, one-time `localStorage` migration, debounced prompt saves, bounded Steward/heuristic Improvement Pipeline, and lightweight UI CRUD) and writable `Base Plans` (`internal/specflow/manageplan/`, project-scoped `POST`/`PATCH`, `plan_hash` CAS frontmatter `health` persistence with `Auto` reset, and DuckDB projection).

## Shipped
- **Backend (`T1`–`T3`, `T8`):** `internal/platform/api/{orders.go,types.go}`, `internal/orders/{domain,manage}/`, `internal/specflow/{domain,manageplan}/`, `internal/platform/duckindex/`, `internal/app/{orders.go,orders_plans_test.go,app.go}`, `justfile` (`smoke-orders-live`), `e2e/orders_plans_test.go`, `docs/architecture/security.md` (rows `#27`–`#28`), accepted [ADR 0020](../../adr/0020-orders-bounded-context-and-writable-base-plans.md).
- **Frontend (`T4`–`T7`):** `internal/web/assets/styles/{03-board-plans.css,06-orders.css,09-responsive.css}`, `internal/web/assets/app/{kanban-plans.js,orders.js,village.js,inbox.js}`, `internal/web/assets/{steward-tools.js,steward/viz-modal.js,steward/i18n.js,index.html,app.js}`, `internal/web/web_test.go` (`TestINK12_PanelParityAndGuardrails`), `internal/web/tests/{plans-kanban,orders,spotlight}.test.mjs`.
- **Commit note:** Left uncommitted in the working tree because shared files (`app.js`, `index.html`, `app.go`, `web_test.go`, `justfile`) also hold pre-existing uncommitted `INK-11`/parallel hunks on `main` (per `spec-close.md` shared-file rule). Rebuilt `bin/agentink-service` & `bin/agentink-cli` locally; restart live `agentink-service` to activate changes on `127.0.0.1:8090`.

| Row | Behaviour | Place | Command / Proof | Result |
|---|---|---|---|---|
| **G1** | Horizontal `#kanban-collapsed-dock` above `#kanban-board` (`#kanban-peek` beside board, click/Show all/drag-drop, zero overflow at `1440×900` & `390×844`) | `local` | `go test ./internal/web/... -run '^TestINK12' -count=1` + live rebuilt `bin/agentink-service` (`agent-browser`, `1440×900` & `390×844`) | ✅ PASS (`flexDirection: "row"`, `dockBottom: 271 <= boardTop: 281`, `collapsedPills: 6 → 5`, `afterShowAll: true`, `peekBesideBoard: true`, `1440/1440` & `390/390` `overflowX: false`; `.data/qa/INK-12/qa-g1-board-{desktop,mobile}.png`) |
| **G2** | `Orders` Collection sidebar expanded by default on desktop (`>= 1280px`) across reload & Steward toggle; `#orders-panel-toggle` session-only | `local` | `node --test internal/web/tests/orders.test.mjs` + live rebuilt `bin/agentink-service` (`1440×900`) | ✅ PASS (`stewardOpened: true`, `collapsedBefore/WithSteward/AfterSteward/AfterReload: false`, `collapsedAfterManual: true`, `overflowX: false`) |
| **G3** | Live Viz Studio `Highlight in Panel` + non-mutating `spotlight_in_panel` (outside `WRITE_TOOL_NAMES`, async filter/column reveal, scroll+pulse, structured not-found) | `local` | `node --test internal/web/tests/spotlight.test.mjs` + `go test ./internal/web/... -run '^TestINK12' -count=1` + live browser check | ✅ PASS (`8/8` spotlight tests, `vizOpenBefore: true` → `vizClosedAfter: true` → `pulsed: ["spec-card is-steward-spotlight"]`; `.data/qa/INK-12/qa-g3-spotlight.png`) |
| **G4** | Orders Go backend (`/v1/orders*`) durable `0600` atomic persistence, `LocalLaunchGuard`, `LoopbackGuard`, pointer-field `PUT`, payload caps (`400`/`413`) | `local` | `go test ./internal/orders/... ./internal/app/... -run '^TestOrders' -count=1` | ✅ PASS (`internal/orders/{domain,manage}`, `internal/app`, `0600` perms, `403`/`413`/`415`/`409` verified) |
| **G5** | One-time atomic/idempotent `localStorage['agentink-orders:v1']` migration (post-2xx marker, deduped `loadPromise`, preserves edits, malformed skip, zero resurrection) | `local` | `go test ./internal/orders/... -run '^TestOrdersImport' -count=1` + `node --test internal/web/tests/orders.test.mjs` + live browser check | ✅ PASS (all migration cases A–D + delete-all non-resurrection + live `migratedMarker: true`) |
| **G6** | Orders UI parity: debounced serialized prompt save, `#orders-local-badge` & `localBadge*` removed, Retry banner when unreachable, CRUD UI (`D2`, EN/PL) | `local` | `node --test internal/web/tests/orders.test.mjs` + `go test ./internal/web/... -run '^TestINK12' -count=1` + live browser check | ✅ PASS (`13/13` orders tests, `localBadgeExists: false`, prompt persisted across reload, `+ New Order` `3 → 4` & two-click Delete `4 → 3`; `.data/qa/INK-12/qa-g2-orders-desktop.png`) |
| **G7** | Orders `Run Improvement Cycle` (`D1`): `Steward AIProvider` via `Completer`, `90s` timeout, per-order `409` / global `429`, `ApplyRunResult` concurrent-`PUT` safety, labeled AI vs offline heuristic, zero CLI calls on `Config{}` | `local` | `go test ./internal/orders/... ./internal/app/... -run '^TestOrdersRun' -count=1` + `just race` + live browser check | ✅ PASS (`TestOrdersRun*` & full repo `just race` green; live offline `runMode: "heuristic"`, `hasFallbackBanner: true`, `runError: null`) |
| **G8** | Optional live `Steward AIProvider` run verification (`D1` / Q1=A; does not block close) | `paid` *(owner-started, optional)* | `just smoke-orders-live` | ⏭ not run — optional paid live recipe per owner `D1` (`Q1 → A`, `01MA4CY75MSKQ902VVD1BZ1DT0`, 2026-12-18) |
| **G9** | Base Plans `POST /v1/projects/{slug}/plans` & `+ New Plan` dialog (`LocalLaunchGuard`, slug validation, `EvalSymlinks` ancestor containment, `0755`/`0644`, frontmatter + `<!-- spec-queue -->`, 0-projects guard) | `local` | `go test ./internal/specflow/manageplan/... ./internal/app/... -run '^TestPlanCreate' -count=1` + `node --test internal/web/tests/plans-kanban.test.mjs` + live browser check | ✅ PASS (`7/7` kanban-plans tests + live dialog created `0644` `docs/plans/qa-live-plan.md` with frontmatter & `<!-- spec-queue -->`; `.data/qa/INK-12/qa-g9-plans-{desktop,mobile}.png`) |
| **G10** | Base Plans `PATCH /v1/projects/{slug}/plans/{id}` health persistence (`LocalLaunchGuard`, `LockWrite()`, `plan_hash` CAS `409`, canonical `snake_case` + `Auto` clear, body intact, `# Heading` fallback, `agentink-cli plan ls\|next`, DuckDB rebuild) | `local` | `go test ./internal/specflow/domain/... ./internal/specflow/manageplan/... ./internal/platform/duckindex/... -run '^TestPlan' -count=1` + `TMPDIR=/private/tmp go test ./e2e/ -count=1 -tags e2e -v -run '^TestE2E_OrdersAndPlans$'` | ✅ PASS (unit, E2E DuckDB rebuild, and live `at_risk` reload + `Auto` clear preserving body byte-for-byte) |
| **G11** | Full repo guardrails, `ADR 0001` import rules, CLI/DuckDB/web isolation, strict CSP, modular CSS, race detector, full E2E | `local` | `just race && just web-check && just web-test && TMPDIR=/private/tmp just e2e && golangci-lint` | ✅ PASS (`just race` full repo, `46` worker + `5` scout-lab + `45/45` Node `just web-test`, `4/4` `just e2e`, `golangci-lint` `0 issues` on diff + `e2e/`, `0` console/page errors; 2 unrelated parallel-work items noted in `## Open`) |

## Decisions
- **D1 (`Q1 → A`, `01MA4CY75MSKQ902VVD1BZ1DT0`, 2026-12-18):** `Run Improvement Cycle` uses `Steward AIProvider` in `agentink-service` + clearly labeled deterministic offline heuristic fallback + free fake runner in `just gate` and optional live `just smoke-orders-live` · [ADR 0020](../../adr/0020-orders-bounded-context-and-writable-base-plans.md)
- **D2 (`Q2 → A`, `01MA4CYS4ZA63JG62H7P1QQWNE`, 2026-12-18):** Lightweight Orders CRUD UI controls (edit `name`/`role`/`model`/`tags`/`rubric` + two-click delete for Orders and `Golden Tests`) wired to `/v1/orders` · [ADR 0020](../../adr/0020-orders-bounded-context-and-writable-base-plans.md)
- **D3 (`Q3 → A`, `01MA4F2NG1BA5BRY2EZCH4QK4W`, 2026-12-18):** Dedicated bounded context `internal/orders/` + atomic `0600` `<data>/orders.json` + thin `Completer` adapter in `internal/app/orders.go` · [ADR 0020](../../adr/0020-orders-bounded-context-and-writable-base-plans.md)
- **D4 (`Q4 → A`, `01MA4F30NHSQZT82F0E70PCB65`, 2026-12-18):** Canonical `snake_case` (`on_track` | `at_risk` | `off_track`, `""` = auto) in `docs/plans/*.md` frontmatter & API + `Auto` reset option in UI · [ADR 0020](../../adr/0020-orders-bounded-context-and-writable-base-plans.md)
- **D5 (`Q5 → A`, `01MA4F3DCMEC9MRG5D607KSY61`, 2026-12-18):** Approved 8-task 5-wave parallel subagent plan (`T1||T2` → `T3` → `T4||T5||T6` → `T7` → `T8`) and `G1`–`G11` gate table.

## Open
- Optional live LLM smoke run (`G8`: `just smoke-orders-live`) remains available for owner execution whenever desired.
- Outside `INK-12` (observed during QA): (1) intermittent timing flake in untouched `internal/app/hooks_test.go:397` (`TestPiHookExtensionExecutesAndDeduplicatesInNode`, passes under `just race`); (2) untracked parallel fixture `./.data/qa/INK-13/prototype/changes.json` matched `just provenance` (all `INK-12` paths clean).
- Commit of `INK-12` changes awaits separating or committing alongside pre-existing uncommitted `INK-11`/parallel hunks on shared files (`app.js`, `index.html`, `app.go`, `web_test.go`, `justfile`).

## Log
- 2026-12-18 11:36 — spec opened (`level: medium`, `mode: subagents`) as the direct follow-up to closed `INK-11`
- 2026-12-18 11:46 — analyst started
- 2026-12-18 11:50 — level high — analyst: 5 tripwires fire (new /v1/orders & /v1/plans write API, migration & frontmatter rewrite, durable eval/pipeline state, >2 areas, amends ADR 0012)
- 2026-12-18 11:59 — 2 analyst questions waiting on owner (ink12-analyst-r1)
- 2026-12-18 12:04 — answered ink12-analyst-r1: Q1=A, Q2=A
- 2026-12-18 12:08 — analyst done: scope locked at high, Q1=A & Q2=A confirmed; researcher started
- 2026-12-18 12:22 — researcher done: all 5 seams & constraints verified; architect started
- 2026-12-18 12:37 — 3 architect questions waiting on owner (ink12-architect-r1)
- 2026-12-18 12:39 — answered ink12-architect-r1: Q3=A, Q4=A, Q5=A
- 2026-12-18 12:42 — architect done (Q3-Q5=A, ADR 0020 proposed); developer Wave 1 (T1 || T2) started
- 2026-12-18 13:38 — developer Round 1 review (tree 8035d0cc3e816ce88a8eeb4c084d755345e1c2d2): 0 blocks, 4 should, 5 note; fixing S1–S4 & N1–N5
- 2026-12-18 13:46 — developer Round 2 delta review (tree 90eb7b1f7ef5eb01f8c10cb90b2b439923932e73): 0 blocks, 0 should, 1 note (settled via `TestOrdersHandler_RunSemaphorePrecedesGet`)
- 2026-12-18 13:50 — developer done; qa started
- 2026-12-18 14:18 — qa done: G1–G7 & G9–G11 green (incl. live rebuilt `bin/agentink-service` at `1440×900` & `390×844`, mobile kanban `+13px` overflow caught & fixed); G8 optional per D1; ADR 0020 accepted; closed & archived
- 2026-12-18 14:19 — qa green (G1-G11, G8 optional per D1); ADR 0020 accepted; closed
