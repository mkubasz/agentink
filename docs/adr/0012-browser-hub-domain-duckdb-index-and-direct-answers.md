# 0012 — Browser-first hub domain, disposable DuckDB index, and direct answers

- **Status:** accepted (2026-12-15; verified by INK-3 gates G1–G5)
- **Date:** 2026-12-15
- **Spec:** [INK-3](../specs/archive/INK-3-browser-dogfooding-hub.md) · **Decision points:** D1–D6 (owner answers 2026-12-15)
- **Amends:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0005](0005-event-log-format-and-identifiers.md)

## Context

AgentInk Phases 1–3 (`git show fab797a:docs/specs/INK-1-agentink-foundation.md`, lines 29–41) already implement `inkd`, `ink`, Typst page rendering, WebDAV publishing, and Syncthing ingestion up to `InkReceived`, but cannot be dogfooded daily yet because the Python OCR worker, answer confirmation, and agent delivery do not exist.

Two constraints from the owner's workflow shape the browser-first dogfooding slice (`INK-3`):
- **Domain upgrades over flat Inbox and Obsidian `Manager` (`internal/inbox/domain/question.go:46-56, 122-125`, `Manager/Boards/Pipeline.md`):** Today's `Inbox` is a flat list per project with no parent context (Spec, Area, Plan), while the Obsidian `Manager` Kanban board mixes 124 cards across repositories in one flat markdown file tied to a running Obsidian desktop app, iCloud Drive, and verbose `flow.sh` calls (`.agents/skills/spec-flow/scripts/flow.sh:24-92`).
- **Direct browser answers & local queryability (`contracts/answer.schema.json:7-23`, `docs/adr/0005:40-44, 65-75`, `docs/architecture/security.md:7-13, 90-113`):** `answer.schema.json` currently requires e-ink-specific `page_id`, `rev`, and `source.{device,artifact,sha256}` fields, `agentink-service` serves JSON API only on a `0600` Unix socket (`cmd/agentink-service/main.go:82-95`), and `ADR 0005` left in-process Go DuckDB (`github.com/duckdb/duckdb-go/v2`, CGO) as a later ADR if the hub needed it.

## Decision

```mermaid
flowchart LR
  Repo["Repo files<br/>docs/plans/*.md & docs/specs/*.md"] -->|"syncworkspace"| Specflow["specflow + DuckDB index<br/>(<data>/hub.duckdb, disposable)"]
  Specflow -.->|"best-effort async backup"| Obs["Obsidian CLI (optional)"]
  Agent["Coding agent<br/>agentink-cli spec / agentink-cli plan / agentink-cli ask --wait"] -->|"Unix socket (0600)"| Hub["agentink-service (events.jsonl + Bus)"]
  Hub -->|"SSE GET /v1/events"| WebUI["Browser panel (127.0.0.1:8090)<br/>Inbox (Spec/Area/Plan) · Kanban · Plans"]
  WebUI -->|"POST /v1/projects/{s}/specs/{id}/move (CAS)"| Specflow
  WebUI -->|"POST /v1/questions/{id}/answer"| Confirm["confirmanswer (mutex)<br/>rev + critical stamp check"]
  Confirm -->|"AnswerConfirmed"| Hub
  Hub -->|"SSE wake-up"| AgentWait["agentink-cli ask/answer --wait (exit 0)"]
  Hub -->|"AnswerConfirmed (rex)"| Rex["deliveranswer -> rex send<br/>(question_id + agentink-cli answer only)"]
```

