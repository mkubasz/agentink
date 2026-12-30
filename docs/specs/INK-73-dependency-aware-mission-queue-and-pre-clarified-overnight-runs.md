---
id: INK-73
title: Dependency-aware mission queue and pre-clarified overnight runs
step: developer
status: doing
mode: subagents
level: high
branch: main
repo: agentink
vault: Tickets/INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs
created: 2026-12-30
updated: 2026-12-30
tags: [spec/INK-73, step/developer, branch/main, status/doing]
---
<!-- spec-card -->

# INK-73 — Dependency-aware mission queue and pre-clarified overnight runs

## Summary
Add dependency-aware mission queueing (`depends_on`), two-stage read-only pre-clarification (passing `question_id`/`agentink-cli answer` refs per Guardrail #13), explicit unattended completion (`exit 0` / `finish`), clean worktree chaining without auto-merge, optional `not_before` scheduling with Quest Board spec-card overlays, and declarative `spec-flow` workflow migration into `.agentink/` (`workflow.json` + `spec-flow.yaml` + safe `spec sync`, keeping `docs/specs/*.md` and `flow.sh` in place).

## Decisions
- **D1** (2026-12-30) — Scope `INK-73` to queue/pre-clarify + `.agentink` workflow migration (`D7`); keep `INK-29`, Zen mobile CSS, and task-closing UX separate.
- **D2** (2026-12-30) — Two-stage read-only pre-clarification posting Inbox questions without locking A's folder; execution receives `question_id` + `agentink-cli answer <id> --json` refs only (Guardrail #13).
- **D3** (2026-12-30) — Explicit unattended upstream completion (`exit 0` mode or `agentink-cli mission finish` freeing folder/slot); failure/stop/unconfirmed halts C.
- **D4** (2026-12-30) — Branch C's worktree from clean final commit of `agentink/<A>` (`EndDirty == 0`, no auto-merge, max 1 unmerged worktree parent).
- **D5** (2026-12-30) — Start immediately after A + optional per-mission `not_before` (local date+time/`HH:MM`, stored in UTC; also standalone, editable while waiting).
- **D6** (2026-12-30) — Keep per-mission `skip_permissions` explicit opt-in (default OFF) with unattended-queue warning.
- **D7** (2026-12-30) — Include declarative `spec-flow` workflow migration into `.agentink/` inside `INK-73`, keeping `docs/specs/*.md` in place.
- **D8** (2026-12-30) — Extend Quest Board `docs/specs/*.md` spec cards with linked-mission overlay; standalone missions stay in Missions.
- **D9** (2026-12-30) — Migrate declarative layer (`.agentink/workflow.json` + `.agentink/spec-flow.yaml` + safe `spec sync`); keep `flow.sh` and `references/*` in `.agents/skills/spec-flow/`.
- **D10** (2026-12-30) — Pure linked-mission overlay on Quest Board (frontmatter `status:` unchanged; 0-mission Backlog Schedule launches a linked mission).
- **D11** (2026-12-30) — Executed minimal 3-CLI live probe (`agy`, `claude`, `pi`) before Architect (`agy --print=` auto-denies `"command"` and exits `0`; `claude -p --permission-mode plan` exits `0`; `pi` OAuth expired).
- **D12** (2026-12-30, Architect Q1 A) — Headless read-only CLI emits strict JSON on stdout; hub validates (catching `agy: no output produced` despite `exit 0`) and posts via `askquestion` (`agent: none`).
- **D13** (2026-12-30, Architect Q2 A) — Interactive Rex + `agentink-cli mission finish` default; opt-in `auto_exit` (`-p`) allowed only with `skip_permissions: true` (on `agy`/`claude`) or `pi`.
- **D14** (2026-12-30, Architect Q3 A) — Keep dependent C in `queued` (`dependency_blocked`, holds no folder/slot) when upstream A fails/stops/unconfirmed/dirty.
- **D15** (2026-12-30, Architect Q4 A) — Local Review Accept & Close (`m.Host == ""`) calls `Finish` (`MissionFinished`); remote (`m.Host != ""`) and manual Stop keep `Stop`.
- **D16** (2026-12-30, Architect Q5 A) — Backend `mission.ComputeOverlay` + `specbridge.Missions` enriches `GET /v1/specs` & detail (`Prepared bool` + `State`) with debounced `refreshSpecs()` on SSE.
- **D17** (2026-12-30, Architect Q6 A) — Dedicated `agentink-cli spec migrate [--dir .] [--dry-run]` + additive `session_instructions` & `model_matrix` in `.agentink/spec-flow.yaml`.
- **D18** (2026-12-30, Architect Q7 A) — Approved 8-task plan, `ADR 0077`, and 11 gate rows (`G1`–`G11`).
- **D19** (2026-12-30, Architect Q8 A) — Two parallel builder subagents on 100% disjoint files (Builder 1: Tasks 1–5; Builder 2: Tasks 6–7) + Coordinator integration (Task 8).

## Plan
**Delivers:** none in `docs/plans/dogfooding-hub.md` (extends `INK-27` / `ADR 0033` and `INK-4` / `ADR 0013`) · **Built by:** orchestrator over 2 parallel builders (Builder 1: Tasks 1–5; Builder 2: Tasks 6–7; Coordinator: Task 8) · **Extra file:** [architecture](INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs.architecture.md) · **ADR:** [ADR 0077](../adr/0077-dependency-aware-mission-queue-pre-clarify-and-declarative-spec-flow.md) proposed
**Mechanism:** All durable state (`depends_on`, `not_before`, `pre_clarify`, `auto_exit`, `prep_state`, `prep_round_id`, `prep_question_ids`) lives in `events.jsonl` and rebuilds on replay; `dispatchmission.Handler` owns one managed `dispatchLoop` goroutine with an injectable `not_before` timer (zero goroutines per waiting mission, `ADR 0053`), subscribes via `bus.React` to mission, prep, and answer events, and `App.Close()` drains both `preclarify.Runner` and `dispatchLoop` cleanly.

- [x] 1. Core dependency queue (`depends_on`, `not_before` timer & boundary rules), self-kill-safe `mission finish` (`context.WithoutCancel`), local Review Accept (`Finish`), `cleanworktree` `KeptForDependent` (`queued`/`launching`), clean `agentink/<A>` worktree chaining, CLI flags & e2e core chain — D1, D3, D4, D5, D14, D15 · proved by `just test-one ./internal/agents/domain/mission TestDecideQueue_DependenciesAndNoHeadOfLineStarvation`, `just test-one ./internal/agents/dispatchmission TestDispatch_DependencyChainWorktreeAndNotBefore`, `just test-one ./internal/agents/cleanworktree TestRemove_KeptForQueuedDependent`, `just test-one ./internal/agents/reviewchanges TestFinish_AcceptCallsMissionFinish`, `just test-one ./internal/app TestFinishMission_LocalLaunchGuardRefusesRemote`, `go test ./e2e/ -count=1 -tags e2e -v -run '^TestE2E_INK73_QueueChain$'`
- [x] 2. Unattended `auto_exit` profile flags (`skip_permissions` guard on `agy`/`claude`), `MissionProtocolPreamble` finish guidance, and `contracts/profiles.schema.json` — D3, D6, D13 · proved by `just test-one ./internal/agents/domain/profiles TestBuildCommandWithOptions_AutoExitAndPrepArgs`, `just contracts`
- [x] 3. Two-stage read-only pre-clarification runner (`internal/agents/preclarify`, strict JSON stdout translated & pre-validated against `contracts/question.schema.json`, `AGENTINK_HOOK_DISABLE=1`, no `REX_*`, no `EnsureAgyHooks`, `RetryPrep` round withdrawal), `internal/app/prepbridge` seam, standalone `missions-global` support in `askquestion`, deterministic restart recovery, and Guardrail #13 dispatch refs within `MaxPromptBytes` — D2, D11, D12 · proved by `just test-one ./internal/agents/preclarify TestRunner_IsolationStrictJSONAndAgyNoOutputFails`, `just test-one ./internal/agents/dispatchmission TestPreClarify_Guardrail13RefsAndPromptBudget`, `just test-one ./internal/agents/dispatchmission TestRestore_DependenciesNotBeforeAndPrepSurviveRestart`
- [x] 4. Quest Board backend overlay (`mission.ComputeOverlay` + `specbridge.Missions` on `GET /v1/specs` & detail, `Prepared bool` + `State`), `contracts/event.schema.json` (`MissionPrep*`, `WorkflowUpdated`, `workflow/` subject regex), SSE registration, and route/SSE goldens — D8, D10, D16 · proved by `just test-one ./internal/app/specbridge TestMissions_OverlayPriorityAndActiveLimitIndependence`, `just test-one ./internal/app TestRoutes_Golden`, `just test-one ./internal/app TestRoutesScope_Golden`, `just test-one ./desktop/ui TestSSETypes_Golden`, `just contracts`
- [x] 5. Panel UI: `#mission-dialog` (`spec_id`, `depends_on`, `not_before` local→UTC rollover preview, `pre_clarify`, `auto_exit`, default-OFF `skip_permissions`), Missions queue/finish/reschedule/retry controls, Quest Board spec-card/list/Peek overlay + 0-mission Backlog Schedule, and debounced `refreshSpecs()` on SSE — D2, D5, D6, D8, D10, D13, D14, D16 · proved by `node --test desktop/ui/tests/mission-queue-schedule.test.mjs desktop/ui/tests/kanban-overlay.test.mjs desktop/ui/tests/mission-waiting.test.mjs desktop/ui/tests/mission-worktree.test.mjs desktop/ui/tests/plans-kanban.test.mjs desktop/ui/tests/mission-launch.test.mjs`
- [x] 6. Declarative `.agentink/` `spec-flow` engine fixes: strict YAML + nested `model_matrix` + `session_instructions`, non-destructive `overlay.go` preserving `## Session` & idempotent `SKILL.md` banner, `skills_embed.go` self-sync guard, fail-loud `spec_sync.go`/`installer.go`, and Workflow Studio preservation — D7, D9, D17 · proved by `just test-one ./internal/specflow/domain/workflowkit TestParseWorkflowContentYAML_StrictAndSessionFields`, `just test-one ./internal/specflow/syncskills TestSync_PreservesSessionIdempotentAndSelfSyncGuard`, `just test-one ./internal/cli TestSpecSync_FailsLoudOnMalformedWorkflow`, `node --test desktop/ui/tests/workflow-editor.test.mjs`
- [x] 7. `agentink-cli spec migrate [--dir .] [--dry-run]` and migrating `agentink`'s own `.agentink/workflow.json` + `.agentink/spec-flow.yaml` (keeping `docs/specs/*.md` and `flow.sh`/`references/*` intact) — D7, D9, D17 · proved by `just test-one ./internal/specflow/domain/workflowkit TestMigrateProjectSpecFlow_RoundTripAndIdempotentSync`, `just test-one ./internal/cli TestSpecMigrate_CLI`, `just flow-test`
- [x] 8. Coordinator integration (`types.golden.json`, `internal/arch/size_test.go`, `spec ls` overlay badge), English architecture notes, diagram merge (`just diagrams-merge`), and live Rex/paid smoke recipes — D18, D19 · proved by `just test-one ./internal/platform/api TestTypes_Golden`, `just test-one ./internal/arch TestArch_PackageSizeCeiling`, `just diagrams-merge && just gate && just race && just contracts && just e2e`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | `depends_on` validation (cycles, unknown/dirty/failed parent, `>1` worktree parent, `worktree: false` with worktree parent `422`, host refusal), no head-of-line folder starvation, `not_before` standalone/dependent scheduling & boundary rules, and no `Requeue`/`CanWorktree` bypass | local | `just test-one ./internal/agents/domain/mission TestDecideQueue_DependenciesAndNoHeadOfLineStarvation && just test-one ./internal/agents/dispatchmission TestDispatch_DependencyChainWorktreeAndNotBefore` | — |
| G2 | Queued dependent, scheduled (`not_before`), and pre-clarified missions survive `agentinkd` restart, wait for Rex to answer once, re-arm timers, and transition interrupted mid-prep deterministically to `prep_failed` (no auto-restart) | local | `just test-one ./internal/agents/dispatchmission TestRestore_DependenciesNotBeforeAndPrepSurviveRestart` | — |
| G3 | Two-stage read-only pre-clarification isolates subprocess (`AGENTINK_HOOK_DISABLE=1`, no `REX_*`, no `EnsureAgyHooks`), catches `agy: no output produced` on `exit 0`, pre-validates all JSON questions before posting (`agent: none`), blocks `C` while open/failed, withdraws failed round on `RetryPrep`, and injects only `question_id` + `agentink-cli answer <id> --json` refs within `MaxPromptBytes` (`Guardrail #13`) | local | `just test-one ./internal/agents/preclarify TestRunner_IsolationStrictJSONAndAgyNoOutputFails && just test-one ./internal/agents/dispatchmission TestPreClarify_Guardrail13RefsAndPromptBudget` | — |
| G4 | End-to-end `A (worktree) → agentink-cli mission finish (WithoutCancel) → C` chains worktree from clean `agentink/<A>` (`EndDirty == 0`) without auto-merge, `cleanworktree` refuses deletion (`KeptForDependent`) while `C` is `queued`/`launching`, local Review Accept finishes cleanly while remote host Accept keeps `Stop`, and `A` failed/stopped/unconfirmed/dirty halts `C` | local | `go test ./e2e/ -count=1 -tags e2e -v -run '^TestE2E_INK73_QueueChain$' && just test-one ./internal/agents/cleanworktree TestRemove_KeptForQueuedDependent && just test-one ./internal/agents/reviewchanges TestFinish_AcceptCallsMissionFinish` | — |
| G5 | Opt-in `auto_exit` (`-p` / `exit 0`) profile mode requires `skip_permissions` on `agy`/`claude`, preserves `exit.on_completion: false` in Rex, and validates `contracts/profiles.schema.json` + `contracts/event.schema.json` (including `WorkflowUpdated` + `workflow/` subject regex) on Go and Python | local | `just test-one ./internal/agents/domain/profiles TestBuildCommandWithOptions_AutoExitAndPrepArgs && just contracts` | — |
| G6 | Quest Board spec-card & Spec Detail overlay (`GET /v1/specs` + detail `MissionOverlay` via `specbridge.Missions`, `Prepared bool` + `State`, immune to `limit=500`), live `refreshSpecs()` repaint on mission/answer SSE, 0-mission Backlog Schedule launching linked `spec_id` mission, and Missions queue/schedule/prep controls (frontmatter `status:` unchanged; standalone missions stay in Missions) | local | `just test-one ./internal/app/specbridge TestMissions_OverlayPriorityAndActiveLimitIndependence && just test-one ./desktop/ui TestSSETypes_Golden && node --test desktop/ui/tests/mission-queue-schedule.test.mjs desktop/ui/tests/kanban-overlay.test.mjs desktop/ui/tests/mission-waiting.test.mjs desktop/ui/tests/mission-worktree.test.mjs desktop/ui/tests/plans-kanban.test.mjs` | — |
| G7 | Declarative `.agentink/` migration (`agentink-cli spec migrate`) and safe non-destructive `agentink-cli spec sync` preserve `## Session`, keep `SKILL.md` banner idempotent, fail loud on malformed config, block self-sync onto `skills_embed.go`, keep Workflow Studio `checks`/`transitions` + `session_instructions`/`model_matrix`, and leave `docs/specs/*.md` + `flow.sh` intact (`just flow-test` green) | local | `just test-one ./internal/specflow/domain/workflowkit TestMigrateProjectSpecFlow_RoundTripAndIdempotentSync && just test-one ./internal/specflow/syncskills TestSync_PreservesSessionIdempotentAndSelfSyncGuard && just test-one ./internal/cli TestSpecSync_FailsLoudOnMalformedWorkflow && node --test desktop/ui/tests/workflow-editor.test.mjs && just flow-test` | — |
| G8 | All new mutation routes (`POST /v1/missions/{id}/finish`) sit behind `LocalLaunchGuard` (`403` on non-loopback / `--http-allow-any` / bearer), `scopegate/routes.go`, and route goldens; `#m-skip-permissions` defaults OFF (no `localStorage` auto-ON) with unattended-queue warning | local | `just test-one ./internal/app TestRoutes_Golden && just test-one ./internal/app TestRoutesScope_Golden && just test-one ./internal/app TestFinishMission_LocalLaunchGuardRefusesRemote && node --test desktop/ui/tests/mission-launch.test.mjs` | — |
| G9 | Full repository quality, architecture size ceilings, race, contracts, golden, and end-to-end verification | local | `just gate && just race && just contracts && just e2e` | — |
| G10 | Real macOS Rex Server free rehearsal: `A (worktree) → agentink-cli mission finish (block.close) → C` chains from clean `agentink/<A>` with `exit.on_completion: false` and zero LLM tokens | live Rex | `just smoke-queue-rehearsal` | — |
| G11 | Owner-started live CLI smoke: read-only pre-clarification (`claude` + live verification of `agy` read-only `--print=` and re-authed `pi`) posts Inbox question → owner answers → dependent execution receives `question_id` ref only (`Guardrail #13`) and completes via `mission finish` (writes evidence to `.data/qa/INK-73/`) | paid, owner starts | `just smoke-queue-live` | — |

## Log
- 2026-12-30 10:25 — spec opened on `main`
- 2026-12-30 10:21 — level high — spec: tripwires 1, 5, 6 and 8 fire (new dependency/queue surface, durable state outliving a request, >2 areas, amends ADR 0033)
- 2026-12-30 10:21 — analyst started
- 2026-12-30 10:32 — 6 questions waiting on the user (ink73-analyst-r1)
- 2026-12-30 10:46 — answered: Q1-Q6 all A (notes on Q1 .agentink migration, Q2 board tags/status & schedule, Q5 time scheduling)
- 2026-12-30 10:52 — 2 follow-up questions waiting on the user (ink73-analyst-r2: Q7 .agentink migration, Q8 Quest Board cards)
- 2026-12-30 11:28 — answered round 2: Q7 B (spec-flow workflow migration to .agentink/), Q8 A (Quest Board spec cards)
- 2026-12-30 11:34 — 2 final questions waiting on the user (ink73-analyst-r3: Q9 .agentink engine split, Q10 Quest Board overlay vs frontmatter)
- 2026-12-30 11:41 — analyst done: 10 decisions (D1-D10) locked; dependency queue, read-only pre-clarify, unattended finish, not_before, Quest Board overlay, and declarative spec-flow migration to .agentink/
- 2026-12-30 11:46 — researcher started
- 2026-12-30 12:03 — 1 question waiting on the user (ink73-researcher-r1)
- 2026-12-30 12:14 — answered: Q1 A (3-CLI live probe completed)
- 2026-12-30 12:26 — researcher done: cited 5 areas, settled Rex + 3-CLI live probes (Q1 A), 2 hard critic passes clean
- 2026-12-30 12:26 — architect started
- 2026-12-30 12:49 — 8 questions waiting on the user (ink73-architect-r1)
- 2026-12-30 12:54 — answered: Q1-Q8 all A (plan, ADR 0077, 2 parallel builders approved)
- 2026-12-30 13:06 — architect done: ADR 0077 proposed, .architecture.md + 8-task plan + 11 gate rows accepted; 2 parallel builders approved
- 2026-12-30 13:06 — developer started
