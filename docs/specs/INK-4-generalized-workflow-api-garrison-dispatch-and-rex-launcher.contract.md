# INK-4 Contract — Generalized Workflows, Agent Runtime Dispatch & Batched Clarify Rounds

- **Spec:** [INK-4-generalized-workflow-api-garrison-dispatch-and-rex-launcher.md](INK-4-generalized-workflow-api-garrison-dispatch-and-rex-launcher.md)
- **ADR:** [ADR 0013](../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md) *(proposed)*
- **Status:** active contract for implementation & review (deleted at spec close per `spec-flow`)

The key words **MUST**, **MUST NOT**, **SHOULD**, and **MAY** follow RFC 2119.

---

## 1. Generalized Workflows & Guarded Transitions (`D1`, `Q1 A`, `Q3 A`)

### 1.1 Schema & Loading
- A project **MAY** provide `.agentink/workflow.json` relative to `Project.Path`, loaded via `domain.SafeFilePath` with a maximum file size of `262144` bytes (`256 KB`) and validated against `contracts/workflow.schema.json`.
- If `.agentink/workflow.json` is absent, the project **MUST** use the built-in 7-stage `spec-flow` workflow (`Backlog`, `Analyst`, `Researcher`, `Architect`, `Developer`, `QA`, `Done`) with zero configuration.
- Every declared stage `id` and allowed status **MUST** match `^[a-z0-9][a-z0-9_-]{0,63}$`.
- Every transition `guards` entry **MUST** be one of `require_no_open_critical_questions` or `require_note`.
- If `.agentink/workflow.json` exists but is malformed, oversized, symlink-escaping, or fails schema/graph validation:
  - `inkd` startup and all other projects **MUST NOT** fail.
  - `GET /v1/workflows` **MUST** expose the project's diagnostic `error` field.
  - `POST /v1/projects/{slug}/specs/{id}/move` for that project **MUST** refuse moves with HTTP `409 Conflict` (`ErrInvalidWorkflow`) rather than silently falling back to guardless `spec-flow`.

### 1.2 Endpoints & Semantics
- `GET /v1/workflows` (optional `?project=<slug>`) **MUST** return `{workflows: []ProjectWorkflow}` where each entry carries `project`, `definition` (`id`, `label`, `stages[]` with `id`, `label`, `allowed_statuses`, `default_status`, `terminal`, `role`, and `transitions[]` with `from`, `to`, `guards`), and optional `error`.
- For custom workflows, `ParseSpecFile` **MUST** resolve `(step, status)` deterministically by matching `stage.id == strings.ToLower(step)` first, falling back to synthetic column `Other` when unmapped (never collapsing custom stages into `Backlog` on `status: todo`). Built-in `spec-flow` **MUST** keep `ColumnOf(step, status)` unchanged.
- `api.PlanItem` and `duckindex` `plan_items` **MUST** include `terminal: bool` computed via `WorkflowDefinition.IsTerminal(column, status)` (replacing hardcoded `Done`/`done` in `store.go:226`, `cmd/ink/plan.go:135`, and `app.js:2113`). `domain.SpecChangedData` (`columns.go:47-60`, populated by `movespec` and `logspec`) **MUST** include additive `workflow_id: string` and `terminal: bool` so `obsidianbackup` checks `d.Terminal` (replacing `worker.go:275`) and skips `Boards/Pipeline.md` card moves when `d.WorkflowID != "" && d.WorkflowID != "spec-flow"` or the column heading is absent. Village metrics (`app.js:820,829`) **MUST** resolve terminal stages from `state.workflowsByProject`.
- `POST /v1/projects/{slug}/specs/{id}/move` **MUST** return:
  - `400 Bad Request` for disallowed transition (`ErrDisallowedTransition`), bad stage/status, or unmet `require_note` guard (`ErrGuardNoteRequired`).
  - `409 Conflict` for stale `spec_hash` (`ErrConflict`), unmet `require_no_open_critical_questions` guard (`ErrGuardOpenCriticalQuestions`), or malformed project workflow (`ErrInvalidWorkflow`).
- `obsidianbackup` **MUST NOT** delete any existing card from `Boards/Pipeline.md` when `d.WorkflowID != "" && d.WorkflowID != "spec-flow"` or when the target `## <column>` heading is absent; `stepBadgeRe` **MUST** match `#step/[a-z0-9_-]*`.
- Explicit `spec_id` validation in `contracts/question.schema.json` **MUST** accept `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` and reject path separators, spaces, and leading `-`. Filename prefix extraction (`question.go:68`, `duckindex.go:117`) **MUST** widen only to `^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:-|\.|$)`, and plan-queue prefix extraction (`parser.go:22`) **MUST** widen to `^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:\s*(?:—|--|-|:)\s*(.*))?$` (preserving both capture groups and `len(m) == 3`).

