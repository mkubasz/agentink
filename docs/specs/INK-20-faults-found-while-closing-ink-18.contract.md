# INK-20 Contract — Estate Steward Warm Sessions, Mission Telemetry, `DeliveryFailed` Visibility & Parallel Build Boundaries

- **Spec:** `docs/specs/INK-20-faults-found-while-closing-ink-18.md`
- **ADR:** `docs/adr/0023-long-lived-steward-sessions-and-mission-delivery-visibility.md` (`proposed`, amends `ADR 0018`)
- **Status:** **DECIDED** (owner confirmed Architect Clarify `1A 2A 3A 4A 5A 6A` on 2026-12-20; deleted on `/spec-close INK-20`)
- **Audience:** Slice A (Backend Go) and Slice B (Frontend Web) parallel implementers, Reviewer, and QA.
- **Normative keywords:** `MUST`, `MUST NOT`, `SHOULD`, `MAY` follow RFC 2119.
- **Confirmed decisions:** `D1 -> A` (`Stop` kills `-pgid` and rotates `session_id`; next turn respawns with full history), `D2 -> A` (max 4 warm sessions with LRU idle eviction + 15 min idle TTL), `D3 -> A` (async `202 Accepted` retry enqueue via `deliveranswer.Worker`), `D4 -> A` (3rd `Resume` tab + 1-line `Activity` failure alert), `D5 -> A` (new `ADR 0023` amending `0018`), `D6 -> A` (2 disjoint parallel worktrees: Slice A Backend Go + Slice B Frontend Web, plus post-merge Integration Task 12).

---

## 1. Estate Steward Warm-Session & Vault Contract (`Done #7`, `#17`)

### 1.1 Wire Surfaces, Pre-Header Slot Acquisition & `SessionFingerprint`

All mutating/chat/test routes under `/v1/steward/*` MUST be wrapped in `httpapi.LocalLaunchGuard` on TCP (`internal/app/app.go`) and sit behind `httpapi.LoopbackGuard` (`Content-Type: application/json`, loopback `Host`/`Origin`/`Sec-Fetch-Site`).

#### `POST /v1/steward/chat` (extended backward-compatible request)

```json
{
  "session_id": "550e8400-e29b-41d4-a716-446655440000",
  "provider_id": "claude-haiku",
  "model": "haiku",
  "effort": "low",
  "temperature": 0.2,
  "system_prompt": "...",
  "messages": [
    { "role": "user", "content": "..." }
  ],
  "delta_messages": [
    { "role": "tool", "tool_call_id": "call_1", "content": "{...}" }
  ],
  "tools": []
}
```

- `session_id` (optional string): per-browser-tab identifier matching `^[A-Za-z0-9_-]{8,128}$`.
  - When `session_id` is omitted/empty, the handler MUST execute stateless one-shot `AIProvider.StreamChat` (preserving `internal/app/knowledge.go` and `internal/app/orders.go`).
  - When `session_id` is present AND the resolved provider is non-resident (`openai`, `codex`, or `generic`), `HandleChat` MUST first close any existing warm session bound to `req.SessionID` (preventing an orphaned idle resident CLI process from lingering until idle TTL) and then execute stateless one-shot `AIProvider.StreamChat`.
- **Exact `SessionFingerprint`:** Every warm session stores a canonical `SessionFingerprint` computed from:
  1. `ProviderID` (resolved provider ID)
  2. `Kind` (`"cli"`)
  3. `CLIDialect` (`"claude"` | `"agy"` | `"pi"`)
  4. `Binary` (resolved binary path)
  5. `EffectiveModel` (`firstNonEmpty(req.Model, cfg.Model)`)
  6. `EffectiveEffort` (`firstNonEmpty(req.Effort, cfg.Effort)`)
  7. `ConfigDir` (expanded)
  8. `SettingsFile` (expanded)
  9. `ExtraArgs` (exact slice)
  10. `Env` (sorted key/value pairs)
  11. `Temperature` (effective value)
  12. `MergedSystemPromptHash` (SHA-256 of `mergeSystemPrompt(req.SystemPrompt, vault.SystemPrompt())`)
  13. `ToolsHash` (SHA-256 of canonicalized `req.Tools`)
- **Pre-header slot acquisition (MUST):** For resident CLI requests with `session_id`, `HandleChat` MUST validate `session_id`, resolve the provider, and acquire the `SessionManager` slot (including checking `ErrSessionBusy` -> `409 Conflict` and `ErrSessionLimitReached` -> `429 Too Many Requests`) **BEFORE** clearing the write deadline or calling `w.WriteHeader(http.StatusOK)` / `rc.Flush()`, so capacity and busy rejections are returned as clean HTTP JSON errors rather than truncated `200 OK` SSE streams.
- `delta_messages` (optional `[]api.StewardMessage`): incremental messages produced since the previous turn on the same warm session (e.g., new user prompt or ReAct tool results).
  - Warm hit (existing live resident process with matching `SessionFingerprint`): server MUST feed ONLY `delta_messages` (or trailing user/tool messages if omitted) into the resident CLI process — it MUST NOT resend `<system_instructions>`, `<steward_tool_protocol>`, or prior `<conversation>` history.
  - Cold start (first turn, post-eviction, post-idle-TTL, post-Stop, post-crash, or post-fingerprint-mismatch): server MUST transparently start a fresh resident CLI process and bootstrap it with `<system_instructions>`, `<steward_tool_protocol>`, and the full `messages` array.
