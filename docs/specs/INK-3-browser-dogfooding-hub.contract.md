# INK-3 — Contract (Browser-first Hub, DuckDB Index, Specflow CLI & Rex Wake-up)

Temporary build contract for `docs/specs/INK-3-browser-dogfooding-hub.md` (deleted at spec close; durable rules move to ADR 0012 and tests).

## 1. JSON Schema Contracts (`contracts/`)

- **REQ-1.1 (`question.schema.json`):** `Question` MUST accept optional `spec_id` (`^[A-Z]{2,5}-[0-9]+$`), `plan_id` (`^[a-z0-9][a-z0-9-]{0,63}$`), `area` (`string`, 1–64 chars), and `tags` (array of up to 16 strings) while remaining 100% backward-compatible with all existing `INK-1` examples.
- **REQ-1.2 (`answer.schema.json`, ADR 0012):**
  - GIVEN an answer payload where `source` has `kind: "browser"` (`required: ["kind"]`), WHEN validated against `contracts/answer.schema.json` in Go or Python (`just contracts`), THEN `page_id`, `rev`, `source.device`, `source.artifact`, and `source.sha256` MUST NOT be required, while `question_id`, `question_rev`, `status`, `source`, `fields` (and `words` + `confirmed_at` when `status == "confirmed"`) MUST be required.
  - GIVEN an answer payload omitting `source.kind` OR setting `source.kind: "eink"`, WHEN validated, THEN `page_id`, `rev`, `source.device`, `source.artifact`, and `source.sha256` MUST remain required (zero regression on e-ink fixtures).
  - Negative fixtures (`contracts/examples/answer/invalid/browser-missing-words.json`, `eink-missing-page.json`) MUST fail validation in both Go and Python.
- **REQ-1.3 (`event.schema.json`):** Unchanged in `INK-3` (no `Plan*` event type is emitted yet; `spec/` and `question/` subjects already exist).

## 2. Answer Confirmation & Inbox Statuses (`POST /v1/questions/{id}/answer`, `GET /v1/inbox`)

- **REQ-2.1 (Idempotency & concurrency):**
  - GIVEN a question in status `confirmed`, `delivered`, or `withdrawn`, WHEN `POST /v1/questions/{id}/answer` is called, THEN `inkd` MUST return `409 Conflict` and MUST NOT append a second `AnswerConfirmed` event.
  - GIVEN two concurrent valid `POST /v1/questions/{id}/answer` requests for the same open question, WHEN handled by `confirmanswer`, THEN exactly one MUST succeed (`200`) and emit `AnswerConfirmed`, and the other MUST fail with `409 Conflict`.
- **REQ-2.2 (Stale revision):**
  - GIVEN a question at `rev == 2`, WHEN `POST /v1/questions/{id}/answer` arrives with `question_rev == 1`, THEN `inkd` MUST emit `AnswerRejected` and return `409 Conflict`.
- **REQ-2.3 (Critical approval & denial):**
  - GIVEN a question with `critical: true`, WHEN `POST /v1/questions/{id}/answer` omits a `stamp` field or supplies a non-boolean `stamp.value`, THEN `inkd` MUST return `400 Bad Request` and MUST NOT emit `AnswerConfirmed`.
  - GIVEN a question with `critical: true`, WHEN `POST /v1/questions/{id}/answer` supplies `fields.stamp = {kind: "stamp", value: true|false, confidence: 1, confirmed: true}`, THEN `inkd` MUST accept BOTH explicit approval (`true`) and explicit rejection (`false`), validate against `contracts/answer.schema.json`, and emit `AnswerConfirmed`.
