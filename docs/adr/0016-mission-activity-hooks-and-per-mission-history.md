# 0016 — Mission activity from agent hooks, kept per mission beside the event log

- **Status:** accepted 2026-12-16 — on INK-8's green gate (27/27 rows at `769bd05`, the live `claude` and `agy` rows run by the owner)
- **Date:** 2026-12-16
- **Spec:** docs/specs/archive/INK-8-real-time-mission-activity-tracking-and-history.md · **Decision point:** DP1–DP6 (AQ1–AQ6)

## Context

A mission launched from the Garrison, or a Scout expedition, shows only
`running`/`exited`: `watchmissions` polls Rex Inspect every 3 s and sees no
prompt, tool call or turn end. The owner asked for a live timeline and a history
that outlives the agent's own transcript (INK-8 Q1 B, Q2 B, Q3 A, Q5 A, Q6 A).

- Claude Code and agy both run `command` hooks on session start, prompt, tool
  use, turn end and session end; Claude also reports permission and idle prompts.
  Claude accepts hooks per session through `--settings <file>`. agy rejects
  `hooks` in `--settings`, and a user-level `hooks.json` is loaded but does not
  fire (four probes, 2026-12-16); only `<cwd>/.agents/hooks.json` in a trusted
  folder fires (INK-8 research §5a).
- Missions and expeditions launch through the same `agents/domain.Runtime.Launch`
  (`internal/agents/dispatchmission/handler.go:188`,
  `internal/app/scout_launcher.go:66`).
- The project event log is fsynced, indexed in DuckDB on every append and
  replayed at start (`internal/platform/eventlog/log.go:117-126`,
  `internal/app/app.go:179-185`); ADR 0005 sizes it at a few MB and defers a
  spool until there is evidence the daemon is often down (ADR 0005:89-91).
  ADR 0001:124-125 and `docs/architecture/security.md:26` make it the only history.
- Full tool input and output (up to 256 KB each, Q5 A) and a "delete history"
  button (Q6 A) do not fit an append-only log.

## Decision

1. **Source.** Agents report through hooks: a `command` hook runs
   `agentink-cli hook <claude|agy>`, which reads the payload on stdin, drops it when
   `AGENTINK_MISSION_ID` is unset, normalizes it to a `MissionActivity` record,
   masks secrets (exact values of the launch env keys in `AGENTINK_REDACT_ENV`,
   the `token:` line, known patterns), clips each field head+tail to 256 KB,
   (masking decodes JSON and masks each string as plain text — the field's
   JSON and up to two documents nested in its strings — so no escaping
   depth is guessed (developer DQ2 A); the value of a JSON key that ends in
   a secret word is masked whole, a string, number, object or array, and an
   authorization keeps its scheme; in plain text a quoted value is masked to
   its closing quote or the line's end, an unquoted one to whitespace, a
   separator or an unescaped quote; a field over its budget (256 KB, 512 B
   for a `tool_start` input) by more than 16 KB is masked in its head and
   tail pieces, which are no longer JSON, by the plain-text rules, which
   fail closed there: a backslash and what it escapes stay inside a value;
   agentink-service repeats the rules bar the exact values, and on a cut field, no
   longer JSON, its plain-text pass may mask more than the adapter did, up
   to the cut, never less),
   stamps `at`, posts it once to agentink-service over the socket within 800 ms,
   prints `{}` and always exits 0.
