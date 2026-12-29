# INK-70 — Architecture & Parallel Build Coordination

This extra file coordinates **Track A** (Tasks 2–6) and **Track B** (Tasks 7–9) running in parallel after **Task 1** (shared foundation), and documents the module boundaries, route/guard matrix, event versioning contract, and state lifecycles. Deleted at `/spec-close`.

## 1. Track Ownership & Zero-Overlap File Partition

- **Foundation (Task 1, sequential, committed before parallel branch split):**
  - Baseline macOS fixes (`B1`–`B5`): `cmd/agentinkd/{remote_test.go,migrate_e2e_test.go}`, `internal/app/routes_golden_test.go`, `internal/platform/session/session_test.go`, `internal/platform/migrate/scan.go`, `internal/specflow/manageplan/handler.go`.
  - Critical `eventlog` safety fixes (`A16`): `internal/platform/eventlog/{store.go,log.go,readafter.go,upcast.go,store_test.go,safety_test.go}` (adds `Store.ReplayProject`, `closed` guard on `Append`, >4 MiB `repairTail`, bounded `scanAfter` with file-accurate line numbers, `Upcasters` gap check).
  - Layout & migration: `internal/platform/layout/{layout.go,layout_test.go}` (`Profile.Improve()`), `internal/platform/migrate/inventory.go` (`improve.json` in `KindProfile`).
  - Contracts & wire DTOs (Q4 A): `contracts/{event.schema.json,workflow.schema.json,contracts.go}`, `contracts/events/specflow/v2/spec-changed.schema.json`, `contracts/events/specflow/v1/{check-recorded,check-waiver-asked,spec-plan-accepted,spec-done-accepted,review-round-recorded}.schema.json`, `contracts/events/orders/v1/proposal-decided.schema.json`, `internal/platform/api/{specflow.go,workflow.go,missions.go,orders.go,types_golden_test.go,testdata/types.golden.json}`, `internal/platform/client/client.go`.
  - Cleanup: delete stale untracked `mobile/iosApp/` (never touch live untracked `bin/`).

- **Track A (Tasks 2–6 — exclusively owns):**
  - `internal/platform/specguard/**`, `internal/platform/gitrepo/**`
  - `internal/specflow/**` (except `manageplan/handler.go` done in T1)
  - `internal/orders/**`, `internal/app/knowledgebridge/orders.go` (delete)
  - `internal/steward/domain/**`
  - `internal/agents/**`, `internal/scout/**`
  - `internal/cli/**`
  - `internal/projects/module/**`
  - `internal/app/**` (except `routes_golden_test.go` pick-folder stub done in T1, though T6 updates `testdata/routes.golden` & `routes_scope.golden`)

- **Track B (Tasks 7–9 — exclusively owns):**
  - `desktop/ui/**`
  - `desktop/shell/{mcpdev,sessionclient,supervisor}/**`, `desktop/wails/cmd/agentink/main.go`
  - `internal/platform/{outbox,tenancy,activation,duckindex/indexbackup}/**`, `internal/platform/session/wake.go` & `session_test.go` (after T1)
  - `internal/backups/restore/**`
  - `internal/sandboxes/domain/**`
  - `mobile/core/**`
  - `.agentink/workflow.json`, `.agents/skills/**`, `justfile`, `CLAUDE.md`, `docs/**`

- **Integration (Task 10, after Track A + Track B merge):**
  - `e2e/**` + full `just gate && just race && just contracts && just e2e && just smoke-improve-rehearsal`.

## 2. Route Classification & Security Guard Matrix (Q5 A + INK-2 G8/G11)

| Route | Scope (`scopegate`) | Agent Socket (`a.mux`) | `ShellHandler` (`web.sock`) / `WebHandler` | `RemoteHandler` (`Bearer`) |
|---|---|---|---|---|
| `POST /v1/projects` | Profile | 201 (allowed) | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/workflows/transform-prompt` | Host | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs` (`+ /move, /log, /level`) | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/workspace/refresh` | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `GET /v1/projects/{slug}/specs/{id}/checks` | Profile | allowed | allowed | allowed |
| `GET /v1/projects/{slug}/specs/{id}/review-report` | Profile | allowed | allowed | allowed |
| `POST /v1/projects/{slug}/specs/{id}/checks/{row}/results` | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver` | Profile | allowed (event-log owner answer required, G8) | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs/{id}/checks/plan` | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs/{id}/checks/ready` | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs/{id}/review-rounds` | Profile | allowed | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass` | Profile | **404** (webMux-only) | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `GET/PUT /v1/improve/settings`, `GET /v1/improve/preview`, `GET/POST /v1/improve/runs*` (9 routes) | Profile | **404** (webMux-only) | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `PUT/DELETE /v1/orders/ord-improve-judge` | Profile | **403** (`keepJudge`) | allowed (`launchGuard`) | **403** (`launchGuard`) |
| `POST /v1/orders/{id}/{run,decision}` | *removed* | **404** | **404** | **404** |

