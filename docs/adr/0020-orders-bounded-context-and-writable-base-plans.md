# 0020 — Orders bounded context (`internal/orders/`) and writable Base Plans (`docs/plans/*.md`)

- **Status:** accepted (2026-12-18 — accepted on `INK-12` QA green gates `G1`–`G7`, `G9`–`G11`); the `/run` and `/decision` clauses of decision 1 are superseded by [0075](0075-improvement-runs-with-a-writer-and-a-judge.md)
- **Date:** 2026-12-18
- **Spec:** [INK-12](../specs/archive/INK-12-orders-plans-backend-and-panel-parity-polish.md) · **Decision points:** `D1` (`01MA4CY75MSKQ902VVD1BZ1DT0`), `D2` (`01MA4CYS4ZA63JG62H7P1QQWNE`), `D3` (`01MA4F2NG1BA5BRY2EZCH4QK4W`), `D4` (`01MA4F30NHSQZT82F0E70PCB65`), `D5` (`01MA4F3DCMEC9MRG5D607KSY61`)
- **Amends:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md), [ADR 0018](0018-steward-estate-agent-and-agnostic-ai-providers.md)

## Context

After closing `INK-11` (`docs/specs/archive/INK-11-full-panel-ui-ux-redesign-from-prototype.md:70`), two durable-state gaps remained in the local AgentInk browser hub:

1. **Orders lived only in browser `localStorage['agentink-orders:v1']` (`internal/web/assets/app/orders.js:6,249-271,338-369`):** User-edited prompt templates, versions, rubrics, pipeline sign-offs, and golden tests could be lost on storage clear or port change, could not be accessed by `agentinkd`/Steward, lacked UI delete/metadata controls, and simulated `Run Improvement Cycle` with a hardcoded JS string append instead of invoking a real backend runtime.
2. **Base Plans were read-only (`internal/app/app.go:679`, `internal/specflow/domain/parser.go:125-148`, `internal/web/assets/app/kanban-plans.js:114,1393-1406,2316-2332`):** Only `GET /v1/plans` existed, `ParsePlanFile` did not read YAML frontmatter or compute a CAS hash, clicking `+ New Plan` redirected to Garrison Mission Dispatch, and `Health` changes mutated only an in-memory JS `Map` (`planUi.healthOverrides`) that reset on reload.

Governing constraints from existing ADRs and code:
- `ADR 0001` & `internal/arch/arch_test.go:21-85,128-184`: bounded contexts under `internal/<ctx>/` cannot import sibling contexts; only `internal/app/` wires cross-context adapters; `cmd/agentink-cli` and `internal/platform/{api,client,config}` never import `duckindex`, `duckdb-go`, or `internal/web`.
- `ADR 0012` & `docs/architecture/security.md`: repo markdown writes verify `EvalSymlinks` repo containment and SHA-256 CAS under `specstore.LockWrite()` (preserving tracked file mode `0644`); private `<data>/` files use `0600` under `0700` dirs; TCP write/eval routes require `httpapi.LocalLaunchGuard` and pass `httpapi.LoopbackGuard` (`Content-Type: application/json` on all non-`GET` methods, including `DELETE` and bodyless `POST`); `hub.duckdb` is disposable and recreated on every startup (`internal/platform/duckindex/duckindex.go:116-135`).
- `ADR 0018:40` & `internal/app/knowledge.go:117-123`: `app.New` opens `steward.json` via `OpenVault(..., nil)` which probes host `PATH` for 5 enabled CLIs; zero-value `config.Config{}` in tests must never execute external CLIs or network requests.

## Decision

1. **New bounded context `internal/orders/` with atomic `<data>/orders.json` (`0600`) storage (`D1`, `D2`, `D3`):**
   - `internal/orders/domain/` owns Order validation, payload size/count caps, pointer-field partial-update semantics (`UpdateOrderRequest`), starter defaults, pure `DecidePromote`/`DecideReject` transitions, a narrow `Completer` interface, a deterministic offline heuristic evaluator, and a thread-safe `Store` persisting `<data>/orders.json` (`0700` dir / `0600` file via `CreateTemp` → `Write` → `Sync` → `Close` → `Chmod(0o600)` → `Rename`) with an explicit `initialized` boolean so starter orders never overwrite or resurrect user edits.
   - `internal/orders/manage/` exposes `/v1/orders`, `/v1/orders/import` (idempotent legacy `camelCase` + `snake_case` merge), `/v1/orders/{id}` (`GET`/`PUT`/`DELETE`), `/v1/orders/{id}/run`, and `/v1/orders/{id}/decision`. All TCP write/import/eval routes wrap in `httpapi.LocalLaunchGuard`. `*http.MaxBytesError` maps explicitly to `413 Request Entity Too Large`.
   - `POST /v1/orders/{id}/run` clears `http.Server.WriteTimeout` via `http.NewResponseController(w).SetWriteDeadline(time.Time{})`, enforces a `90s` per-run context timeout (below browser `apiFetch` `timeoutMs: 120_000`), enforces a per-Order exclusive lock (`409 Conflict` on concurrent `/run`, `/decision`, or `DELETE`) plus a global capacity-2 semaphore (`429 Too Many Requests`), and commits via `store.ApplyRunResult` under `mu.Lock()` updating only `pipeline` fields and matching `golden_tests[].cand_status` by `id` so concurrent `PUT` edits are preserved.
   - `internal/app/orders.go` bridges `stewarddomain.Vault` → `ordersdomain.Completer` without cross-context imports, emits SSE `OrdersUpdated`, gates zero-value `config.Config{}` to `"heuristic"` via `ordersEvalMode()` (matching `knowledgeAutoMode()`), and exposes `func (a *App) SetOrdersCompleter(c ordersdomain.Completer)` for deterministic fake-AI tests. Live provider verification is an optional owner-started `just smoke-orders-live` recipe (zero paid calls in `just gate` or `just e2e`).
   - *Note, 2026-12-25:* `/run`, `/decision`, the heuristic evaluator, `ordersEvalMode()` and `just smoke-orders-live` are gone, superseded by [ADR 0075](0075-improvement-runs-with-a-writer-and-a-judge.md).
