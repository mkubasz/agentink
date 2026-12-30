# INK-73 — Architecture & Parallel Builder Contract

> Temporary build contract for `INK-73` (`ADR 0077` proposed). Read by Builder 1 (Tasks 1–5), Builder 2 (Tasks 6–7), and Coordinator (Task 8). Deleted at `/spec-close`.

## 1. Bounded-Context Ownership, Import Rules & Package Size Ceilings

All changes strictly obey `ADR 0001`, `ADR 0052`, `internal/arch/arch_test.go`, and `internal/arch/size_test.go`:

- **No cross-context or sibling-slice imports (`arch_test.go:100-119`):**
  - `internal/agents/dispatchmission` NEVER imports sibling slice `internal/agents/preclarify` and NEVER imports `internal/inbox/domain`.
  - `internal/agents/dispatchmission.Options` receives narrow interfaces:
    - `PrepRunner`: `Start(ctx context.Context, order mission.QueuedData) error`, `Cancel(missionID string)`, `Close()`.
    - `PrepQuestions`: `Ask(ctx context.Context, req PrepAskRequest) (string, error)`, `OpenCount(missionID string) int`, `ConfirmedIDs(missionID string) []string`, `WithdrawRound(ctx context.Context, project, roundID string) error`.
  - Both are wired in a new leaf topic package `internal/app/prepbridge/` (`arch_test.go:96-100`: leaf packages under `internal/app/<topic>` import neither `internal/app` nor sibling topics) and injected in `internal/app/app.go`.
  - `internal/agents/domain/mission/missions.go` defines `EventQuestionWithdrawn = "QuestionWithdrawn"` locally (matching existing `EventBatchConfirmed = "AnswerBatchConfirmed"`).
  - `internal/specflow/module.Deps` accepts a narrow `MissionsOverlay` interface (`Overlays() map[string]api.SpecMissionOverlay`, `OverlayFor(project, specID string) *api.SpecMissionOverlay`), implemented by `specbridge.Missions` in `internal/app/specbridge/specbridge.go` calling pure `mission.ComputeOverlay(a.missions, openPrepCount, now)`. Because `a.missions` and `a.questions` exist before `specflowModule` in `internal/app/compose.go:64-97`, there is **zero initialization cycle** with `a.dispatch`.
- **Package-size ceiling discipline (`internal/arch/size_test.go:19-30`):**
  - `internal/agents/dispatchmission` (`3020/3050`, 30 LOC headroom): keep ALL pure DAG validation, queue wait computation, `Finish`/`Requeue` deciders, and overlay priority logic in `internal/agents/domain/mission/` (`dependencies.go`, `overlay.go`, `folder_queue.go`, `decider.go`), and keep pre-clarification subprocess logic in sibling slice `internal/agents/preclarify/`. Because `finish.go` + queue/timer/prep wiring in `dispatchmission` still add ~200–250 non-test LOC, Coordinator (Task 8) explicitly updates `sizeExceptions["internal/agents/dispatchmission"]` (with an `INK-73` reason) alongside `internal/platform/api` in `internal/arch/size_test.go`.
  - `internal/app` (`3251/3300`, 49 LOC headroom): keep all bridge/adapter code in leaf packages `internal/app/specbridge/` and `internal/app/prepbridge/` so `internal/app` stays within `3300`.
  - `internal/platform/api` (`3209/3250`, 41 LOC headroom): Builder 1 edits `missions.go` + `specflow.go`, Builder 2 edits `workflow.go`; Coordinator (Task 8) updates `internal/arch/size_test.go` (`internal/platform/api` and `internal/agents/dispatchmission` ceilings with `INK-73` reason).

---

## 2. Exact Wire, Event & Schema Contracts

### 2.1 Mission Queue, Finish & Pre-Clarify DTOs (`internal/platform/api/missions.go`)
- `LaunchMissionRequest` (additive):
  - `DependsOn []string` (`json:"depends_on,omitempty"`)
  - `NotBefore *time.Time` (`json:"not_before,omitempty"`) — RFC 3339, normalized to UTC
  - `PreClarify bool` (`json:"pre_clarify,omitempty"`)
  - `AutoExit bool` (`json:"auto_exit,omitempty"`)
- `RequeueMissionRequest` (additive):
  - `NotBefore *time.Time` (`json:"not_before,omitempty"`)
  - `ClearNotBefore bool` (`json:"clear_not_before,omitempty"`) — mutually exclusive with `NotBefore != nil` (`400`)
  - `RetryPrep bool` (`json:"retry_prep,omitempty"`)