- **REQ-2.4 (Inbox status filtering & `OpenQuestions`):**
  - `GET /v1/inbox` with no `status` query parameter preserves existing `INK-1` compatibility for `ink inbox`.
  - `GET /v1/inbox?status=pending` (used by the browser **Open** tab) MUST return only questions whose status is before `confirmed` (`asked|rendered|published|received|confirming`).
  - `GET /v1/inbox?status=answered` (used by the browser **Answered** tab, backed by `Questions` / DuckDB, NOT the pruned `Inbox.rows`) MUST return `confirmed` and `delivered` questions regardless of whether `rex` delivered them or not.
  - `GET /v1/inbox?status=all` returns all non-withdrawn questions.
  - `api.Status.OpenQuestions` counts questions awaiting an owner answer (status before `confirmed`), so answering a non-`rex` question decrements `OpenQuestions` immediately.

## 3. Disposable DuckDB Index (`internal/platform/duckindex/`)

- **REQ-3.1 (Files first, disposable index, `0600`):** `<data>/projects/<slug>/events.jsonl` plus registered repo files (`docs/specs/*.md`, `docs/plans/*.md`) MUST remain the sole durable sources of truth. `<data>/hub.duckdb` (file mode `0600`) is a disposable materialized index maintained exclusively by `inkd`.
- **REQ-3.2 (Startup reconcile, corruption recovery & rebuild equivalence):**
  - On every `inkd` startup, `duckindex` MUST open `<data>/hub.duckdb` (if opening fails due to corruption, log a warning, remove the corrupt file + `.wal`, and recreate cleanly), truncate/reconcile tables during startup replay + initial `syncworkspace` so there are zero duplicate `events` rows and zero ghost rows from deleted repo files.
  - Filtered/grouped query endpoints (`GET /v1/specs`, `GET /v1/plans`, `GET /v1/inbox` when filters are present) query `duckindex` first; on a DuckDB query error, `inkd` logs the error and falls back cleanly to the in-memory projections without returning 500 or aborting `eventlog` appends.
  - GIVEN a populated `inkd`, WHEN `inkd` stops, `<data>/hub.duckdb` is deleted, and `inkd` restarts, THEN direct SQL queries against `<data>/hub.duckdb` MUST verify exact row counts and contents matching `events.jsonl` + repo files, AND HTTP `GET` responses MUST match pre-restart output.
- **REQ-3.3 (Deterministic close & CLI binary isolation):**
  - `App.Close()` and every error path in `App.New()` MUST synchronously close `duckindex` so immediate restarts never hit DuckDB exclusive file locks.
  - `internal/arch/arch_test.go` MUST assert that `cmd/ink` and `internal/platform/{api,client,config}` NEVER import `internal/platform/duckindex` (keeping `bin/ink` free of `libduckdb` bloat).

## 4. `specflow` Workspace, CAS Writes, and Best-Effort Obsidian Backup

- **REQ-4.1 (Safe scanning):** `projects/domain` MUST validate `Project.SpecsDir` as a relative path strictly inside `Project.Path` (no `..`, no absolute path). `syncworkspace` MUST parse only markdown files containing `<!-- spec-card -->` (scanning `SpecsDir` and `SpecsDir/archive/`, ignoring `README.md`, `*.contract.md`, `*.architecture.md`) and base plans containing `<!-- spec-queue -->` under `docs/plans/`.
- **REQ-4.2 (Human-first vs agent context separation & on-demand freshness):**
  - `GET /v1/projects/{slug}/specs/{id}` MUST re-stat/refresh that spec file from disk before responding (so `spec_hash`, `step`, `status`, and `summary` reflect local agent edits immediately without requiring manual refresh) and MUST separate human-facing fields (`title`, `summary`, `step`, `status`, `column`, `tasks` checklist, `open_questions`) from collapsed `agent_context` (`path`, `spec_hash`, `frontmatter`, `raw_markdown`, `log_lines`, `project_type`, `project_tags`).