- SSE stream response (`text/event-stream`): emits `data: <StewardStreamChunk JSON>\n\n`. `StewardStreamChunk` MAY include optional `session_mode` (`"warm"` | `"oneshot"`) on the `done` chunk.
- HTTP error codes (all returned pre-header as JSON):
  - `400 Bad Request`: invalid `session_id` characters/length or empty `messages`.
  - `409 Conflict`: Steward disabled, provider disabled, or concurrent request already streaming on the SAME `session_id` (`ErrSessionBusy`).
  - `429 Too Many Requests`: all `maxWarmSessions` (`4`) slots are actively mid-turn and none is idle for LRU eviction (`ErrSessionLimitReached`).

#### `POST /v1/steward/sessions/{id}/close` (new)

- Request: `Content-Type: application/json`, body `{}` (compatible with `fetch(..., { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}', keepalive: true })` and `navigator.sendBeacon(url, new Blob(['{}'], { type: 'application/json' }))` under `LoopbackGuard`).
- Response: `200 OK` with `{"closed": true, "session_id": "<id>"}` (idempotent: returns `200 OK` with `{"closed": false, "session_id": "<id>"}` when already closed or unknown).
- Security: MUST be wrapped in `LocalLaunchGuard` on TCP and reject invalid `{id}` with `400 Bad Request`.

#### `POST /v1/steward/test` & Profile Config Mutation Isolation (`Must not #2`)

- `POST /v1/steward/test` MUST build an isolated one-shot `AIProvider` and MUST NOT read, acquire, reset, invalidate, or kill any active warm session in `SessionManager`.
- `profile-dialog.js:425-445` (`saveProvider()` at `:433`, Test button) MUST dirty-check the provider form fields against the currently saved provider record and MUST skip calling `saveProvider()` (`PUT /v1/steward/providers/{id}`) before `POST /v1/steward/test` when no provider field was edited.
- `PUT /v1/steward/config` and `PUT /v1/steward/providers/{id}` MUST invalidate and kill ONLY warm sessions whose effective `SessionFingerprint` changed (or whose provider or Steward became disabled/deleted). Changing unrelated settings (`permission_mode`, `max_active_missions`, `knowledge_auto_enrich`, `profile_workflows`, `name`, `language`, `max_iterations`, or re-saving identical provider fields) MUST leave active warm sessions untouched.

### 1.2 Resident CLI Dialect Protocols, Hook Isolation & Turn-Error Drain

| Dialect | Resident launch args (omits argv prompt) | Stdin turn frame (1 NDJSON line) | Turn-end stdout boundary & error recovery | Child env & hook isolation |
|---|---|---|---|---|
| `claude` | `-p --input-format stream-json --output-format stream-json --verbose --include-partial-messages --no-session-persistence --disable-slash-commands --tools ""` + `--strict-mcp-config --mcp-config '{"mcpServers":{}}'` (unless `--mcp-config` is already in `extra_args`; verified via `claude --help` during `INK-20` Researcher `RQ1 -> A` on 2026-12-20, vault `Tickets/INK-20-faults-found-while-closing-ink-18/02-researcher.md`) + optional `--model`, `--effort`, `--settings`, `extra_args` | `{"type":"user","message":{"role":"user","content":"<prompt>"}}` | `{"type":"result",...}`. If `is_error == true`, emit SSE `error` and terminate process so next turn respawns cleanly | Set `AGENTINK_HOOK_DISABLE=1`; strip `AGENTINK_MISSION_ID`, `REX_SESSION`, `REX_WINDOW`, `REX_BLOCK`, `REX_SERVER`; preserve `setClaudeConfigDir` rule |
| `agy` | `--input-format stream-json --output-format stream-json --disable-slash-commands` + optional `--model`, `--effort`, `--settings`, `extra_args` (**MUST omit `-p`/`--print`**) | `{"event":"user","message":{"role":"user","content":"<prompt>"}}` | `{"event":"result","result":{...}}`. If `status != "SUCCESS"`, emit SSE `error` and terminate process so next turn respawns cleanly | Set `AGENTINK_HOOK_DISABLE=1`; strip `AGENTINK_MISSION_ID`, `REX_*`; set `ANTIGRAVITY_CONFIG_DIR` |
| `pi` | `--mode rpc --no-session --no-tools --no-extensions --no-mcp --no-skills --no-prompt-templates --no-context-files` + optional `--model`, `--thinking`, `extra_args` (**MUST omit `-p`**) | `{"id":"req-<n>","type":"prompt","message":"<prompt>"}` | `{"type":"agent_settled",...}`. If assistant `message_end` carries `stopReason:"error"` / `errorMessage`, `SessionManager` MUST either drain stdout through `agent_settled` before returning to `idle` OR kill `-pgid` and delete the session so leftover `turn_end`/`agent_settled` frames NEVER desync the next turn | Set `AGENTINK_HOOK_DISABLE=1`; strip `AGENTINK_MISSION_ID`, `REX_*`; set `PI_CODING_AGENT_DIR` |
| `codex`, `generic`, `openai` | Stateless one-shot (`CLIProvider.StreamChat` / `OpenAICompatProvider.StreamChat`) | N/A | EOF | Set `AGENTINK_HOOK_DISABLE=1` and strip `AGENTINK_MISSION_ID`, `REX_*` for CLI |