- `MissionView` (additive):
  - `DependsOn []string` (`json:"depends_on,omitempty"`)
  - `NotBefore *time.Time` (`json:"not_before,omitempty"`)
  - `PreClarify bool` (`json:"pre_clarify,omitempty"`)
  - `AutoExit bool` (`json:"auto_exit,omitempty"`)
  - `PrepState string` (`json:"prep_state,omitempty"`) — `"" | "pre_clarifying" | "ready" | "failed"`
  - `PrepRoundID string` (`json:"prep_round_id,omitempty"`)
  - `PrepQuestionIDs []string` (`json:"prep_question_ids,omitempty"`)
  - `PrepError string` (`json:"prep_error,omitempty"`)
- `MissionWait.Reason` constants (`internal/agents/domain/mission/folder_queue.go`):
  - Existing: `folder`, `folder_unsure`, `slots`, `runtime`, `launching_off`
  - New: `dependency`, `dependency_blocked`, `not_before`, `pre_clarifying`, `prep_questions`, `prep_failed`
  - `CanWorktree` is set ONLY when `Reason` is `folder` or `folder_unsure`.
  - `WorktreeReason.Reason` adds `KeptForDependent = "dependent"` (with `MissionID: dependentID`).

### 2.2 Quest Board Spec Overlay DTO (`internal/platform/api/specflow.go`)
- `SpecMissionOverlay`:
  - `MissionID string` (`json:"mission_id"`)
  - `State string` (`json:"state"`) — deterministic priority order: `running > pre_clarifying > prep_questions > dependency_blocked > prep_failed > scheduled > queued`
  - `Prepared bool` (`json:"prepared,omitempty"`) — true when `PreClarify && PrepState == "ready"` and open prep question count == 0 (allows displaying `prepared` and `scheduled HH:MM` side by side)
  - `NotBefore *time.Time` (`json:"not_before,omitempty"`)
  - `WaitReason string` (`json:"wait_reason,omitempty"`)
- `SpecSummary` adds `MissionOverlay *SpecMissionOverlay` (`json:"mission_overlay,omitempty"`), populated in BOTH `HandleListSpecs` (`GET /v1/specs`) and `buildDetail` (`GET /v1/projects/{slug}/specs/{id}`).

### 2.3 Events, Frozen Schemas & SSE (`contracts/event.schema.json`, `sse-worker.js`, `realtime.js`)
- Frozen v1 schemas `contracts/events/agents/v1/mission-{running,finished,failed,stopped}.schema.json` are **NOT modified**.
- `contracts/event.schema.json`:
  - Add enum values: `"MissionPrepStarted"`, `"MissionPrepFinished"`, `"MissionPrepFailed"`, `"WorkflowUpdated"`.
  - Extend `subject` regex (`:33`) to include `workflow`: `^(project|question|page|device|host|delivery|spec|round|mission|review|workflow)/[A-Za-z0-9._/-]{1,200}$`.
  - Add positive contract fixtures: `contracts/examples/event/workflow-updated.json`, `contracts/examples/event/mission-prep-finished.json`.
- Register `MissionPrepStarted`, `MissionPrepFinished`, `MissionPrepFailed`, `WorkflowUpdated` in BOTH `desktop/ui/assets/core/sse-worker.js` and `desktop/ui/assets/core/realtime.js`, and update `desktop/ui/testdata/sse-types.golden` (`TestSSETypes_Golden`).
- `POST /v1/missions/{id}/finish`:
  - Registered on Unix socket (`registerDispatchSocket`) and TCP `webMux` behind `LocalLaunchGuard` (`registerDispatchWeb`).
  - Classified as `Profile` in `internal/app/scopegate/routes.go`; regenerate `routes.golden` + `routes_scope.golden`.
  - **Self-kill cancellation guard:** Handler detaches immediately via `finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)` BEFORE `Runtime.Stop` (`block.close`), `gitrepo.ReadState`, and `h.publish`, so invoking `agentink-cli mission finish` from inside the mission's own Rex pane completes cleanly even when `block.close` drops the Unix socket. Refuses `m.Host != ""` with `422`. Falls back to `EventMissionStopped{EndUnconfirmed: true}` if `Runtime.Stop` fails.

