# INK-8 contract — mission activity and spec flow through `ink`

The surfaces the developer builds against. Deleted at close; the lasting parts
go to `contracts/`, ADR 0016 and `.agents/skills/ink/SKILL.md`.

## 1. `ink hook <claude|agy>`

- **Input:** the agent's hook payload on stdin (JSON). Env: `AGENTINK_MISSION_ID`,
  `AGENTINK_PROJECT`, `AGENTINK_SOCKET`, `AGENTINK_BIN`, `AGENTINK_REDACT_ENV`
  (comma-separated env keys whose values are masked).
- **Output:** always `{}` on stdout, exit 0, within 1 s (own deadline 800 ms).
  Nothing on stderr that the agent shows to the model.
- No `AGENTINK_MISSION_ID` → nothing read beyond stdin, nothing sent, nothing written.
- Unparseable payload, payload > 5 MB, inkd down or slow → record dropped, still `{}`/0.
- Hook command in both settings files (constant, never an absolute path):
  `"$AGENTINK_BIN" hook <agent> 2>/dev/null || echo '{}'`.

## 2. `MissionActivity` record (one JSON line in `<data>/activity/<id>/activity.jsonl`)

| Field | Type | Notes |
|---|---|---|
| `seq` | int | assigned by inkd, per file, from 1 |
| `at` | RFC 3339 ms UTC | stamped by the adapter at process start |
| `mission_id` | string | `eventlog.NewID` pattern; mission or expedition |
| `project` | string | label from `AGENTINK_PROJECT` |
| `agent` | `claude` \| `agy` | |
| `kind` | `session_start` \| `prompt` \| `tool_start` \| `tool_end` \| `tool_failed` \| `notification` \| `permission_request` \| `turn_end` \| `session_end` \| `hub_stopped` \| `hub_started` | the last two written by inkd only |
| `tool` | string | tool name, for `tool_*` and `permission_request` |
| `tool_call_id` | string | pairs `tool_start`/`tool_end` (`tool_use_id`, `toolCall.id`) |
| `input` / `output` / `text` | clipped field | masked; `{ "text": "...", "clipped": true, "original_bytes": 612345 }` when over 256 KB (head + tail) |
| `idle` | bool | Claude `idle_prompt` notification |

Mapping payload → kind: Claude `SessionStart, UserPromptSubmit, PreToolUse,
PostToolUse, PostToolUseFailure, Notification, PermissionRequest, Stop,
SessionEnd`; agy per research §5a (`fullyIdle: true` on `Stop` → `turn_end`).

## 3. Hub routes

| Route | Where | Body / query | Result |
|---|---|---|---|
| `POST /v1/missions/{id}/activity` | socket only | one record without `seq` | 202; 400 bad id or body > 1 MiB |
| `GET /v1/missions/{id}/activity` | socket; TCP behind `LocalLaunchGuard` | `after=<seq>&limit=<n≤500>` | `{ "records": [...], "state": "...", "since": "...", "next_after": n }`; a known mission with no file → 200, `records: []`, its state, `next_after` = `after`; 404 when there is no file and no known mission |
| `GET /v1/missions/{id}/activity/stream` | as GET | — | SSE, one `activity` event per record; own broker, not the main stream |
| `DELETE /v1/missions/{id}/activity` | socket; TCP behind guards | — | 204; file removed; `MissionActivityDeleted` for missions only |
| `GET /v1/missions` | unchanged route | — | each mission gains `activity_state`, `activity_since`, `inbox_at` |

`{id}` not matching the `eventlog.NewID` pattern, or resolving outside
`<data>/activity`, → 400.

## 4. Events (project `events.jsonl`, `contracts/event.schema.json`)

- `MissionStateChanged` — `{ mission_id, state: working|awaiting_permission|awaiting_prompt|ended, tool?, since }`, only on change, no content.
- `MissionActivityDeleted` — `{ mission_id }`.
- `SpecChanged` gains `origin` (`flow` | absent) and `action` values `created`, `level`.

## 5. State rules (pure `decide`, `agents/domain`)

| Record | Sets |
|---|---|
| `session_start`, `prompt`, `tool_*` | `working` |
| `permission_request`, Claude permission `notification` | `awaiting_permission` (tool) |
| `turn_end` | `awaiting_prompt` |
| `session_end` | `ended` |
| record with `at` < current `since` | nothing |
| expedition with terminal status (`done`, `stopped`, `failed`) | overrides to `ended` in GET |

`inbox_at`: `since` for `awaiting_permission`, `since + 60 s` for `awaiting_prompt`, empty otherwise.

## 6. Spec flow through `ink`

| Command | New | Effect |
|---|---|---|
| `ink [--timeout D] …` | global flag | default 30 s |
| `ink spec move <ID> <Step> --project P --status S --note "…" --origin flow` | `--origin` | hub writes spec frontmatter + log line (local time); copier skips |
| `ink spec level <ID> <light\|medium\|high> --project P --note "…" --origin flow` | yes | hub writes `level:` + log line; floor rules stay in `flow.sh` |
| `ink spec new <path> --project P --origin flow` | yes | hub registers the file written by `/spec-new`, `SpecChanged{created}`; 409 (exit 1) when the board holds the id for another file |

`flow.sh`: binary `$AGENTINK_BIN` → `<repo>/bin/ink` → `ink`; `--timeout 3s`;
`bump done …` stays local. Exit 2, 3 or timeout → local write (skipped when the
spec's last log line already holds the note and step/status match); exit 1 →
`bump` fails, nothing written. An inkd older than `ink` answers a route it lacks
with the mux's plain-text 404/405: `ink` exits 3 ("restart inkd"), so the flow
writes locally.

## 7. Lifecycle of one record

| Moment | Who | Outcome |
|---|---|---|
| agent event | agent → `ink hook` | masked, clipped record |
| sent | `ink hook` → socket | one attempt, ≤ 800 ms |
| inkd down | — | dropped; gap shown by `hub_stopped`/`hub_started` |
| accepted | `recordactivity` | appended + fsync; `seq`; state change → event |
| live | activity broker | to open timelines |
| restart | inkd | file read on demand; state from replay |
| deleted | owner, "Usuń historię" | file removed; milestone for missions |