- **Hook disable guard (`cmd/ink/hook.go:57`):** `runHook` MUST check `strings.TrimSpace(getenv("AGENTINK_HOOK_DISABLE")) == "1"` before reading stdin or calling `registerHookMission` (`cmd/ink/hook.go:71,90-93`) and exit `0` immediately (printing `{}`), ensuring Steward's resident CLI children NEVER auto-register phantom external missions in `inkd`.
- **Process-group teardown (`internal/steward/domain/process_unix.go`):** Every resident CLI process AND one-shot `CLIProvider` child (`internal/steward/domain/cli_provider.go`) MUST launch with `SysProcAttr{Setpgid: true}`. Teardown closes `stdin`, waits up to `1s`, sends `SIGTERM` to `-pgid`, waits up to `1s`, then sends `SIGKILL` to `-pgid` and reaps via `cmd.Wait()` so zero orphan or zombie processes survive.

### 1.3 Steward Warm-Session Lifecycle State Table

Every warm session transitions exclusively through the following rows (confirmed `D1 -> A`, `D2 -> A`):

| Trigger / Exit Path | Current State | Action Performed by `SessionManager` / Browser | Resulting State | Client / Next-Turn Behavior |
|---|---|---|---|---|
| **Turn complete (success)** | `streaming` | Update `lastUsedAt = now()`, release per-session turn lock, keep process alive and stdout reader parked | `idle` (warm) | Next message or ReAct tool-result iteration reuses same OS PID with `delta_messages` only |
| **Turn error (`claude` `is_error`, `agy` non-`SUCCESS`, `pi` `message_end` error)** | `streaming` | Emit SSE `error` + `done`; drain through dialect turn-end (`agent_settled` on `pi`) OR kill `-pgid`, reap, and delete session entry | `idle` (only if cleanly drained through turn-end) or `terminated` | Zero leftover frames on stdout; next turn either runs cleanly on drained session or transparently spawns a fresh warm PID from `messages` |
| **Drawer hidden (`X`/`Esc`/`⌘.`)** | `idle` or `streaming` | No close call sent by browser (`closeSheet()` only hides `<dialog>`) | unchanged (`idle` / `streaming`) | Opening drawer again continues on the same warm OS PID |
| **Mid-turn OR mid-tool/approval `Stop` (`D1 -> A`)** | `streaming` or `idle` (waiting on tool/approval) | Browser `stopRun()` aborts fetch, calls `POST /v1/steward/sessions/{old_id}/close`, and rotates immediately to a fresh `session_id`; server closes stdin, kills `-pgid`, reaps, deletes `old_id` | `terminated` (removed) | UI keeps chat history; next message uses the fresh `session_id` and transparently spawns a fresh warm PID bootstrapped from `messages` |
| **Clear button (`clearChat()`)** | `idle` or `streaming` | Browser aborts fetch, calls `POST /v1/steward/sessions/{old_id}/close`, and rotates immediately to a fresh `session_id`; server kills `-pgid`, reaps, deletes `old_id` | `terminated` (removed) | UI clears chat; rapid next message uses the new `session_id` with zero race against old close |
| **Tab unload / reload (`pagehide` / `beforeunload`)** | `idle` or `streaming` | Browser fires `fetch(..., { keepalive: true, headers: {'Content-Type':'application/json'}, body:'{}' })` (fallback `sendBeacon` JSON `Blob`) to `/close`; server kills `-pgid`, reaps, deletes entry | `terminated` (removed) | Tab 2 closing/reloading NEVER affects Tab 1's different `session_id` |
| **Quick-selector change (`#steward-composer-model`, `#steward-quick-{provider,model,effort}`)** | `idle` or `streaming` | Browser immediately calls `POST /v1/steward/sessions/{old_id}/close` and rotates to a fresh `session_id` | `terminated` (removed) | Next message immediately spawns fresh warm PID (or stateless HTTP) with newly selected provider/model/effort |
| **Warm `session_id` switched to non-resident provider (`openai`/`codex`/`generic`)** | `idle` | `HandleChat` closes any existing warm session for `req.SessionID` (`-pgid` kill + reap + delete) before executing stateless `StreamChat` | `terminated` (removed) | Zero lingering idle CLI process after switching to HTTP/unsupported dialect |
| **Server config/provider mutation (`PUT /v1/steward/config`, `PUT/DELETE /v1/steward/providers/{id}`)** | `idle` or `streaming` | Compute whether each live session's effective `SessionFingerprint` changed or its provider/Steward became disabled/deleted; kill ONLY affected `-pgid`(s) | affected -> `terminated`; unaffected -> unchanged | Unrelated Profile edits (`permission_mode`, `max_active_missions`, etc.) and unchanged `Test` leave warm sessions alive |
| **Idle timeout (`D2 -> A`: 15 min)** | `idle` | Background reaper ticker (30 s interval, injectable clock in tests) detects `now - lastUsedAt >= idleTTL`, kills `-pgid`, reaps, deletes entry | `terminated` (removed) | Next message from that tab transparently bootstraps a fresh warm PID from `messages` |
| **Concurrency cap (`D2 -> A`: max 4) — idle victim available** | `4` entries, `>= 1` `idle` | Pre-header slot acquire evicts least-recently-used (`oldest lastUsedAt`) `idle` session (kills `-pgid`, reaps, deletes), then spawns new session | evicted -> `terminated`; new -> `streaming` | Evicted tab silently bootstraps fresh warm PID if used again later |
| **Concurrency cap (`D2 -> A`: max 4) — all 4 `streaming`** | `4` entries all `streaming` | Pre-header slot acquire rejects 5th concurrent turn with `ErrSessionLimitReached` (`429 Too Many Requests`); existing 4 turns unaffected | unchanged | UI displays localized limit error; retry succeeds as soon as any turn becomes `idle` |
| **Process crash / unexpected stdout EOF / non-zero exit** | `idle` or `streaming` | Emit SSE `error` + `done` (if streaming), kill `-pgid`, reap, delete dead entry from map | `terminated` (removed) | Panel stays responsive (not hung); next message transparently spawns fresh warm PID from `messages` |
| **Hub shutdown (`App.Close()`)** | any | `SessionManager.Close()` (`sync.Once`) stops reaper goroutine, cancels all in-flight turns, kills every live `-pgid`, waits on `wg.Wait()` | `closed` (0 children) | New chat requests after `Close()` return error; zero orphan CLI processes remain |