### 1.3 Scenarios (`GIVEN / WHEN / THEN`)
- **WF-1 (Guarded move blocked):** GIVEN project `bug-ops` with `.agentink/workflow.json` declaring `investigate -> verified` guarded by `require_no_open_critical_questions` and card `RESEARCH-1` in `investigate` with 1 pending `critical: true` question linked to `RESEARCH-1`, WHEN `POST /v1/projects/bug-ops/specs/RESEARCH-1/move` targets `verified`, THEN `inkd` returns `409 Conflict` and leaves the markdown file untouched on disk.
- **WF-2 (Malformed workflow isolation & fail-closed moves):** GIVEN project `broken` with invalid JSON in `.agentink/workflow.json` and project `agentink` with no workflow file, WHEN `inkd` starts, THEN `agentink` loads built-in `spec-flow` normally, `GET /v1/workflows` reports an error on `broken`, and `POST /v1/projects/broken/specs/.../move` returns `409 Conflict`.
- **WF-3 (Prefix extraction preservation):** GIVEN a question with `spec.path = "docs/specs/INK-3-browser-hub.md"` and omitted `spec_id`, WHEN `DeriveSpecID` runs, THEN it derives `"INK-3"`; GIVEN `spec.path = "docs/specs/RESEARCH-1-notes.md"`, THEN it derives `"RESEARCH-1"`; GIVEN plan queue line `1. Security — audit`, THEN `ParsePlanFile` treats `SpecID` as `""`.

---

## 2. Runtime-Neutral Agent Dispatch, Profiles, Skills & Mission Lifecycle (`D2`–`D5`, `Q1 A`, `Q2 A`)

### 2.1 `AgentRuntime` Seam (`internal/agents/domain/`)
- All agent launch and lifecycle operations **MUST** flow through a runtime-neutral `Runtime` interface in `internal/agents/domain/`:
  - `Kind() string` (v1: `"rex"`; future: `"api"`, `"mcp"`, etc.)
  - `Capabilities() RuntimeCapabilities` (`SupportsFocus`, `SupportsStop`, `SupportsInteractiveTerminal`)
  - `Launch(ctx context.Context, req LaunchRequest) (LaunchHandle, error)`
  - `Inspect(ctx context.Context, handle LaunchHandle) (InspectResult, error)`
  - `Focus(ctx context.Context, handle LaunchHandle) (FocusResult, error)`
  - `Stop(ctx context.Context, handle LaunchHandle) error`
- Mission events (`MissionQueued`, `MissionLaunching`, `MissionRunning`, `MissionFinished`, `MissionFailed`, `MissionStopped`) on `subject: mission/<ulid>` **MUST** be runtime-neutral, storing `runtime_kind` and an opaque `handle` object (`rex_session`, `rex_window`, `rex_block`, `rex_server` for `"rex"`) so future API/MCP runtimes emit identical events and drive the same Garrison list and Village avatars.

### 2.2 Allowlisted CLI Profiles & Skill/Doc Rule Catalog
- Operator hub config `<data>/profiles.json` (or `--profiles-file`) **MUST** validate against `contracts/profiles.schema.json`. Built-in profile `"agy"` **MUST** exist when the file is omitted and invoke `agy` with `--model <model>`, `--effort <effort>`, and `--prompt-interactive=<prompt>` (equals form so leading `-` in prompt cannot parse as a CLI flag). Profiles **MUST NOT** pass `--dangerously-skip-permissions`.
- Operator hub config `<data>/skills.json` (or `--skills-file`) **MUST** validate against `contracts/skills.schema.json`. Matching rules evaluate `project.type`, `project.tags`, mission `workflow`, and mission `#tags` deterministically, capping resolved items at `16`.
- Only operator-configured skill roots (`--skill-dir` / `AGENTINK_SKILL_DIRS`) may resolve outside `Project.Path`. Project-local doc paths **MUST** be relative and verified against symlink escape via `EvalSymlinks` (existing files) or component-wise `os.Lstat` walk (missing leaves). Missing or rejected entries **MUST** appear in `warnings[]` on `POST /v1/projects/{slug}/missions/preview` and **MUST NOT** be injected into the prompt preamble.
- The compact read-first pointer preamble **MUST** be included in both live Launch and Garrison Copy Command / Copy Brief output.