### 2.4 Pre-Clarification Strict JSON & Isolation Contract (`internal/agents/preclarify`)
- Subprocess environment: set `AGENTINK_HOOK_DISABLE=1`, strip `REX_BLOCK`, `REX_SESSION`, `REX_SERVER`, `HERDR_PANE_ID`, NEVER call `observed.EnsureAgyHooks`.
- CLI args (zero write / zero shell tools):
  - `agy`: `--mode plan --output-format text --print=<prompt>`
  - `claude`: `-p --no-session-persistence --permission-mode plan --permission-prompts none --disallowedTools Edit,Write,NotebookEdit,Bash --strict-mcp-config --mcp-config '{"mcpServers":{}}'`
  - `pi`: `--no-session --tools read,grep,find,ls -p <prompt>`
- Expected stdout payload (single fenced or raw JSON object from the LLM):
  `{"ready": bool, "summary": string, "questions": [{"title": string, "body": string, "options": [{"key": "A".."D", "label": string}], "recommended": "A".."D", "critical": bool}]}`
- Empty stdout, non-zero exit, invalid JSON, or `"agy: no output produced"` (even on `exit 0`) emits `MissionPrepFailed{MissionID, RoundID, Reason}`.
- **Deterministic translation to `contracts/question.schema.json` (strict `additionalProperties: false`):** before calling `contracts.CheckQuestion` / `askquestion.Handler.Handle`, translate each parsed LLM question into a schema-valid document:
  - `kind`: `"decision"` when `2 <= len(options) <= 4`; `"escalation"` when `len(options) == 0` (open-ended question; `len(options) == 1` or `> 4` fails validation);
  - `options`: omit when empty; otherwise `[{"key": opt.Key, "label": opt.Label, "recommended": (opt.Key == q.Recommended)}]` (never emit a top-level `"recommended"` field);
  - `agent`: `{"orchestrator": "none"}` (JSON object, never a bare string);
  - metadata: `mission_id: C`, `spec_id: C.SpecID` (omitted if empty), `round_id: prep_round_id`, `critical: q.Critical`.
- Pre-validate **every** translated question against `contracts.CheckQuestion` BEFORE publishing any `QuestionAsked`.
- **Standalone mission Inbox support (`D2`, `D5`):** `internal/inbox/askquestion/handler.go:125-129` (`resolve`) accepts `"missions-global"` (`mission.GlobalMissionProject`) alongside `scoutGlobalProject` so standalone (`project == ""`) missions with `pre_clarify: true` publish Inbox questions without failing `ErrNoProject`.
- On `Requeue{RetryPrep: true}`, call `PrepQuestions.WithdrawRound(ctx, project, prevRoundID)` to clean up any unanswered questions from a partial failure before launching a fresh prep run.
- At execution dispatch (`composeQueued`), append ONLY Guardrail #13 refs (`Pre-clarification answers (read via agentink-cli answer <id> --json): <id1>, ...`), reserving fixed budget within `MaxPromptBytes = 16384` (degrading `ModuleContext` `Full → Brief → ""`, capping at 20 inline IDs + `agentink-cli mission resume <C>`).

### 2.5 Declarative `.agentink/` `spec-flow` Contract (`api/workflow.go`, `workflowkit`, `syncskills`)
- `WorkflowStageContent` (`internal/platform/api/workflow.go`) adds:
  - `SessionInstructions string` (`json:"session_instructions,omitempty"`) — rendered into `## Session` when syncing stage commands
  - `ModelMatrix map[string]WorkflowModelTier` (`json:"model_matrix,omitempty"`) where `WorkflowModelTier{Model, Effort string}` maps `light|medium|high`
- `content_yaml.go` strictly rejects unknown keys and duplicate/unknown stage IDs, parses folded blocks `>` and quoted commas cleanly, and parses/renders nested `model_matrix` + `session_instructions`.
- `overlay.go`: preserves canonical `## Session` sections on stock `commands/spec-*.md`, uses sentinel markers (`<!-- agentink:workflow-banner:start -->` ... `<!-- agentink:workflow-banner:end -->`) for idempotent `SKILL.md` banners, and creates/cleans custom stage `SKILL.md` stubs.
- `syncskills/handler.go`: hard self-sync guard refuses `ScopeProject` sync onto any root containing `skills_embed.go` (`ErrSelfSyncProtected`).
- `spec_sync.go` & `internal/app/installer/installer.go`: fail loud on malformed `.agentink/workflow.json` or `.agentink/spec-flow.yaml` (no silent fallback to stock).
- `workflowkit.MigrateProjectSpecFlow` + `agentink-cli spec migrate [--dir .] [--dry-run]`: extracts local `.agents/skills/spec-flow/` stage rules into `.agentink/workflow.json` + `.agentink/spec-flow.yaml` without moving `docs/specs/*.md`, `flow.sh`, or `references/*`.

---

## 3. Mission Lifecycle Table