### 1.4 Vault Atomicity (`Done #7`)

- `Vault.UpdateConfig`, `Vault.UpsertProvider`, and `Vault.DeleteProvider` (`internal/steward/domain/vault.go`) MUST validate all fields on a candidate snapshot BEFORE mutating any `Vault` field AND MUST roll back in-memory state if `persistLocked()` returns an error.
- `persistLocked()` MUST write via `os.CreateTemp(dir, ".steward-*.tmp")` -> `Write` -> `Sync` -> `Close` -> `Chmod(0o600)` -> `os.Rename`, removing the temp file on any error.

### 1.5 GIVEN / WHEN / THEN Scenarios (Steward)

- **S1 (Warm reuse & ReAct delta):**
  - GIVEN a fake resident `claude` CLI echoing its OS PID and received stdin lines
  - WHEN Tab 1 sends Turn 1 (`session_id = "tab-1"`) and then Turn 2 (`session_id = "tab-1"`, `delta_messages = [tool_result]`)
  - THEN both turns run on the SAME OS PID, Turn 1 receives `<system_instructions>` + `<steward_tool_protocol>`, and Turn 2 receives ONLY the delta without repeating `<system_instructions>`.
- **S2 (Hook disable prevents phantom missions):**
  - GIVEN `AGENTINK_HOOK_DISABLE=1` in child env and a Claude `SessionStart` hook payload with non-empty `session_id`
  - WHEN `ink hook claude` executes
  - THEN it exits `0` immediately without calling `registerHookMission` or creating an external mission.
- **S3 (Mid-turn or mid-approval Stop & rotation — D1):**
  - GIVEN `"tab-1"` is streaming (or idle awaiting tool approval) on PID A
  - WHEN the owner clicks Stop
  - THEN `stopRun()` aborts fetch, closes `"tab-1"` (terminating and reaping PID A), rotates to `"tab-1b"`, and the next message starts PID B with full `messages` history cleanly.
- **S4 (`pi` error-then-next-turn recovery):**
  - GIVEN a fake resident `pi --mode rpc` CLI that returns assistant `message_end` (`stopReason: "error"`) followed by `turn_end` and `agent_settled` on Turn 1, and a normal reply on Turn 2
  - WHEN Turn 1 fails and Turn 2 is sent on the same `session_id`
  - THEN Turn 1 surfaces the error cleanly and Turn 2 succeeds without receiving leftover `turn_end`/`agent_settled` frames from Turn 1.
- **S5 (`POST /v1/steward/test` & unrelated config isolation):**
  - GIVEN `"tab-1"` is warm on PID A
  - WHEN `POST /v1/steward/test` runs for the same provider OR `PUT /v1/steward/config` toggles `permission_mode`
  - THEN PID A remains alive and serves the next `"tab-1"` turn unchanged.
- **S6 (Pre-header `409`/`429` & Vault rollback):**
  - GIVEN 4 actively streaming sessions (or 1 streaming session on `"tab-1"`)
  - WHEN a 5th concurrent `session_id` (or a duplicate concurrent `"tab-1"`) calls `POST /v1/steward/chat`
  - THEN the server returns HTTP `429` (or `409`) JSON before any SSE headers are written.
  - GIVEN a vault with `permission_mode: "ask"` and `language: "en"`
  - WHEN `UpdateConfig` sets `permission_mode: "autonomous"` and invalid `language: "zz"` (or `persistLocked()` fails on a read-only directory)
  - THEN both in-memory `vault.Public()` and on-disk `steward.json` still have `permission_mode: "ask"`.

---

## 2. Mission Active/Finished Telemetry & SSE Contract (`Done #15`)

### 2.1 Telemetry Invariants (`internal/agents/domain/telemetry.go`, `runtime.go`, `process_tree.go`, `rex_runtime.go`)