### 2.3 Opt-In Boundary, HTTP Codes & `RexRuntime` v1
- Live dispatch **MUST** require explicit `--enable-agent-launch` (`AGENTINK_ENABLE_AGENT_LAUNCH=on|true`, default `false`, preserved via `fs.Visit`, strictly `false` on zero-value `config.Config{}`).
- On TCP (`a.webMux`), `POST /v1/projects/{slug}/missions`, `POST /v1/missions/{id}/focus`, and `POST /v1/missions/{id}/stop` (plus `POST /v1/projects/{slug}/missions/preview` whenever `cfg.HTTPAllowAny == true`) **MUST** pass `httpapi.LocalLaunchGuard`, which returns `403 Forbidden` if `cfg.HTTPAllowAny == true` OR `net.SplitHostPort(r.RemoteAddr)` is not loopback. Unix socket (`a.mux`, `0600`) **MUST NOT** apply TCP peer checks.
- Endpoints & status codes:
  - `GET /v1/status` adds `agent_launch_enabled: bool`, `max_active_missions: int`, and `agent_profiles: []ProfileSummary`.
  - `POST /v1/projects/{slug}/missions/preview` → `200 OK` `{preamble, items[], warnings[], command_preview, brief_preview}`, `400 Bad Request` (invalid payload/profile), `403 Forbidden` (refused by `LocalLaunchGuard` when `cfg.HTTPAllowAny == true`; allowed on loopback even when `--enable-agent-launch` is OFF so Garrison Copy fallback previews skills), `404 Not Found` (unknown `{slug}`).
  - `POST /v1/projects/{slug}/missions` → `201 Created` (new mission), `200 OK` (idempotency hit on existing non-failed mission), `400 Bad Request` (invalid input / prompt >16 KB / `idempotency_key` >128 B / unknown profile / flag injection / missing project dir on disk), `403 Forbidden` (launch disabled or `LocalLaunchGuard` refused), `404 Not Found` (unknown `{slug}`), `409 Conflict` (`max_active_missions` reached; default `4`), `503 Service Unavailable` (Rex server unreachable).
  - `GET /v1/missions` (`?project=&status=&limit=`, default `limit=50`, max `200`) → `200 OK` `[]MissionView` (most recent first).
  - `POST /v1/missions/{id}/focus` → `200 OK` `{focused: true, app_switched: bool, hint?: string}`, `403 Forbidden` (`--enable-agent-launch` OFF or `LocalLaunchGuard` refused), `404 Not Found` (unknown mission), `409 Conflict` (mission not active), `503 Service Unavailable` (Rex server unreachable).
  - `POST /v1/missions/{id}/stop` → `200 OK` updated `MissionView`, `403 Forbidden` (`--enable-agent-launch` OFF or `LocalLaunchGuard` refused), `404 Not Found` (unknown mission), `409 Conflict` (mission already terminal), `503 Service Unavailable` (Rex server unreachable).
- `RexRuntime` v1 **MUST** pass `--autostart=false` on every `rex` invocation, use `rex api call` JSON-in/out (`session.create` with initial mission window on first mission in `agentink-<slug>`, `session.new_window` with native `idempotency_key` thereafter, `com.superlogical.terminal.shell` `command: string[]`, `exit.on_completion: false`, `8 s` launch timeout), publish post-launch events using `context.WithoutCancel(ctx)` + `5 s` timeout, stop strictly via best-effort `send-key ctrl+c` + `block.close` on the mission's recorded `block_id` (never `session.kill`), and focus via `session.focus_block` + best-effort `client.perform` `session.select`.
- `watchmissions` **MUST** make zero Rex calls when active mission count is `0`, poll every `3 s` only while active > 0, require `3` consecutive Rex-unreachable errors before failing live runs, run startup reconciliation *after* `a.replay()`, drain *before* `duck.Close()`/`store.Close()` in `App.Close()`, and never overwrite sticky terminal states (`finished`, `failed`, `stopped`).

### 2.4 Mission Lifecycle Table