## 3. Event Versioning & SSE Contract (Q4 A)

- **`SpecChanged` v2 (`schema_version: 2`):**
  - Emitters (`movespec`, `editspec`, `logspec`, `setlevel`, `registerspec`) publish `Envelope{SchemaVersion: 2, Type: "SpecChanged", ...}`.
  - `contracts/events/specflow/v1/spec-changed.schema.json` remains **unmodified**.
  - `contracts/events/specflow/v2/spec-changed.schema.json` adds optional `checked` (`boolean`), `was_done` (`boolean`), and `"edit"` in `action.enum`.
  - Pure upcaster `specdomain.RegisterUpcasters(events.Upcasters())` (`v1 -> v2`: stamps `SchemaVersion = 2`, payload unchanged because `checked`/`was_done` default `false`) is registered inside `openProfileStores` (`internal/app/profile.go`) **before** `events.CheckVersions()`.
- **6 new `v1` integration/SSE event schemas (`contracts/events/`):**
  - `specflow/v1/`: `check-recorded`, `check-waiver-asked`, `spec-plan-accepted`, `spec-done-accepted`, `review-round-recorded`.
  - `orders/v1/`: `proposal-decided`.
  - Golden tests in `internal/specflow/domain/events_golden_test.go` and `internal/orders/domain/events_golden_test.go`.
- **SSE event names (`desktop/ui` ↔ `internal/app`):**
  - `internal/app/app.go` `publishSSE` translates `specdomain.ChangesChecks(e.Type)` (the 5 check/plan/waiver/review events) to `"spec_checks_changed"`; `orders/improve` broadcasts `"improve_changed"`.
  - `desktop/ui/assets/core/{realtime.js,sse-worker.js}` subscribe to both `'spec_checks_changed'` and `'improve_changed'`; `desktop/ui/sse_types_golden_test.go` regex matches `'([A-Za-z_]+)'`; `desktop/ui/testdata/sse-types.golden` updated accordingly.

## 4. State Lifecycle Table

| State entity | Owner (`ProfileRuntime`) | Success exit | Terminal failure | Retryable failure | Deletion / Cancellation | Sweep / Idle eviction | Manual retry |
|---|---|---|---|---|---|---|---|
| Check result (`Checks` proj) | `specflow.Checks` (`bus.Subscribe`) | `CheckRecorded` current on matching tree fingerprint -> `confirmed` | `CheckRecorded` fail/error -> `failed`; tree edit -> `stale` | Re-run via `agentink-cli check run` records newer event | Spec closes (`SpecDoneAccepted`) -> frozen at close states | Replayed from `eventlog` on profile reopen | `agentink-cli check run` or web `POST .../pass` |
| Check waiver | `specflow.Checks` + `inbox` | `AnswerConfirmed` waiving -> `waived` | `AnswerConfirmed` refusing or `QuestionWithdrawn` -> `refused` | Re-ask via `agentink-cli check waive` | Spec closes | Replayed from `eventlog` on reopen | `agentink-cli check waive` |
| Orders improvement run | `orders/improve.Handler` + `improve.json` | Writer + Judge + Golden complete -> `waiting` -> owner accepts/rejects proposals -> `done` | Model/parse/apply error -> `failed` | New run started by owner | `POST /v1/improve/runs/{id}/stop` or `ordersModule.Close()` -> `stopped`/`interrupted` | `ProfileRuntime.busy()` checks `improve.ActiveCount() > 0` so idle sweep never evicts mid-run | Start a new run from Orders UI |
| Mission permission queue (`INK-71`) | `mission.Missions` + shared per-mission `sync.Mutex` | `PostToolUse` removes `ToolCallID` from `PendingPermissions`; empty queue -> `working` | Mission ends (terminal status) -> `PendingPermissions` cleared | `SendInput` sets `InboxAt = now + 5s` cooldown; prompt re-surfaces if tool still waiting | Mission stopped/closed | In-memory projection rebuilt from `eventlog` on reopen | Owner clicks quick button again after 5s cooldown |
| Non-default `ProfileRuntime` | `tenancy.Registry` | Normal request release (`refs--`, `lastUsed = now`) | Open/compose failure -> `ringLoop` drops permanent `ErrNoProfile` (A9) | Transient error retried with cap | `Registry.Close()` sets `closed`, waits outside `r.mu`, closes runtimes; `Acquire` checks `closed` after `<-e.ready` (A7) | `closeIdleSessions` drops hold without resetting `lastUsed` (A8), allowing single-pass `CloseIdle` | Next request re-composes profile |