1. **D1 (Stopped-subagent tombstone):** `applySubagentStop` MUST record `id` in a bounded `stoppedSubagents` tombstone set and move the entry to finished history (`FinishedAt = rec.At`). Subsequent late async `PostToolUse` / `tool_end` / `tool_start` records for a tombstoned `subagent_id` MUST NOT re-insert it into `nativeSubagents`.
2. **D2 (Sync `Agent` completion):** `applySubagentToolEnd` MUST clear the `agentId` extracted from parent `Agent` `tool_end` (and record tombstone + finished history) even when `s.hasNativeSubagents` is true.
3. **D3 (Structured background-shell detection):** `isBackgroundShellEnd` MUST NOT scan arbitrary `stdout`/`stderr` prose for substrings like `"still running"` or `"background shell"`. A shell tool is promoted to `Background: true` ONLY when its tool input specifies `run_in_background: true` OR its structured tool response specifies a non-empty `backgroundTaskId` / explicit structured `background: true` / `status: "running"`.
4. **D4 (Background completion & guarded OS reconciliation — `Must not #6`):**
   - `ApplyActivity` MUST parse `<task-notification>` blocks in `prompt` records (`<task-id>`, `<tool-use-id>`, `<status>` in `completed|failed|killed`) and move matching active shells to finished history.
   - `extractTaskOrShellID` MUST extract `"backgroundTaskId"`.
   - `InspectResult` (`internal/agents/domain/runtime.go`) MUST add `ProcessInspected bool` and `At time.Time`, populated by `RexRuntime.buildRunningInspectResult` (`rex_runtime.go`) from `ProcessInspector` (`process_tree.go`) ONLY when `ps` succeeded without timeout/error.
   - `ApplyRuntimeInspect` MUST reconcile stale `toolShells` ONLY when ALL of the following hold: `res.State == InspectRunning` AND `res.ProcessInspected == true` AND `res.RootPID > 0` AND `len(res.Shells) == 0` AND `res.At.Sub(sh.StartedAt) >= 5*time.Second`. It MUST NEVER evict active shells on `ps` timeouts/failures (`ProcessInspected == false`), `RootPID == 0`, external runtimes without process inspection, or non-shell `exec` command mismatches.
5. **Bounded finished history:** `MissionTelemetryState` MUST keep at most `100` finished subagents and `100` finished shells (newest-first FIFO) alongside exact monotonic counters (`FinishedSubagentCount`, `FinishedShellCount`). On terminal mission status (`finished`/`failed`/`stopped`), both active and finished telemetry snapshots MUST be cleared (strip hidden for ended missions).

### 2.2 `api.MissionView` & SSE Extensions

- `api.MissionSubagentView` and `api.MissionShellView` add optional `FinishedAt *time.Time` (`json:"finished_at,omitempty"`).
- `api.MissionView` adds:
  - `FinishedSubagentCount int` (`json:"finished_subagent_count,omitempty"`)
  - `FinishedSubagents []MissionSubagentView` (`json:"finished_subagents,omitempty"`)
  - `FinishedShellCount int` (`json:"finished_shell_count,omitempty"`)
  - `FinishedShells []MissionShellView` (`json:"finished_shells,omitempty"`)
- **Trailing-flush SSE (`internal/app/hooks.go` + `app.go`):** When `notifyMissionRuntime` suppresses an update inside the 400 ms `runtimeNotifyMinInterval` window, it MUST schedule one trailing `time.AfterFunc` flush for that `missionID` so the final transition (e.g., active count dropping to 0) always emits `MissionRuntimeUpdated`. All pending timers MUST be stopped cleanly in `App.Close()`.
- **Frontend SSE subscriptions:** Both `internal/web/assets/core/sse-worker.js` (`EVENT_TYPES`) and `internal/web/assets/core/realtime.js` (`DEFAULT_HUB_EVENTS`) MUST include `'MissionRuntimeUpdated'` and `'DeliveryFailed'`.

### 2.3 GIVEN / WHEN / THEN Scenarios (Telemetry)

- **T1 (Live replay zero-leak):**
  - GIVEN the D1, D2, D3, and D4 event sequences captured from `01MA79ABQ6398E5RW22GW8RQ0D`
  - WHEN folded by `MissionTelemetryState.ApplyActivity` and `ApplyRuntimeInspect` (`ProcessInspected: true, RootPID: 1234, Shells: nil`)
  - THEN active `SubagentCount == 0` and active `ShellCount == 0`, while `FinishedSubagentCount` and `FinishedShellCount` record the completed entries.
- **T2 (Failed `ps` never hides real running shell):**
  - GIVEN an active background shell started 30 s ago
  - WHEN `ApplyRuntimeInspect` runs with `ProcessInspected: false` (e.g. `ps` timed out) OR `RootPID: 0`
  - THEN the active background shell remains visible in `Shells`.
- **T3 (Finished cap + exact count):**
  - GIVEN 135 completed shells on one active mission
  - WHEN `Snapshot()` is read
  - THEN `len(FinishedShells) == 100` (newest-first) and `FinishedShellCount == 135`.
- **T4 (Trailing-flush SSE):**
  - GIVEN two telemetry transitions on `mission/M1` separated by 50 ms (`< 400ms`)
  - WHEN `notifyMissionRuntime` is invoked for both
  - THEN subscribers receive the first `MissionRuntimeUpdated` immediately and a second trailing `MissionRuntimeUpdated` after the 400 ms interval elapses.

---

## 3. `DeliveryFailed` Projection, Redaction, SSE Reason & Retry-Wake Contract (`Done #14`)

### 3.1 Projections, Status Buckets, Redaction & `session_resume.go`