| State | Leave path | Trigger / Actor | Event(s) emitted | Side effect / Recovery |
|---|---|---|---|---|
| `queued` | Start launch | `dispatchmission` after validation, cwd & cap checks | `MissionQueued` → `MissionLaunching` | Reserves slot under lock; releases lock before `Runtime.Launch` (`8 s`) |
| `launching` | Spawn succeeds | `Runtime.Launch` returns `session_id`, `window_id`, `block_id` | `MissionRunning` (`WithoutCancel`) | Activates `watchmissions`; SSE updates Village avatar |
| `launching` | Spawn fails / Rex off / timeout | `Runtime.Launch` returns error | `MissionFailed` (`reason`) | Releases slot; returns `503`/`400`; Garrison resets `idempotency_key`; Copy fallback stays usable |
| `running` | Clean exit (`exit_code == 0`) | `watchmissions` reads `last_exit.exit_code == 0` | `MissionFinished` (`exit_code: 0`) | Sticky terminal; slot released; ticker stops at 0 active |
| `running` | Non-zero exit (`exit_code != 0`) | `watchmissions` reads `last_exit.exit_code != 0` | `MissionFailed` (`exit_code`, `reason`) | Sticky terminal; slot released; reason shown in Garrison |
| `running` | Owner Stop | `POST /v1/missions/{id}/stop` calls `Runtime.Stop` | `MissionStopped` | Sticky terminal; closes ONLY recorded `block_id`; never kills shared session |
| `launching`/`running` | Orphan sweep / Rex closed | Post-`replay()` reconcile or 3 consecutive poll misses | `MissionFailed` (or `MissionFinished` if `last_exit == 0`) | Prevents stuck active runs; replay never re-launches (`bus.React` only) |
| Terminal | Manual retry | Owner submits with new `idempotency_key` | New `MissionQueued` (new ULID) | Prior terminal mission remains immutable audit history |

### 2.5 Scenarios (`GIVEN / WHEN / THEN`)
- **MS-1 (Opt-in & non-loopback refusal):** GIVEN `inkd` started with `--http-allow-any` (even with `--enable-agent-launch`), WHEN a TCP client posts `POST /v1/projects/agentink/missions`, THEN `LocalLaunchGuard` returns `403 Forbidden` and invokes zero `Runtime.Launch` calls.
- **MS-2 (Idempotency & retry after failure):** GIVEN a running mission created with `idempotency_key: "k1"`, WHEN a duplicate request arrives with `"k1"`, THEN `inkd` returns `200 OK` with the existing mission without spawning a second Rex window; GIVEN a failed mission (`MissionFailed`) with `"k2"`, WHEN Garrison resets the key to `"k3"` and retries after Rex starts, THEN a new `201 Created` mission launches cleanly.
- **MS-3 (Idle zero-polling & restart reconciliation):** GIVEN 0 active missions, WHEN `watchmissions` runs for 10 s, THEN it makes 0 Rex subprocess calls; GIVEN 1 `MissionRunning` replayed from `events.jsonl` whose Rex block no longer exists, WHEN `inkd` restarts, THEN post-`replay()` reconciliation emits `MissionFailed` without re-launching the agent.

---

## 3. Batched Clarify Rounds & CLI `--json` Fix (`D6`, `Q4 A`)

### 3.1 Additive Schemas & Endpoint
- `contracts/question.schema.json` adds optional `round_id` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`).
- `contracts/answer.schema.json` adds optional `round_id`, `batch_id` (ULID), and `delivery_mode` (`"single" | "batch"`).
- `contracts/event.schema.json` adds `AnswerBatchConfirmed` (`subject: round/<batch_id>`) and `MissionQueued`/`MissionLaunching`/`MissionRunning`/`MissionFinished`/`MissionFailed`/`MissionStopped` (`subject: mission/<id>`).
- `POST /v1/questions/confirm-batch` accepts `{round_id?, actor?, answers: [{question_id, question_rev, fields, words}]}` and **MUST** execute pre-validation under `confirmanswer`'s `h.mu` in strict precedence order before emitting any event:
  1. **Structural check (`400 Bad Request`, zero events):** reject empty (`0`), oversized (`> 50`), malformed non-ULID `question_id`, duplicate `question_id`, or `question_rev < 1`.
  2. **Existence check (`404 Not Found`, zero events):** look up every `question_id`; if any is unknown, return `404` with per-question `errors[]`.
  3. **Domain & schema check (`400 Bad Request`, zero events):** reject mixed-project batches, any missing boolean `stamp` on `critical: true` (`security.md §3 #14`), empty `words`, or `contracts.Validate(contracts.Answer, ...)` failure, returning `400` with per-question `errors[]`.
  4. **Conflict check (`409 Conflict`, only when steps 1–3 produced zero errors):** check already-answered/withdrawn status and stale `question_rev` (`security.md §3 #16`); if any item conflicts, emit `AnswerRejected` ONLY for stale-`rev` item(s), append ZERO `AnswerConfirmed` events, and return `409` with per-question `errors[]`.
  5. **Commit:** on all-valid pre-check, append N × `AnswerConfirmed` (`delivery_mode: "batch"`, `batch_id`, optional `round_id`) and 1 × `AnswerBatchConfirmed` (`subject: round/<batch_id>`, `data: {batch_id, round_id?, question_ids[]}`). If a disk I/O error interrupts appends mid-batch, return `500 Internal Server Error` with `{error, committed_ids, uncommitted_ids}`.