2. **Injection.** An `ObservedRuntime` decorator around the runtime adds the
   hooks at launch: `--settings <data>/hooks/claude-settings.json` (0600, async
   hooks) for `claude`; `<cwd>/.agents/hooks.json`, created when absent, never
   overwriting the owner's file, and listed in `git rev-parse --git-path
   info/exclude`, for `agy` (AQ3 A). Both files run the constant command
   `"$AGENTINK_BIN" hook <agent> || echo '{}'`; a hooks file is the hub's own
   only when it is byte-equal to the rendered content. It sets `AGENTINK_MISSION_ID`,
   `AGENTINK_PROJECT`, `AGENTINK_SOCKET`, `AGENTINK_BIN`, `AGENTINK_REDACT_ENV`.
   The zero-value `config.Config{}` injects nothing.
3. **Storage (AQ1 A).** Records go to `<data>/activity/<id>/activity.jsonl`
   (0600, directory 0700, agentink-service the single writer, id checked against the
   `eventlog.NewID` pattern and contained in `<data>/activity`). The project
   event log receives only content-free milestones: `MissionStateChanged`
   (`working`, `awaiting_permission`, `awaiting_prompt`, `ended`, with `since`)
   and `MissionActivityDeleted` (expeditions, which have no mission stream, get
   neither; their state is computed from the file and overridden by the
   expedition's terminal status). Reading activity is socket-only or behind
   `LocalLaunchGuard` on TCP. This is an exception to ADR 0001:124-125 and
   `security.md:26` for activity content.
4. **State.** A pure `decide` in `agents/domain` turns records into state
   changes, ignoring records older than the last change; `SessionEnd` gives
   `ended`, a later `SessionStart` gives `working` again; the mission lifecycle
   stays with `watchmissions` (ADR 0013).
5. **Live view.** Records reach an open timeline through a per-mission SSE
   stream, never the main 64-slot stream. `/v1/missions` carries `inbox_at`
   (`since` + 60 s for `awaiting_prompt`, `since` for a permission wait, AQ5 A)
   and the panel shows the "waiting" Inbox row from it. It is not a question: no e-ink page, no Withdraw.
6. **Hub down (AQ4 A).** No spool: a record sent while agentink-service is down is lost and
   the timeline shows the gap between the `hub_stopped` marker written by
   `App.Close` and the `hub_started` marker written at start into the activity
   files of non-terminal missions; after a crash, from the last record to
   `hub_started`, labelled a possible gap. ADR 0005:89-91 stands.
7. **Spec flow through `agentink-cli` (AQ2 A).** `flow.sh` reports moves, levels and new
   specs through `agentink-cli spec move|level|new --origin flow`; the hub writes the spec
   file and its log (`bump done …` stays local: the hub's Done column accepts
   only `done`); `flow.sh` keeps writing the Obsidian board and `_index.md`,
   and the Obsidian copier skips `origin=flow` events. An old `agentink-cli`, no agentink-service or a
   timeout falls back to today's local write; a hub refusal fails the `bump`. agentink-service rescans registered `docs/specs/` every
   2 s.

## Surfaces

The lasting part of INK-8's working contract; the tests named in the spec's
gate table check each line.

- **`agentink-cli hook <claude|agy>`:** payload on stdin; env `AGENTINK_MISSION_ID`,
  `AGENTINK_PROJECT`, `AGENTINK_SOCKET`, `AGENTINK_BIN`, `AGENTINK_REDACT_ENV`;
  always `{}` on stdout and exit 0 within 1 s (own deadline 800 ms); no mission
  id → nothing sent; a payload over 5 MB or unparseable → dropped.
- **Record** (one JSON line of `<data>/activity/<id>/activity.jsonl`): `seq`
  (agentink-service, from 1), `at` (adapter, RFC 3339 ms UTC), `mission_id`, `project`,
  `agent`, `kind` (`session_start`, `prompt`, `tool_start`, `tool_end`,
  `tool_failed`, `notification`, `permission_request`, `turn_end`,
  `session_end`; `hub_stopped`/`hub_started` from agentink-service only), `tool`,
  `tool_call_id`, `input`/`output`/`text` as `{text, clipped, original_bytes}`
  when cut, `idle`.
- **Routes:** `POST /v1/missions/{id}/activity` (socket only; 202, 400 on a bad
  id or a body over 1 MiB); `GET …/activity?after=&limit=≤500` →
  `{records, state, since, next_after}` (a known mission without a file → 200
  and no records; neither → 404); `GET …/activity/stream` (SSE, own broker);
  `DELETE …/activity` (204). Reads go through the socket or `LocalLaunchGuard`
  on TCP. `GET /v1/missions` adds `activity_state`, `activity_since`, `inbox_at`.
- **State:** `session_start`, `prompt`, `tool_*` → `working`; a permission
  request → `awaiting_permission`; `turn_end` → `awaiting_prompt`;
  `session_end` → `ended`; a record older than `since` changes nothing; an
  expedition's terminal status overrides to `ended`.
- **Spec flow:** `agentink-cli --timeout D`; `agentink-cli spec move|level|new … --origin flow`;
  `flow.sh` exit 2/3/timeout → local write, exit 1 → `bump` fails. An agentink-service older
  than `agentink-cli` answers a route it lacks with a plain 404/405, which `agentink-cli` reports
  as exit 3 ("restart agentink-service"), so the flow writes locally (seen at INK-8's own
  close).

## Alternatives

- **Everything in the project event log** (AQ1 B): no exception to ADR 0001,
  but MBs per mission in a log that is fsynced, indexed and replayed, tool
  content in the log, and Q6 A impossible.
- **A PTY wrapper around the agent**: sees terminal bytes, not tool calls.
- **Claude `http` hooks**: agy has only `command` hooks; `http` hooks block.
- **agy without a timeline** (AQ3 B) or installed by hand (AQ3 C): no history
  for agy missions, or a step per project.
- **A spool when agentink-service is down** (AQ4 B): nothing lost across restarts, at the
  cost of reversing ADR 0005:89-91 without the evidence it asks for.
- **Hub copier writes the vault when agentink-service runs** (RQ1 A, AQ2 B/C): either a
  synchronous vault write in the hub and four amended INK-2 clauses, or silent
  drift of the Obsidian card.

## Consequences

- Easier: a mission's history survives the agent's transcript and a hub
  restart; deleting it removes one file; the event log stays small.
- Harder: a second store to back up; activity content is outside the replayable
  log; the hub now writes one file inside a project repo (`.agents/hooks.json`,
  `security.md` §2 amended); agy has no "awaiting permission" state; Claude
  sends no hook when the owner approves a tool, so `awaiting_permission`
  lasts until that tool's `PostToolUse` (or the next tool or prompt): a long
  approved command keeps the mission in the Inbox while it runs.
- Verify: masking per secret class; hook exit 0 within 1 s in every failure;
  no activity in `events.jsonl`, slog or the main SSE; the paid live rows for
  `claude` and `agy` (`just smoke-mission-activity`).
- Found at the gate: the live smoke's wait for `turn_end` greps compact JSON
  and never matches the indented `agentink-cli mission show --json`, so every live run
  waits its full 180 s (result still right); on macOS `just e2e` needs a
  physical `TMPDIR` (`/private/tmp/…`).