- `api.InboxRow`, `api.Question`, and `api.MissionResumeQuestion` add:
  - `DeliveryError string` (`json:"delivery_error,omitempty"`)
  - `DeliveryFailedAt *time.Time` (`json:"delivery_failed_at,omitempty"`)
  - `CanRetryDelivery bool` (`json:"can_retry_delivery,omitempty"`)
- `api.EventStreamMessage` adds:
  - `Reason string` (`json:"reason,omitempty"`) — populated ONLY for `DeliveryFailed` from the redacted, 512-byte-capped `reason` string in `e.Data`.
- **Reason redaction & cap:** `deliveranswer/worker.go` MUST run `redact.Patterns` and cap `reason` to 512 bytes before emitting `DeliveryFailed`; `app.go` MUST apply the same redaction + 512-byte cap when populating `EventStreamMessage.Reason`.
- **Status bucket & `delivered` non-pollution invariant:** `Questions.Apply` (`internal/inbox/domain/question.go`) and `duckindex.applyDeliveryFailed` (`internal/platform/duckindex/projector.go`) MUST record `DeliveryError` and `DeliveryFailedAt` ONLY when the question's current status is `StatusConfirmed` (`"confirmed"`). A `DeliveryFailed` event arriving for a `delivered`, `withdrawn`, or `pending` question MUST be ignored (leaving `status` and `DeliveryError` untouched). Folding `DeliveryFailed` MUST NEVER move a question to `pending` / `Open`.
- **Auto-clear invariant:** Folding `AnswerDelivered` (or a new `AnswerConfirmed`) MUST clear `DeliveryError = ""` and `DeliveryFailedAt = nil`.
- **DuckDB schema (`internal/platform/duckindex/schema.go`):** `questions` table adds `delivery_error TEXT NOT NULL DEFAULT ''` and `delivery_failed_at TEXT NOT NULL DEFAULT ''` (rebuilt cleanly from `events.jsonl` per ADR 0012).
- **ADR 0001 boundary & all-paths `WithRetryCheck`:** `listinbox.Handler` (`internal/inbox/listinbox/listinbox.go`) MUST apply its injected `WithRetryCheck(func(questionID string) bool)` option on **ALL THREE** return paths (`h.query` DuckDB path, `h.questions`, and `h.fallbackRows`), and `getquestion.Handler` (`internal/inbox/getquestion/getquestion.go`) MUST apply `WithRetryCheck` before writing `api.Question` — wired in `internal/app/app.go` so `internal/inbox/*` never imports `internal/agents/*`.
- **`session_resume.go` `rex_block` fix:** `handleMissionResume` (`internal/app/session_resume.go:34-37`) MUST resolve `rexBlock` from `firstNonEmpty(mission.Handle["block"], mission.Handle["rex_block"])` and set `CanRetryDelivery` on `AnsweredQuestions`.

### 3.2 Protected Retry-Wake Endpoint (`POST /v1/questions/{id}/retry-delivery`)