- **REQ-4.3 (CAS move & log with `flow.sh` compatibility):**
  - Column ↔ `(step, status)` transition table (matching `flow.sh:410-426`):
    - `Backlog` → keeps current `step` (or `analyst` if empty), sets `status: todo`
    - `Analyst` → `step: analyst`, `status: doing` (or explicit `blocked`)
    - `Researcher` → `step: researcher`, `status: doing` (or `blocked`)
    - `Architect` → `step: architect`, `status: doing` (or `blocked`)
    - `Developer` → `step: developer`, `status: doing` (or `blocked`)
    - `QA` → `step: qa`, `status: doing` (or `blocked`)
    - `Done` → `step: done`, `status: done` (file stays in place; moving to `archive/` remains a manual/close step)
  - `POST /v1/projects/{slug}/specs/{id}/move` MUST verify `spec_hash` against on-disk bytes (`409 Conflict` on drift), verify `filepath.EvalSymlinks` stays inside `Project.Path`, atomically rewrite frontmatter preserving `branch/<btag>` in `tags: [spec/<ID>, step/<step>, branch/<btag>, status/<status>]` and updating `updated: YYYY-MM-DD`, immediately update in-memory + DuckDB projections (preventing consecutive 409s), and emit `SpecChanged` with card metadata.
  - `POST /v1/projects/{slug}/specs/{id}/log` MUST reject messages containing `\n` or `\r` (`400`), MUST NOT mutate `step`/`status`/`tags`, MUST append `- YYYY-MM-DD HH:MM — <msg>` under `## Log` (ensuring a leading newline if missing and creating `## Log` at EOF if absent), atomically rename after `spec_hash` CAS + `EvalSymlinks` check, immediately update projections, and emit `SpecChanged`.