- `internal/app/app.go` **MUST** subscribe `a.deliver.Handle` via `bus.React` to BOTH `AnswerConfirmed` AND `AnswerBatchConfirmed`.
- `deliveranswer` **MUST** skip individual `AnswerConfirmed` when `delivery_mode == "batch"`; on `AnswerBatchConfirmed` it **MUST** filter `question_ids` to those whose `AgentRef` has `Orchestrator == "rex"` (skipping non-`rex` questions unchanged, matching `deliveranswer/worker.go:187-189`), group them by distinct `AgentRef` (`Orchestrator`, `RexServer`, `RexSession`, `RexBlock`), send ONE `rex send` + `rex send-key enter` per distinct `AgentRef` carrying ONLY `round_id`/`batch_id`, `question_id` list, and `ink answer <id> --json` retrieval command(s) (**NEVER** owner answer words, option labels, scratch notes, or summary prose — `security.md §3 #13`), and publish per-question `AnswerDelivered` / `DeliveryFailed` (`subject: question/<id>`) for those `rex` questions.
- `cmd/ink` **MUST** accept `--json` and `--socket` before or after subcommands (stopping at `--` and respecting value-taking flags, including zero-arg commands `status`, `project list`, `device list`, `device revoke`) so both `ink --json answer <id>` and `ink answer <id> --json` exit `0`.

### 3.2 Round Lifecycle Table

| State | Leave path | Trigger / Actor | Event(s) emitted | Side effect / Recovery |
|---|---|---|---|---|
| Staged in `#question-dialog` | Submit success | All items pass under `h.mu` | N × `AnswerConfirmed` (`batch`) + 1 × `AnswerBatchConfirmed` | `deliveranswer` wakes each `AgentRef` once (IDs only) + N × `AnswerDelivered`; drafts cleared |
| Staged in `#question-dialog` | Validation error (`400`) | Missing critical `stamp` / empty words / duplicate ID / mixed project | None | Returns `400` + per-question errors; `#question-dialog` retains all staged drafts |
| Staged in `#question-dialog` | Conflict (`409`) | Stale `question_rev` or already answered | `AnswerRejected` (for stale `rev`); zero `AnswerConfirmed` | Returns `409` + per-question errors; `#question-dialog` retains all staged drafts |
| Confirming | Disk I/O failure mid-batch | Append fails at item `k` | `AnswerConfirmed` for `1..k-1` | Returns `500` with `committed_ids` & `uncommitted_ids` |
| Confirmed batch | Wake-up delivery fails | Rex unreachable for one `AgentRef` | `DeliveryFailed` per affected question | Answers remain `confirmed` and readable via `ink answer <id> --json` |

### 3.3 Scenarios (`GIVEN / WHEN / THEN`)
- **RD-1 (Single wake-up per distinct `AgentRef`, zero answer words):** GIVEN 3 questions in `round_id: "r1"` where Q1–Q2 belong to Rex block `B1` and Q3 belongs to Rex block `B2`, WHEN `POST /v1/questions/confirm-batch` confirms all 3 with owner words `"SECRET_NOTE"`, THEN `deliveranswer` runs exactly 1 `rex send` to `B1` (listing Q1, Q2) and 1 `rex send` to `B2` (listing Q3), neither prompt contains `"SECRET_NOTE"`, and all 3 questions emit `AnswerDelivered` (`subject: question/<id>`).
- **RD-2 (Atomic conflict rejection):** GIVEN Q1 (`rev 1`) and Q2 (`rev 2` on server, client sends `rev 1`), WHEN `POST /v1/questions/confirm-batch` is called, THEN `inkd` emits `AnswerRejected` for Q2, emits 0 `AnswerConfirmed` events for Q1 or Q2, and returns `409 Conflict` naming Q2.
- **RD-3 (CLI trailing `--json`):** GIVEN a confirmed question `<id>`, WHEN `ink answer <id> --json` and `ink --json answer <id>` and `ink status --json` run, THEN all exit `0` with valid JSON; WHEN `ink spec log INK-4 -- --json` runs, THEN `--json` is treated as log text, not a flag.