1. **Upgraded domain (`Plans` + `Specs`/Kanban + parented `Inbox` + `Project` metadata):**
   - `projects` adds optional `type` and `tags` (preparing `INK-4`'s `rex` launcher with type/tag-driven skill injection) and enforces relative in-repo `SpecsDir` containment.
   - `specflow` indexes registered repositories' `docs/specs/` (files carrying `<!-- spec-card -->`, including `archive/`) into 7-column Kanban cards (`Backlog`=`status: todo`, `Analyst`, `Researcher`, `Architect`, `Developer`, `QA`, `Done`) separating human-facing summary/checklist from collapsed `agent_context`, and indexes `docs/plans/` (`<!-- spec-queue -->`) into `PlanView` queues. Card moves and log appends (`movespec`, `logspec`) verify `spec_hash` CAS and `EvalSymlinks` containment, rewrite repo files atomically preserving `flow.sh` conventions (`updated`, `tags` with `branch/<btag>`), and emit `SpecChanged`.
   - `contracts/question.schema.json` adds optional `spec_id`, `plan_id`, `area`, and `tags` (with `spec_id` inferred from `spec.path` and `plan_id` resolved at query time from `specflow`), enabling Inbox partitioning per Spec, Area, Plan, or Project without breaking ad-hoc questions or `INK-1` tests.
2. **Disposable DuckDB materialized index inside `agentink-service` (`internal/platform/duckindex/`):**
   - Adds `github.com/duckdb/duckdb-go/v2` (`CGO_ENABLED=1`) as a single-writer, disposable index (`<data>/hub.duckdb`, mode `0600`) inside `agentink-service` holding `projects`, `plans`, `plan_items`, `specs`, `questions`, and `events`.
   - Files (`events.jsonl` + repo `docs/specs/*.md` and `docs/plans/*.md`) remain the sole durable sources of truth (preserving ADR 0001 / ADR 0005 "files first, disposable index"). `agentink-service` cleanly reconciles/rebuilds `hub.duckdb` on startup (and auto-recreates on corruption), falls back to in-memory projections on query error, and closes DuckDB synchronously in `App.Close()`.
   - `internal/arch/arch_test.go` forbids `cmd/agentink-cli` and `internal/platform/{api,client,config}` from importing `internal/platform/duckindex` so the `agentink-cli` CLI binary stays lean and free of `libduckdb`.
3. **Additive browser answer contract (`contracts/answer.schema.json`):**
   - Uses JSON Schema 2020-12 `if/then/else`: when `source` has `required: ["kind"]` and `kind == "browser"`, `page_id`, `rev`, `source.device`, `source.artifact`, and `source.sha256` are omitted; otherwise (omitted `kind` or `"eink"`), the existing e-ink contract remains unchanged. Both Go and Python contract suites (`just contracts`) validate positive and negative fixtures.
   - `confirmanswer` serializes check-and-publish under a mutex, rejects already `confirmed`/`delivered`/`withdrawn` questions (`409`), rejects stale `question_rev` by emitting `AnswerRejected` (`409`), and for `critical: true` requires an explicit boolean `stamp` (`true` approve or `false` deny, `400` otherwise).
4. **Hardened loopback HTTP listener & embedded zero-build web panel (`internal/web/`):**
   - `agentink-service` serves a zero-build Go `embed.FS` web panel („Leśny zielnik”, `DESIGN.md`, light `#f8f3e6` default with Dark/Light toggle, pure-DOM Markdown prose without `innerHTML`, sharing `internal/pages/domain/fonts.FS` via `internal/app`) on `127.0.0.1:8090` by default (`--http-listen off` disables; non-loopback refused synchronously unless `--http-allow-any`). Also exposes additive `POST /v1/workspace/refresh` behind the panel Refresh button to force an immediate repo rescan.
   - Because loopback TCP does not share a `0600` Unix socket's trust boundary, the TCP listener enforces strict loopback `Host` validation (DNS rebinding protection), cross-origin checks (`Sec-Fetch-Site`/`Origin`), `Content-Type: application/json` on mutations, and excludes `/v1/devices*` (Unix socket only).
5. **Non-blocking Obsidian CLI backup, compact agent CLI, and `rex` wake-up:**
   - `internal/specflow/obsidianbackup/` reacts asynchronously to live `SpecChanged` (`bus.React`, disabled by default on zero-value test configs, 10 s timeout, `flow.sh` banner/marker/read-back safeguards) so Obsidian serves as an optional best-effort backup without ever blocking `agentink-service`.
   - `agentink-cli` adds token-efficient agent commands (`agentink-cli spec ls|show|move|log` with a hard 40-line default cap on `show`, `agentink-cli plan ls|next`, `agentink-cli ask/answer --wait` over SSE with `Timeout: 0` streaming client).
   - `internal/agents/domain` rebuilds `question_id -> AgentRef` on `QuestionAsked` replay; `internal/agents/deliveranswer/` reacts asynchronously to live `AnswerConfirmed` (`bus.React`) to wake `rex` panes (`rex send --autostart=false [--block|--session] -- <prompt>` + `rex send-key ... enter`), carrying ONLY `question_id` and `agentink-cli answer <id> --json` (never owner answer words, `security.md §3 #13`).

## Alternatives

- **Inbox-only in `INK-3`, deferring `Plans`/`Specs`/Kanban and `rex` wake-up to `INK-4`:** Faster first click (~5 tasks), but leaves daily spec tracking in Obsidian's flat board and requires manual terminal nudges for async Rex sessions. Rejected by owner (D1, D5).
- **`agentink-service` JSONL-only for `Specs`/`Plans` (no repo markdown indexing) or live two-way Obsidian vault sync:** JSONL-only starts empty and drifts from Git `docs/specs/`; live Obsidian sync inherits Obsidian CLI/iCloud fragility. Rejected by owner (D2).
- **Synthetic `page_id` and zero `sha256` for browser answers:** Avoids editing `answer.schema.json`, but pollutes append-only `events.jsonl` with fabricated page identifiers and file hashes. Rejected for data integrity.
- **Separate Node/Vite/React frontend or Tailscale exposure in `INK-3`:** Violates ADR 0011's Go+Python standalone boundary or adds browser authentication/session complexity before local dogfooding. Deferred (external clients can still consume `/v1/*` later).

## Consequences

- `agentink-service` requires `CGO_ENABLED=1` and a C toolchain (`clang`/`gcc`) to build `github.com/duckdb/duckdb-go/v2`; `bin/agentink-cli` remains lightweight and isolated from `duckindex` via `internal/arch`.
- Moving a Kanban card or logging via `agentink-service` modifies tracked `docs/specs/*.md` files in the registered repository's working tree (guarded by `spec_hash` CAS and `EvalSymlinks`).
- Existing `INK-1` e-ink slices (`renderpage`, `publishpage`, `ingestink`, `just e2e`) and `just decision-pack` remain untouched; PDF/OCR/readers plug cleanly into `AnswerConfirmed` in `INK-5`.
- Loopback TCP weakens multi-user OS isolation relative to `0600` Unix sockets (`docs/architecture/security.md` #20); mitigated for single-user Mac workstations by Host/CSRF/JSON middleware, Unix-only `/v1/devices*`, and `--http-listen off`.