- **Security:** Wrapped in `httpapi.LocalLaunchGuard` on TCP AND `httpapi.LoopbackGuard` (`Content-Type: application/json`, body `{}`).
- **Answer-as-data (`security.md` §3 #13):** The wake prompt sent to `rex` MUST contain ONLY `question_id` (and `batch_id`/`round_id` if applicable) and `ink answer <id> --json` — NEVER owner answer words or notes. `rex` invocation MUST pass `--session <block-id>` alongside `--block <block-id>`.
- **In-flight deduplication & typed errors (`deliveranswer.Worker`):** `Worker` MUST track queued/in-flight `question_id`s under `mu` and return typed sentinel errors from `RetryQuestion`: `ErrRetryAlreadyInFlight`, `ErrQueueFull`, `ErrWorkerClosed`.
- **Eligibility & HTTP status matrix (confirmed `D3 -> A`):**

| Question / Hub / Worker State | HTTP Status | Behaviour |
|---|---|---|
| Invalid ULID `{id}` | `400 Bad Request` | Reject |
| Unknown `{id}` | `404 Not Found` | Reject |
| Non-loopback peer or `--http-allow-any` on TCP | `403 Forbidden` | Rejected by `LocalLaunchGuard` |
| Missing `Content-Type: application/json` on TCP | `415 Unsupported Media Type` | Rejected by `LoopbackGuard` |
| `a.deliver == nil` (Rex delivery off) | `409 Conflict` | Reject (`"deliveranswer: rex delivery is disabled"`) |
| Question `pending` (`asked..confirming`), `withdrawn`, or already `delivered` | `409 Conflict` | Reject |
| Question `confirmed` with empty `DeliveryError` (no failure recorded) | `409 Conflict` | Reject |
| Question has no `rex` target in `a.agentRefs` | `409 Conflict` | Reject |
| Retry for `{id}` is already queued or executing (`ErrRetryAlreadyInFlight`) | `409 Conflict` | Reject (prevents concurrent double-wake) |
| Delivery queue is full (`ErrQueueFull`) | `429 Too Many Requests` | Reject (never returns false `202`) |
| Delivery worker is closed (`ErrWorkerClosed`) | `503 Service Unavailable` | Reject |
| Question `confirmed` + non-empty `DeliveryError` + `rex` target + `a.deliver != nil` + slot acquired | `202 Accepted` | Enqueue onto `a.deliver.RetryQuestion(...)`, return `{"queued": true, "question_id": "<id>"}`; outcome arrives asynchronously via `AnswerDelivered` or `DeliveryFailed` event + live SSE |

### 3.3 Replay vs Live Banner Rule (Frontend)

- On initial page load (`refreshAll()`), questions with historical `delivery_error` (e.g., the 47 historical entries in `agentink`) MUST render ONLY their persistent badge + reason + Retry button in `Answered`/`All` and Mission `Resume`/`Activity` — they MUST NOT trigger live `#status-banner` alerts on startup.
- On a live SSE `DeliveryFailed` event, the panel MUST show a `#status-banner` error alert containing the failure reason and refresh Inbox/Mission state so the badge and Retry button appear immediately. On a live SSE `AnswerDelivered` event, the panel MUST refresh state so the failure badge clears.

---

## 4. Mission Layout, Launch Dialog, Polish Refusals & Modules DOM Contracts (`Done #1–#3`, `#12`, `#13a`, `#16`, `#18`)

1. **Mission `Activity` 1440×900 layout & `Resume` tab (confirmed `D4 -> A`, `Done #16`):**
   - `#mission-view-tabs` holds three tabs: `#mission-tab-activity` (`Activity`), `#mission-tab-changes` (`Changes`), and `#mission-tab-resume` (`Resume`, controlling `#missions-resume-panel` moved from `index.html:622`, carrying a compact badge when linked questions have `delivery_error != ""`).
   - Inside `#mission-activity-pane`, `.missions-dsl-card` is collapsed by default behind a toggle button (auto-expanded while a search/DSL query is active). When linked questions have `delivery_error != ""`, a single-line compact alert renders above `#mtl-list` showing the reason and a direct „Ponów wybudzenie” button (or jumping to `Resume`).
   - On desktop viewports (including `1440×900`), `#missions-detail-card` when `Activity` is active fits within the viewport height using a flex column (`min-block-size: 0` on `#mission-activity-pane` and `.missions-timeline-wrap`, `flex: 1; overflow-y: auto` on `#mtl-list` pinned to newest messages, and `#missions-chat-form` including `#missions-chat-quick` pinned at the bottom) so BOTH latest `#mtl-list` messages and `#missions-chat-form` are visible without page scrolling.
   - `#mission-changes-pane` and `#timeline-dialog` (pop-out modal) MUST keep their existing scroll and rendering behaviour unchanged.
2. **Pop-out modal SVG icon (`Done #18`):**
   - The button in `internal/web/assets/missions.js` MUST render a CSP-safe `createElementNS("http://www.w3.org/2000/svg", ...)` icon (`btn btn-quiet btn-xs btn-icon`), zero `'Pop-out modal'` text node, and localized `aria-label` + `title` (`EN: "Pop-out modal"`, `PL: "Otwórz w oknie"`).
3. **`apiFetch` JSON `Content-Type` on mutating requests (`Done #12`, `#17`):**
   - `apiFetch` (`internal/web/assets/app.js`) MUST attach `'Content-Type': 'application/json'` for all `POST`, `PUT`, `PATCH`, and `DELETE` requests (unless explicitly overridden for binary upload), ensuring `DELETE /v1/projects/{slug}/village` and `DELETE /v1/steward/providers/{id}` pass TCP `LoopbackGuard` without HTTP 415.
4. **Polish hub refusal mapping (`Done #12`):**
   - `internal/web/assets/core/hub-errors.js` exports `formatHubError(err, lang)` translating known Go hub refusals (`httpapi.LocalLaunchGuard`, `httpapi.LoopbackGuard`, `httpapi.Decode`, `projects/domain`, `projects/modulemap`, `projects/village`) to Polish when `lang === 'pl'`, falling back to the Polish context prefix + raw server detail for unknown technical errors. Wired at `app.js:260,290,851,2246` and `modules.js:142,158,160`.
5. **Modules DOM close guard (`Done #13a`):**
   - `createModulesDialog` (`internal/web/assets/modules.js`) MUST reset `closeArmed = false` on dialog `close` and on `open(proj)`.
6. **Strict CSP & Zero-`innerHTML` (`ADR 0012`, `0018`, `0019`):**
   - Every new/modified asset under `internal/web/assets/` MUST pass `assertAssetFileStrictCSP` in `internal/web/web_test.go` (zero `innerHTML`, zero inline `style=`, zero `on*=`, zero build step).

---

## 5. Disjoint Parallel Build Slice Ownership (confirmed `D6 -> A`)

Slice A and Slice B have **zero overlapping files** (`Slice A ∩ Slice B = ∅`) and run concurrently in separate git worktrees branched cleanly from `HEAD`.

**Coordination with concurrent `INK-19`:** `internal/app/app.go` is shared with concurrent uncommitted `INK-19` host wiring (`hosts`, `enroll`, `hostAddr`, `wireHosts`, `hostRoutes`) in the main checkout. Slice A branches cleanly from `HEAD` in an isolated worktree, modifies ONLY Steward, Telemetry, and `DeliveryFailed` Retry-wake hunks in `internal/app/app.go`, and preserves all `INK-19` hunks during branch merge/reconciliation. All other concurrent `INK-19` files listed under **Protected — DO NOT TOUCH** below remain untouched by both slices.

| Owner | Scope | Exact Files (`create` / `modify`) |
|---|---|---|
| **Slice A — Backend Go** (Tasks 1–6) | `AGENTINK_HOOK_DISABLE` guard, Steward `SessionManager` + resident CLI dialects + `process_unix` + one-shot `Setpgid` + `Vault` atomicity, Telemetry D1–D4 + `ProcessInspected` reconciliation + finished history + trailing SSE, `DeliveryFailed` redaction/projection + `duckindex` + `WithRetryCheck` (all paths) + `session_resume` `rex_block` + Retry-wake + `deliveranswer` tests, Pi hook extension + `hook_install`, Knowledge isolation/sort/symlinks, Village `roadTarget`, Linux folder picker, 2 s module timeout test | `cmd/ink/{hook.go,hook_test.go}` (`modify`); `internal/platform/api/{steward.go,types.go,knowledge.go}` (`modify`); `internal/steward/domain/{provider.go,vault.go,cli_dialects.go,cli_provider.go,cli_stream.go,steward_test.go}` (`modify`), `internal/steward/domain/{process_unix.go,session_manager.go}` (`create`); `internal/steward/chat/{handler.go,handler_test.go}` (`modify`); `internal/agents/domain/{runtime.go,process_tree.go,rex_runtime.go,rex_runtime_test.go,telemetry.go,telemetry_test.go,missions.go,pi_hook_extension.js,hook_install.go,hook_install_test.go}` (`modify`); `internal/agents/deliveranswer/{worker.go,worker_test.go}` (`modify`); `internal/inbox/domain/{question.go,questions_test.go}` (`modify`); `internal/inbox/listinbox/listinbox.go` (`modify`); `internal/inbox/getquestion/getquestion.go` (`modify`); `internal/platform/duckindex/{schema.go,projector.go,queries.go,graph_queries.go,duckindex_test.go}` (`modify`); `internal/knowledge/manage/handler.go` (`modify`), `internal/knowledge/manage/handler_test.go` (`create`); `internal/knowledge/domain/{report.go,spec_context.go,knowledge_test.go}` (`modify`); `internal/projects/village/{generator.go,generator_test.go}` (`modify`); `internal/app/{app.go,app_test.go,hooks.go,hooks_test.go,session_resume.go,project_installer.go,module_context_test.go}` (`modify`), `internal/app/project_installer_test.go` (`create`) |
| **Slice B — Frontend Web** (Tasks 7–11) | Mission dialog 4 races + `apiFetch` JSON header, Mission active/finished telemetry UI + 1440×900 `Activity` layout + `Resume` tab + Pop-out SVG icon, SSE `DeliveryFailed`/`MissionRuntimeUpdated` + Inbox/Mission failure UI & Retry button, Steward browser `session_id` rotation + ReAct delta + warm hide + Clear/Stop/`pagehide` close + quick-selector invalidation + Profile Test dirty-check + provider `DELETE` JSON header, Polish hub refusals (`hub-errors.js`), Modules `closeArmed` reset + DOM close-guard tests + CSP check | `internal/web/assets/{index.html,app.js,attachments.js,missions.js,mission-timeline.js,modules.js,steward.js,steward-agent.js}` (`modify`); `internal/web/assets/app/{mission-dialog.js,inbox.js,question-dialog.js}` (`modify`); `internal/web/assets/core/{sse-worker.js,realtime.js}` (`modify`), `internal/web/assets/core/hub-errors.js` (`create`); `internal/web/assets/steward/{chat-sheet.js,profile-dialog.js,i18n.js}` (`modify`); `internal/web/assets/styles/{04-missions-inbox.css,05-scout-knowledge.css}` (`modify`); `internal/web/tests/{mission-launch.test.mjs,modules.test.mjs}` (`modify`), `internal/web/tests/{mission-view.test.mjs,delivery-failed.test.mjs,steward-session.test.mjs}` (`create`); `internal/web/web_test.go` (`modify`) |
| **Integration** (Task 12, post-merge) | Cross-slice `WebHandler` (`LoopbackGuard` + `LocalLaunchGuard` + warm Steward + Retry-wake + `DELETE` JSON + SSE) integration test & full `just gate && just race && just e2e` | `internal/app/steward_integration_test.go` (`create`) |
| **Protected — DO NOT TOUCH** | Concurrent `INK-19` files (excluding shared `internal/app/app.go` hunks noted above) & local panel village state | `docs/adr/README.md`, `docs/adr/0022-host-daemon-dials-the-hub-over-grpc.md`, `docs/specs/README.md`, `docs/specs/INK-19-remote-agents-on-a-vps-through-a-host-daemon.md`, `docs/specs/INK-19-remote-agents-on-a-vps-through-a-host-daemon.contract.md`, `justfile`, `e2e/hostprobe/`, `contracts/event.schema.json`, `contracts/host.proto`, `cmd/ink/{cli.go,flags.go,host.go}`, `cmd/inkd/{lifecycle.go,main.go}`, `internal/{hostd,hosts,platform/grpcapi,platform/hostpb}/`, `internal/app/hosts.go`, `internal/platform/api/hosts.go`, `internal/platform/config/{config.go,loopback.go,validate.go}`, `internal/platform/client/client.go`, `go.mod`, `go.sum`, `ACKNOWLEDGMENTS.md`, `.agentink/village.json` |