2. **Project-scoped writable Base Plans (`internal/specflow/manageplan/`) and canonical `snake_case` `health` (`D4`):**
   - Adds `POST /v1/projects/{slug}/plans` and `PATCH /v1/projects/{slug}/plans/{id}` wrapped in `httpapi.LocalLaunchGuard` on TCP.
   - Extends `api.PlanView` (`internal/platform/api/types.go`) and `duckindex` `plans` table (`schema.go`, `workspace.go`, `queries.go`) with additive `health` (`omitempty`, canonical `on_track` | `at_risk` | `off_track`, `""` = auto-computed) and `plan_hash` (SHA-256 hex), preserving all existing `GET /v1/plans` fields and `agentink-cli plan ls|next` behavior.
   - `domain.SafeNewFilePath` verifies `EvalSymlinks` containment of every existing ancestor before creating missing `docs/plans/` (`0755`) and writing `<slug>.md` (`0644`). `domain.RewritePlanHealthFrontmatter` runs under `specstore.LockWrite()` with `plan_hash` CAS (`409 Conflict` on mismatch), inserts/updates/removes YAML frontmatter `health` (preserving tracked file mode and every byte of markdown body, `# Heading`, `<!-- spec-queue -->`, and `## Progress`), and `ParsePlanFile` preserves `# Heading`-first title precedence with frontmatter fallback.
   - Base Plans UI provides `#plan-create-dialog` and adds an `Auto (computed)` option in `#plan-health-select` that sends `health: ""` to remove the frontmatter override.
3. **Panel parity, ESM testability & non-mutating Steward Spotlight (`D5`):**
   - Touched frontend modules use relative ESM imports (`../core/dom.js`, `../steward/i18n.js`, `../ui-primitives.js`) so the exact same files run in browsers and native `node --test` (`just web-test`).
   - Estate Steward adds `spotlight_in_panel` outside `WRITE_TOOL_NAMES` backed by `async host.spotlight(target)` (syncing DOM filter inputs, awaiting `refreshAll()`/`ordersController.load()` when server-backed filters change, scrolling/pulsing `.is-steward-spotlight`, and returning structured not-found errors rather than pulsing unrelated containers).

## Alternatives

- **Orders storage as `<data>/orders.jsonl` (`Q3` B):** Rejected because each Order already carries bounded `history[]` and `pipeline.feedback_log[]`; append-only JSONL would grow on debounced prompt edits and deletions and require extra compaction logic.
- **Embedding Orders inside `internal/steward/` (`Q3` C):** Rejected despite avoiding a thin `Completer` adapter in `internal/app/`, because it couples editable prompt library CRUD and golden tests to Steward's chat and API-key vault (`steward.json`) and complicates future non-Steward runtimes.
- **Orders eval hard-error without offline fallback (`Q1` B) or Rex CLI mission (`Q1` C):** Rejected to keep panel iteration fast, offline-capable with explicit heuristic labeling, and free of paid blocking gates.
- **Orders API-only CRUD (`Q2` B):** Rejected so user-created Orders and Golden Tests can be renamed, edited, and deleted safely directly in the panel.
- **Hyphenated `on-track|at-risk|off-track` frontmatter/API (`Q4` B) or omitting UI `Auto` reset (`Q4` C):** Rejected to stay consistent with `INK-12` and Go `snake_case` API conventions while allowing one-click return to auto-computed plan health.

## Consequences

- **Easier:** Orders survive restarts and browser switches with `0600` durability; Base Plans support direct creation and persistent/reversible `health` tracking in Git; `internal/orders/` and `internal/specflow/manageplan/` evolve independently under `ADR 0001` import checks; zero new Go or Node dependencies are introduced.
- **Harder / must stay in sync:** `internal/app/orders.go` maintains a small `Completer` adapter over `stewarddomain.Vault`; `kanban-plans.js` maps canonical `snake_case` health values (`on_track`) to existing CSS badge classes (`on-track`); browser `DELETE`/bodyless `POST` callers must explicitly send `Content-Type: application/json` for `LoopbackGuard`.
- **Verified by:** `just gate`, `just race`, `just web-test`, `TMPDIR=/private/tmp just e2e`, and live rebuilt `bin/agentinkd` browser verification (`1440×900` & `390×844`) across gate rows `G1`–`G11`.