| Exit / Transition Path | Trigger | Event(s) Emitted | Resulting Mission State | Folder / Slot / Worktree Effect | Recovery / Next Owner Action |
|---|---|---|---|---|---|
| **Normal completion (interactive / CLI)** | `agentink-cli mission finish [id]` (defaults from `AGENTINK_MISSION_ID`), UI Finish, or local Review Accept (`m.Host == ""`); detaches via `context.WithoutCancel(ctx)` | `MissionFinished` (`exit_code: 0`, `end_commit`, `end_dirty`) after `Runtime.Stop` (`block.close`) | `finished` | Folder & slot freed immediately; `agentink/<A>` kept for active (`queued`/`launching`) dependents (`KeptForDependent`) | `dispatchLoop` wakes; dependent `C` launches once `not_before` & prep gates pass |
| **Normal completion (`auto_exit`)** | Opt-in `-p` process (`skip_permissions: true` on `agy`/`claude`, or `pi`) exits `0` in Rex (`exit.on_completion: false`) | `watchmissions` emits `MissionFinished` (`exit_code: 0`, `end_commit`, `end_dirty`) from `last_exit.exit_code` | `finished` | Folder & slot freed; pane stays inspectable until closed | Same as above (`watchmissions` observes exit code only; `EndDirty == 0` gates worktree chaining) |
| **Finish block-close failure** | `Runtime.Stop` fails during `POST /v1/missions/{id}/finish` | `MissionStopped` (`end_unconfirmed: true`, `end_commit`, `end_dirty`) | `stopped` (`end_unconfirmed: true`) | Folder stays held (`UnsureInFolders`); dependent `C` enters `dependency_blocked` | `askLoop` or owner `POST /v1/missions/{id}/release` clears hold; owner reopens/finishes `A` or stops `C` |
| **Pre-clarification succeeds (0 Qs)** | Headless read-only CLI returns `{"ready":true,"questions":[]}` | `MissionPrepFinished` (`question_ids: []`) | `queued` (`prep_state: ready`, `Prepared: true`) | Never held folder or slot | `dispatchLoop` wakes; `C` proceeds to dependency/`not_before`/folder check |
| **Pre-clarification posts questions** | Headless read-only CLI returns valid JSON `questions: [...]` (all pre-validated) | Hub posts `QuestionAsked` (`mission_id: C`, `round_id: prep_round_id`, `agent: none`) + `MissionPrepFinished` (`question_ids: [...]`) | `queued` (`waits_for: prep_questions`) | Never held folder or slot | Owner answers in Inbox → `AnswerConfirmed`/`Batch` wakes `dispatchLoop`; `C` becomes `Prepared: true` and gets `question_id` refs only |
| **Pre-clarification fails / times out / `no output produced` / partial publish error** | Non-zero exit, timeout, invalid JSON, `agy: no output produced` on `exit 0`, or mid-round publish error | `MissionPrepFailed` (`reason`, `prep_round_id`) | `queued` (`waits_for: prep_failed`) | Never held folder or slot; `C` never launches un-clarified | Owner clicks **Retry prep** (`Requeue{RetryPrep: true}`, withdrawing open Qs from failed `prep_round_id` first) or **Stop** |
| **Upstream `A` fails, stops, ends unconfirmed, or ends dirty (`EndDirty > 0`)** | `MissionFailed`, `MissionStopped`, or `MissionFinished` with `EndDirty > 0` | None on `C` (pure projection in `DecideQueue`) | `queued` (`waits_for: dependency_blocked`) | Holds no folder/slot; does not starve other folder waiters | Owner releases/reopens & cleanly finishes `A` (automatically unblocks `C`), or clicks **Stop** on `C` |
| **Upstream `A` reopened while `C` waits** | `POST /v1/missions/{A}/reopen` while `C` waits on `not_before` | `MissionReopened` on `A` | `C` returns to `queued` (`waits_for: dependency`) | `C` will not start until reopened `A` finishes cleanly again | Automatic re-evaluation when `A` finishes again |
| **Manual stop of queued `C`** | `POST /v1/missions/{C}/stop` (works even with launching off) | `MissionStopped` (`reason: "stopped by owner"`) | `stopped` (terminal) | Cancels in-flight prep ctx; drops from `h.queue`; releases `KeptForDependent` on `A` | Terminal |
| **Manual reschedule / clear `not_before`** | `POST /v1/missions/{C}/requeue` (`not_before` or `clear_not_before`; both → `400`; past `not_before` → immediately eligible) | `MissionRequeued` | `queued` (keeps queue order) | `dispatchLoop` re-arms timer; cannot bypass `depends_on` or open prep Qs | Launches immediately if all other gates are green |
| **Hub restart while `C` is waiting / mid-prep** | `agentinkd` restarts → `replay()` → `watchmissions.ReconcileOnce` → `dispatch.Restore()` | In-flight `pre_clarifying` emits `MissionPrepFailed` (`"interrupted during hub restart"`, never auto-restarted) | `queued` (`waits_for: runtime` until Rex answers once; interrupted prep → `prep_failed`) | Preserved by `IsWaiting`; `not_before` timer re-armed on `Restore()`; `ProfileRuntime.busy()` prevents idle close | Once Rex answers once, ready missions resume; interrupted prep waits for explicit owner `RetryPrep` |