- **REQ-4.4 (Non-blocking, replay-safe, corruption-safe Obsidian CLI backup):**
  - Empty `config.Config.ObsidianBackup == ""` MUST mean **off** inside `app.New` (so zero-value test configs in `app_test.go` and `e2e/pipeline_test.go` NEVER touch the owner's live iCloud vault). `config.Resolve` defaults `ObsidianBackup` to `"on"` for CLI `inkd` unless `--obsidian-backup off` / `AGENTINK_OBSIDIAN_BACKUP=off` is set.
  - `obsidianbackup` MUST register via `bus.React` on `SpecChanged` (live events only, never replayed on restart), ignore `SpecChanged` envelopes lacking spec-card metadata (such as `e2e/stubs_test.go:130`), resolve `obsidian` binary from `--obsidian-bin`, `PATH`, or `/Applications/Obsidian.app/Contents/MacOS/obsidian`, and run work on a bounded background queue stopped/drained in `App.Close()` with a 10 s per-command timeout.
  - Every Obsidian read/write MUST mirror `flow.sh`'s corruption safeguards: strip stdout banners (`Loading updated app package|Your Obsidian installer is out of date`), refuse empty reads lacking section markers (`^## Backlog$`/`^## Done$` for `Boards/Pipeline.md`, `^(id|ticket): ` for `_index.md`), preserve all other repositories' board lines, verify read-back byte equality (retrying with offset shift on `U+FFFD` per `flow.sh:83-108`), resolve ticket folder from the spec's `vault:` field (falling back to `Tickets/<name>`), and never pass unescaped literal `\n`/`\t` pitfalls. Closed Obsidian logs a rate-limited warning and never blocks `inkd`.

## 5. Rex Session Wake-up (`internal/agents/deliveranswer/`)

- **REQ-5.1 (Bounded-context `AgentRef` projection & live-only reaction):**
  - `internal/agents/domain` MUST own a replay-rebuilt projection registered via `bus.Subscribe` on `QuestionAsked` mapping `question_id -> AgentRef` (without importing `internal/inbox/domain`, respecting `internal/arch/arch_test.go`).
  - `deliveranswer` MUST register via `bus.React` on `AnswerConfirmed` (live only — zero `rex` invocations on `bus.Replay`!).
  - Actual `rex` execution MUST run on a bounded async worker queue using a detached daemon context (NOT `r.Context()`), drained/stopped on `App.Close()`, with a single 10 s deadline covering both `rex send` and `rex send-key`, so `confirmanswer` HTTP responses and its mutex are never blocked.
- **REQ-5.2 (Exact `rex` invocation & safety guards):**
  - Validate `block`, `session`, `server`: reject leading `-` or control characters (`< 0x20` or `0x7f`) → emit `DeliveryFailed` without spawning `rex`.
  - If `block != ""` → `rex send --autostart=false [--server <server>] --block <block> -- <prompt>` then `rex send-key --autostart=false [--server <server>] --block <block> enter`.
  - Else if `session != ""` → `rex send --autostart=false [--server <server>] --session <session> -- <prompt>` then `rex send-key --autostart=false [--server <server>] --session <session> enter`.
  - Else (both empty) → emit `DeliveryFailed` without spawning `rex`.
  - **Answer-as-data guardrail (`security.md §3 #13`):** `<prompt>` MUST contain ONLY `question_id` and `ink answer <id> --json` (neutral framing) and MUST NEVER contain `words` or any field value from the owner's answer.
- **REQ-5.3 (Delivery events & opt-out):**
  - Success emits `AnswerDelivered` with `subject: "question/<question_id>"` and `causation_id` = `AnswerConfirmed` ID.
  - Missing `rex`, queue full, timeout, or non-zero exit emits `DeliveryFailed` with `subject: "question/<question_id>"` and never fails or rolls back `AnswerConfirmed`.
  - Empty `config.Config.RexBin == ""` inside `app.New` or `--rex-bin off` / `AGENTINK_REX=off` disables spawning `rex` (used in tests/e2e/G5).

## 6. Hardened Loopback HTTP, SSE Lifecycle & Compact Agent CLI

- **REQ-6.1 (Loopback TCP hardening):**
  - `--http-listen` defaults to `127.0.0.1:8090` (`"off"` disables). Non-loopback bind addresses (e.g. `0.0.0.0:8090`) MUST fail synchronously at startup with exit code 1 (no deadlock) unless `--http-allow-any` is explicitly passed.
  - TCP listener middleware MUST reject non-loopback `Host` headers (`403`), reject cross-origin non-GET requests via `Sec-Fetch-Site` / `Origin` (`403`), require `Content-Type: application/json` on non-GET mutations (`415`), and MUST NOT expose `/v1/devices*` over TCP (Unix socket only).
- **REQ-6.2 (SSE & `--wait` lifecycle):**
  - `httpapi.Serve` MUST wire `BaseContext` so cancelling `inkd`'s context terminates active `GET /v1/events` streams immediately (shutdown < 2 s, never a 10 s timeout).
  - `GET /v1/events` MUST clear per-request write deadlines via `http.NewResponseController(w).SetWriteDeadline(time.Time{})`.
  - `ink ask --wait <d>` and `ink answer <id> --wait <d>` MUST use a streaming client with `Timeout: 0` bounded strictly by `<d>`; on deadline expiry, `ink` MUST exit with code `4` (`exitPending`), NEVER code `3` (`ErrUnreachable`), and `ink ask --wait` MUST print the created `question_id` (or full `AskResponse` under `--json`) before exiting `4`.
- **REQ-6.3 (Token-efficient agent CLI):**
  - `ink ask` supports `--project`, `--spec-id`, `--plan-id`, `--area`, repeatable `--tag`, and `--wait <duration>`.
  - `ink spec ls|show|move|log` and `ink plan ls|next` resolve `{slug}` via explicit `--project`, else `ByCwd(cwd)`, else if a unique match exists across registered projects (failing with a clear ambiguity error listing matching slugs if multiple projects hold the same ID).
  - `ink spec ls` prints 1 concise line per spec.
  - `ink spec show <ID>` enforces a **hard 40-line cap** by default (status, summary, open tasks, open questions, deterministic `... (+N more; use --full)` truncation when longer; `--full` prints full spec).
  - `ink spec move <ID> <step> [--status ...] [--note "..."]` and `ink spec log <ID> "<msg>"` execute in one CLI call (refreshing + reading `spec_hash` via `GET /v1/projects/{slug}/specs/{id}` internally) and print 1 confirmation line.
  - `ink plan next <plan>` prints 1 concise line with the first unclosed entry in the plan queue.
