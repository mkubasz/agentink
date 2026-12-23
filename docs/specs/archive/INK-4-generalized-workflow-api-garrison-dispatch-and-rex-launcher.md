---
id: INK-4
title: Generalized workflow API, Garrison dispatch and Rex launcher
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-4-generalized-workflow-api-garrison-dispatch-and-rex-launcher
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-4, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-4 — Generalized workflow API, Garrison dispatch and Rex launcher

## Summary
AgentInk previously locked every project to hardcoded 7-column `spec-flow`, left Garrison clipboard-only without live Rex dispatch or agent visibility, ignored `Project.type`/`tags` for skill/doc context, and forced one-by-one modal confirmation and wake-ups on multi-question Clarify rounds.
`INK-4` (`docs/plans/dogfooding-hub.md` #2, accepting `ADR 0013` amending `ADR 0012`) turns `agentink-service`, `agentink-cli`, and the browser panel into a general multi-project orchestration hub: declarative per-project `.agentink/workflow.json` boards with enforced transition/guard rules, opt-in live Rex mission dispatch via runtime-neutral `AgentRuntime` & allowlisted CLI profiles (`agy` default) with tracked lifecycle, safe Focus/Stop and live Village avatars, rule-based skill/doc preamble injection with Garrison preview, and multi-question Clarify round navigation with atomic batch confirmation and single per-`AgentRef` wake-up delivery.
Existing `spec-flow` projects, `INK-1` e-ink pipelines, Obsidian cards, answer-as-data (`security.md §3 #13`), critical stamps (`#14`), stale-`rev` rejection (`#16`), and loopback/replay invariants remain intact.

## Shipped
- `02bc686` feat(ink4): generalized workflows, runtime-neutral Rex mission dispatch and batched rounds
- `24f08f5` refactor(reliability): adopt Go config validation, structured logging, healthz probes and managed lifecycle
- `407bc08` refactor(agents): extract pure mission decider, add trace/budget seams and durable workflow RFC
- `aeedaee` fix(agents): use short process method for Rex block.method and tighten isRexNotFound
- Local workspace on `main` (not pushed to remote; owner pushes when ready) · `just gate`, `just race`, `just contracts`, `just e2e`, live Chromium (`G8`–`G9`), and live macOS Rex Server `1.0.1` + `agy` (`G10`) all GREEN on `aeedaee`.

| Behaviour | Where | Command | Result |
|---|---|---|---|
| G1. Full Go + Python unit tests, linters (`golangci-lint`, `ruff`, `mypy`), `arch_test.go` (`bin/agentink-cli` DuckDB isolation + bounded contexts), `web_test.go` (CSP, CSSOM, 43 pinned `index.html` fragments, `< 2 MB` assets), and `just provenance` pass | Local workspace (`just gate`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just gate` | ✅ `aeedaee`: 34 Go pkgs ok, 43 pytest passed, `golangci-lint` 0 issues (`./...` & `e2e`), `ruff` & `mypy` clean, `provenance: clean` (+ `just race` 0 races) |
| G2. Dual-language JSON Schema contract validation passes for `workflow`, `profiles`, `skills`, updated `question` (`round_id`, relaxed explicit `spec_id`), `answer` (`delivery_mode`, `batch_id`, `round_id`), and `event` (`AnswerBatchConfirmed`, `Mission*`) positive & negative fixtures | Local workspace (`just contracts`) | `TMPDIR=/private/tmp just contracts` | ✅ `407bc08`: `contracts` ok (0.07s), Python `test_contracts.py` 42 passed (0.09s) |
| G3. Custom 4-stage workflow accepts allowed moves and rejects disallowed transitions (`400`), missing required note (`400`), open critical question (`409`, incl. `RESEARCH-1`), and malformed workflow moves (`409` isolated per repo); `spec-flow` works zero-config; `obsidianbackup` uses `SpecChangedData` `WorkflowID`/`Terminal` and never drops cards on custom columns; `api.PlanItem.Terminal` drives plan completion | Local workspace (`internal/specflow`, `internal/inbox/domain`, `internal/app`) | `TMPDIR=/private/tmp go test -v ./internal/specflow/... ./internal/inbox/domain/ ./internal/app/ -run '^Test(Workflow\|MoveSpec\|ObsidianBackup\|DeriveSpecID\|App_CustomWorkflow)' -count=1` | ✅ `407bc08`: 11/11 named tests PASS (`TestWorkflow_*` 3, `TestMoveSpec_*` 2, `TestObsidianBackup_*` 4, `TestDeriveSpecID_*`, `TestApp_CustomWorkflowGuardedMoveAndMalformedIsolation`) |
| G4. Runtime-neutral `AgentRuntime` seam + `RexRuntime` (`command[]`, `idempotency_key`, `--autostart=false`, `--prompt-interactive=<prompt>`, never `--dangerously-skip-permissions`), allowlisted CLI profiles (`agy` default + custom config; unknown refused), skill/doc resolver (<=16, symlink-contained, warnings), opt-in `--enable-agent-launch` (default OFF, env var preserved via `fs.Visit`), TCP refusal on `--http-allow-any` / non-loopback peer IP (incl. `/missions/preview` when `HTTPAllowAny`), and dedup + `max_active_missions` cap pass | Local workspace (`internal/agents`, `config`, `httpapi`, `cmd/agentink-service`) | `TMPDIR=/private/tmp go test -v ./internal/agents/domain/ ./internal/agents/dispatchmission/ ./internal/platform/config/ ./internal/platform/httpapi/ ./cmd/agentink-service/ -run '^Test(Missions\|Profiles\|Skills\|RexRuntime\|DispatchMission\|Resolve\|Config\|LocalLaunchGuard\|Main_LaunchFlags)' -count=1` | ✅ `aeedaee`: 16/16 named tests + subtests PASS (incl. `TestRexRuntime_InspectErrorClassification` 7 subtests & `TestRexRuntime_StopErrorClassification` 3 subtests) |
| G5. Mission lifecycle (`queued→launching→running→finished\|failed\|stopped`) persists to `events.jsonl` and rebuilds after deleting `hub.duckdb`; `GET /v1/missions` defaults to limit 50; `watchmissions` runs 0 Rex calls when idle, tolerates transient poll failures, reconciles orphans post-`replay()`, and respects sticky terminal states; `Focus`/`Stop` target only mission-owned `block_id` (graceful hint when Remote Control off; never kills shared session) | Local workspace (`watchmissions`, `duckindex`, `app`) | `TMPDIR=/private/tmp go test -v ./internal/agents/watchmissions/ ./internal/platform/duckindex/ ./internal/app/ -run '^Test(WatchMissions\|DuckIndex_Missions\|App_Mission)' -count=1` | ✅ `aeedaee`: 5/5 named tests PASS (`WatchMissions` 3, `DuckIndex_MissionsTableLifecycleAndRebuild`, `App_MissionLifecycleRestartReconcileAndHTTPAllowAnyRefusal`) |
| G6. Atomic round confirm enforces 400/404/409 precedence (`400` empty/`>50`/malformed ULID/duplicate ID/mixed-project/missing critical stamp, `404` unknown ID, `409` + `AnswerRejected` stale `rev`, 0 partial commits), emits `AnswerBatchConfirmed` sending 1 `rex` wake-up per distinct `AgentRef` (skipping non-`rex`) with IDs & `agentink-cli` commands only (0 answer words/notes) + per-question `AnswerDelivered`, replay never re-launches/re-wakes, and both `agentink-cli --json answer <id>` and `agentink-cli answer <id> --json` (plus `status --json` & `-- --json`) exit 0 | Local workspace (`inbox`, `deliveranswer`, `cmd/agentink-cli`, `app`) | `TMPDIR=/private/tmp go test -v ./internal/inbox/... ./internal/agents/deliveranswer/ ./cmd/agentink-cli/ ./internal/app/ -run '^Test(ConfirmBatch\|DeliverAnswer_Round\|CLI_JSONInterspersed\|CLI_Mission\|App_Round)' -count=1` | ✅ `407bc08`: 6/6 named tests PASS (`ConfirmBatch` 2, `DeliverAnswer_RoundGroupsByAgentRefSkipsNonRexAndHidesOwnerWords`, `CLI_JSONInterspersed`, `CLI_Mission`, `App_RoundBatchConfirmTriggersSingleWakeUpAndNeverLeaksWords`) |
| G7. Existing `TestE2E_AskToDelivery` (e-ink), `TestE2E_BrowserLoop` (`INK-3`), and new `TestE2E_INK4_Orchestration` (fake `rex api call` stub end-to-end across workflows, launch, dedup, Focus/Stop, DuckDB rebuild, and batched round wake-up) pass | Local workspace (`just e2e`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just e2e` | ✅ `aeedaee`: `TestE2E_AskToDelivery` (0.63s), `TestE2E_BrowserLoop` (0.90s), `TestE2E_INK4_Orchestration` (1.15s) PASS |
| G8. Live browser panel (`agentink-service --render off --webdav-listen off --obsidian-backup off --rex-bin <fake-rex> --enable-agent-launch`) serving one `spec-flow` project + one custom 4-stage `bug-ops` project + one active fake-Rex mission renders dynamic 4-column Quest Board (and grouped bands under `All projects`), dynamic `#s-move-status` options & guard error banner, custom-stage Village building metrics, and live mission agent avatars updating via SSE with 0 console/page errors | Live browser (`agent-browser` on `http://127.0.0.1:8090`, temp `agentink-service` + fake Rex) | Scripted `agent-browser` + `agentink-cli` run verifying dynamic columns, guard error banner, Village stage metrics & live SSE avatar, saving redacted transcript to `.data/qa/INK-4/g8-browser-board-village.txt` | ✅ `407bc08`: 2 grouped bands (`spec-flow`+`bug-ops`), 4 dynamic columns, dynamic `#s-move-status` (`done` on `verified`), 409 critical guard banner, Village metrics + live SSE `is-running` avatar (`agy:RESEARCH-1`), `/healthz/live` & `/ready` ok, 0 console/page errors (`.data/qa/INK-4/g8-browser-board-village.txt`) |
| G9. Live browser panel verifies Garrison pre-launch skill/doc preview (with missing-path warning), read-first pointer preamble in BOTH live Launch (`--enable-agent-launch` ON) AND Copy Command / Copy Brief fallback (re-checked with `--enable-agent-launch` OFF), mission Focus/Stop controls, and `#question-dialog` `Next`/`Prev` across a 3-question `round_id` round with draft persistence, dirty backdrop guard, Round Summary, critical stamp enforcement, and single-click batch submit | Live browser (`agent-browser` on `http://127.0.0.1:8090`, temp `agentink-service` + fake Rex) | Scripted `agent-browser` + `agentink-cli` run (launch ON + launch OFF checks), saving redacted transcript to `.data/qa/INK-4/g9-browser-garrison-rounds.txt` | ✅ `407bc08`: Garrison ON+OFF preview (`CLAUDE.md` + `docs/MISSING-QA-DOC.md` warn), preamble in Launch + Copy Cmd/Brief, Focus/Stop (`session.focus_block`+`block.close`), 3-Q round `Next`/`Prev`, `sessionStorage` draft restore, dirty `closedby=closerequest` warning, Round Summary critical stamp guard + atomic batch (`open=0`, 1 grouped Rex wake-up, 0 leaked words), 0 console/page errors (`.data/qa/INK-4/g9-browser-garrison-rounds.txt`) |
| G10. Real macOS Rex Server smoke: free rehearsal (`just smoke-rex-rehearsal` with harmless probe verifying live `rex api call`, `last_exit`, `Focus`, `block.close`) followed by owner-approved real `agy` launch (`just smoke-rex-agy`) | Local macOS with real Rex & `agy` — **owner-started** (free rehearsal first; live `agy` spends model quota) | `just smoke-rex-rehearsal` (free), then `just smoke-rex-agy` (owner-approved), transcript saved to `.data/qa/INK-4/g10-live-rex.txt` | ✅ `aeedaee`: free `just smoke-rex-rehearsal` PASS (`01M9XT25861CRKGCBTY44451EG` launch/focus/stop + natural-exit `01M9XT25JT84BEHPZ5F948WCHD` → `status: "finished", exit_code: 0` + clean `block.close`); owner-approved `just smoke-rex-agy` PASS (`01M9XT33NCN4KPRH8SBK0QE0W8`, `profile: agy`, `model: gemini-3-pro`, `effort: high`, stayed `running` past 3s `watchmissions` poll, clean `focus` & `stop`, `rex block ls` → `No blocks.`, `.data/qa/INK-4/g10-live-rex.txt`) |

## Decisions
- D1 Custom workflows & transition rules → declarative `.agentink/workflow.json` with enforced guards, no browser editor · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D2 Live Rex launch trust boundary → opt-in `--enable-agent-launch` + loopback-only `LocalLaunchGuard`, clipboard fallback preserved · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D3 Agent launcher profiles → operator-allowlisted `profiles.json` with `agy` built-in default · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D4 Mission lifecycle & visibility → tracked `Mission*` events + safe Focus/Stop + live Village avatars · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D5 Skill & doc injection → operator `skills.json` rule catalog + read-first pointer preamble + Garrison preview · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D6 Clarify round UX & delivery → multi-question `Next`/`Prev`, Round Summary & atomic single-per-`AgentRef` wake-up · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D7 Config format → strict JSON validated by shared `contracts/*.schema.json` (zero new Go deps) · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D8 Rex v1 transport → `rex api call` behind runtime-neutral `AgentRuntime` + active-only 3 s polling · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D9 Custom `spec_id` format → split relaxed explicit `spec_id` validation from widened `<prefix>-<number>` filename/queue extraction · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)
- D10 Partial batch conflict → atomic all-or-nothing pre-validation under `h.mu` before emitting `AnswerConfirmed` · [ADR 0013](../../adr/0013-generalized-workflows-agent-runtime-and-batched-rounds.md)

## Open
- Python LightOCR worker, PDF recognition loop, and Supernote/Boox reader sync → `docs/plans/dogfooding-hub.md` #3 (`INK-5`)
- Durable event-sourced workflow outbox & native Go `APIRuntime` with MCP tools, `RunBudget`/guardrails & `RunTrace` → `docs/plans/dogfooding-hub.md` #4 (`INK-7`)

Working notes: `git show 0e1af42:docs/specs/INK-4-generalized-workflow-api-garrison-dispatch-and-rex-launcher.md` · vault `Tickets/INK-4-generalized-workflow-api-garrison-dispatch-and-rex-launcher/`

## Log
- 2026-12-15 17:35 — spec opened on `main`
- 2026-12-15 17:36 — level high — spec: tripwires #1 (new/changed workflow & dispatch API), #5 (long-lived Rex/Garrison agent dispatch lifecycle), #6 (>2 areas across specflow/agents/httpapi/cli/web), #8 (amends ADR 0012)
- 2026-12-15 17:36 — analyst started
- 2026-12-15 17:48 — 5 questions waiting on the user (Q1-Q5; Pass 1 hard critic settled: 10 blocks, 6 should, 1 note)
- 2026-12-15 18:56 — answered (Q1-Q5=A, Q6=B + batched round-answer delivery)
- 2026-12-15 19:01 — analyst done: locked INK-4 scope (Q1-Q5=A, Q6=B + batched round-answer delivery)
- 2026-12-15 19:05 — researcher started
- 2026-12-15 19:22 — researcher done: verified Rex CLI mechanics, ADR/security constraints and codebase touchpoints (Pass 1 critic settled)
- 2026-12-15 19:30 — architect started
- 2026-12-15 19:47 — 5 questions waiting on the user (Q1-Q5; Pass 1 hard critic settled: 7 blocks, 5 should, 3 note)
- 2026-12-15 19:56 — answered (Q1-Q5=A)
- 2026-12-15 20:06 — architect done: locked Q1-Q5=A, proposed ADR 0013, wrote contract & 10-task plan (G1-G10)
- 2026-12-15 20:35 — build started
- 2026-12-15 21:34 — developer done: 02bc686 feat(ink4): generalized workflows, runtime-neutral Rex mission dispatch and batched rounds
- 2026-12-15 22:02 — gate started
- 2026-12-15 22:19 — gate red: G10
- 2026-12-15 22:32 — developer done: aeedaee fix(agents): use short process method for Rex block.method and tighten isRexNotFound
- 2026-12-15 22:33 — level medium — owner: high is too much
- 2026-12-15 22:36 — qa done: gate green
- 2026-12-15 22:38 — closed