---

## 4. 100% Disjoint Parallel Builder Slice Ownership (`D19`)

Intersection of Builder 1 and Builder 2 file sets is **empty (0 overlapping files)**.

| Owner | Tasks | Exclusive Files (Create + Modify) | Verification in Worktree |
|---|---|---|---|
| **Builder 1** | Tasks 1–5 | `internal/agents/**` (including `reviewchanges/handler_test.go` `fakeAgent` & `module/module_test.go` `fakeDispatch`), `internal/inbox/askquestion/{handler.go,handler_test.go}`, `internal/app/{app.go,compose.go,mission_test.go}`, `internal/app/scopegate/routes.go`, `internal/app/testdata/{routes.golden,routes_scope.golden}`, `internal/app/specbridge/**`, `internal/app/prepbridge/**`, `internal/specflow/module/module.go`, `internal/specflow/syncworkspace/handler.go`, `internal/platform/api/{missions.go,specflow.go}`, `internal/platform/client/client.go`, `internal/cli/mission/mission.go`, `contracts/{profiles.schema.json,event.schema.json}`, `contracts/examples/{profiles/unattended-valid.json,event/workflow-updated.json,event/mission-prep-finished.json}`, `desktop/ui/assets/{core/sse-worker.js,core/realtime.js,index.html,app.js,missions.js}`, `desktop/ui/assets/app/{mission-dialog.js,mission-waiting.js,mission-worktree.js,kanban-plans.js}`, `desktop/ui/assets/styles/{03-board-plans.css,04-missions-inbox.css}`, `desktop/ui/testdata/sse-types.golden`, `desktop/ui/tests/{mission-launch.test.mjs,mission-queue-schedule.test.mjs,kanban-overlay.test.mjs}`, `e2e/mission_queue_chain_test.go` | Task 1–5 `just test-one ...`, `just contracts`, `node --test`, `go test ./e2e/ -tags e2e -run '^TestE2E_INK73_QueueChain$'` (do NOT touch `types.golden.json`, `size_test.go`, `api/workflow.go`, or `cli/spec/*`) |
| **Builder 2** | Tasks 6–7 | `internal/platform/api/workflow.go`, `internal/specflow/domain/workflowkit/**`, `internal/specflow/syncskills/**`, `internal/specflow/manageworkflow/handler.go`, `internal/app/installer/installer.go`, `internal/cli/spec/{spec.go,spec_sync.go,spec_migrate.go}`, `internal/cli/{spec_sync_cli_test.go,spec_migrate_cli_test.go}`, `desktop/ui/assets/app/workflow-editor.js`, `desktop/ui/tests/workflow-editor.test.mjs`, `.agentink/{workflow.json,spec-flow.yaml}` | Task 6–7 `just test-one ...`, `node --test desktop/ui/tests/workflow-editor.test.mjs`, `just flow-test` (do NOT touch `types.golden.json`, `size_test.go`, `event.schema.json`, or `agents/**`) |
| **Coordinator** | Task 8 (post-merge) | Merge Builder 1 + Builder 2 → `internal/platform/api/testdata/types.golden.json` (`go test ./internal/platform/api -update-types`), `internal/arch/size_test.go` (adjust `internal/platform/api` and `internal/agents/dispatchmission` ceilings with `INK-73` reason), `internal/cli/spec/spec.go` (`specList` 5-line `MissionOverlay` column), `docs/architecture/{mission-folders-changes-and-review.md,spec-flow-practices.md,diagrams/README.md,diagrams/mission-queue-and-preclarify.mmd,diagrams/mission-queue-and-preclarify.excalidraw}`, `docs/summary/Agentink-Diagrams.excalidraw`, `justfile` (`smoke-queue-rehearsal`, `smoke-queue-live`) | `just diagrams-merge && just gate && just race && just contracts && just e2e` |
