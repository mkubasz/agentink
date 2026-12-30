---
id: INK-73
title: Dependency-aware mission queue and pre-clarified overnight runs
step: done
status: done
mode: subagents
level: high
branch: main
repo: agentink
vault: Tickets/INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs
created: 2026-12-30
updated: 2026-12-30
tags: [spec/INK-73, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-73 — Dependency-aware mission queue and pre-clarified overnight runs

## Summary
Owners can now queue dependent missions (`depends_on`) and time-scheduled runs (`not_before`), pre-clarify queued work in the evening via read-only headless CLIs posting Inbox questions (`Guardrail #13` refs only), and run unattended overnight chains that finish explicitly (`agentink-cli mission finish` / opt-in `auto_exit`) and branch worktrees cleanly from `agentink/<A>` without auto-merge.
Quest Board spec cards (`GET /v1/specs` + Spec Detail) show live linked-mission queue/schedule/prep overlays without mutating frontmatter `status:`, while standalone missions remain in Missions.
The declarative `spec-flow` layer (`workflow.json` + `spec-flow.yaml` with `session_instructions` & `model_matrix`) is migrated into `.agentink/` via `agentink-cli spec migrate` with non-destructive `spec sync`, keeping `docs/specs/*.md` and `flow.sh`/`references/*` intact.

## Shipped
- `1963f59` feat(missions,specflow): dependency-aware queue, pre-clarify, and declarative spec-flow (INK-73)
- `e6cab91` docs(spec): record INK-73 QA gate results (G1-G11 confirmed)
- Local hub & CLI (`agentinkd`, `agentink-cli`, Panel UI) on `main`; CI: none configured in this repository (verified locally via `just gate && just race && just contracts && just e2e` + live macOS Rex `smoke-queue-rehearsal` + live `claude` `smoke-queue-live`; not pushed to `origin` until owner asks).

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | `depends_on` validation (cycles, unknown/dirty/failed parent, `>1` worktree parent, `worktree: false` with worktree parent `422`, host refusal), no head-of-line folder starvation, `not_before` standalone/dependent scheduling & boundary rules, and no `Requeue`/`CanWorktree` bypass | local | `just test-one ./internal/agents/domain/mission TestDecideQueue_DependenciesAndNoHeadOfLineStarvation && just test-one ./internal/agents/dispatchmission TestDispatch_DependencyChainWorktreeAndNotBefore` | ✅ confirmed at 1963f59 (hub check run): both targeted tests PASS |
| G2 | Queued dependent, scheduled (`not_before`), and pre-clarified missions survive `agentinkd` restart, wait for Rex to answer once, re-arm timers, and transition interrupted mid-prep deterministically to `prep_failed` (no auto-restart) | local | `just test-one ./internal/agents/dispatchmission TestRestore_DependenciesNotBeforeAndPrepSurviveRestart` | ✅ confirmed at 1963f59 (hub check run): TestRestore_DependenciesNotBeforeAndPrepSurviveRestart PASS |
| G3 | Two-stage read-only pre-clarification isolates subprocess (`AGENTINK_HOOK_DISABLE=1`, no `REX_*`, no `EnsureAgyHooks`), catches `agy: no output produced` on `exit 0`, pre-validates all JSON questions before posting (`agent: none`), blocks `C` while open/failed, withdraws failed round on `RetryPrep`, and injects only `question_id` + `agentink-cli answer <id> --json` refs within `MaxPromptBytes` (`Guardrail #13`) | local | `just test-one ./internal/agents/preclarify TestRunner_IsolationStrictJSONAndAgyNoOutputFails && just test-one ./internal/agents/dispatchmission TestPreClarify_Guardrail13RefsAndPromptBudget` | ✅ confirmed at 1963f59 (hub check run): preclarify isolation + Guardrail #13 refs & budget PASS |
| G4 | End-to-end `A (worktree) → agentink-cli mission finish (WithoutCancel) → C` chains worktree from clean `agentink/<A>` (`EndDirty == 0`) without auto-merge, `cleanworktree` refuses deletion (`KeptForDependent`) while `C` is `queued`/`launching`, local Review Accept finishes cleanly while remote host Accept keeps `Stop`, and `A` failed/stopped/unconfirmed/dirty halts `C` | local | `go test ./e2e/ -count=1 -tags e2e -v -run '^TestE2E_INK73_QueueChain$' && just test-one ./internal/agents/cleanworktree TestRemove_KeptForQueuedDependent && just test-one ./internal/agents/reviewchanges TestFinish_AcceptCallsMissionFinish` | ✅ confirmed at 1963f59 (hub check run): e2e queue chain + KeptForDependent + Review Accept Finish PASS |
| G5 | Opt-in `auto_exit` (`-p` / `exit 0`) profile mode requires `skip_permissions` on `agy`/`claude`, preserves `exit.on_completion: false` in Rex, and validates `contracts/profiles.schema.json` + `contracts/event.schema.json` (including `WorkflowUpdated` + `workflow/` subject regex) on Go and Python | local | `just test-one ./internal/agents/domain/profiles TestBuildCommandWithOptions_AutoExitAndPrepArgs && just contracts` | ✅ confirmed at 1963f59 (hub check run): auto_exit/prep args + Go & 75 Python contracts PASS |
| G6 | Quest Board spec-card & Spec Detail overlay (`GET /v1/specs` + detail `MissionOverlay` via `specbridge.Missions`, `Prepared bool` + `State`, immune to `limit=500`), live `refreshSpecs()` repaint on mission/answer SSE, 0-mission Backlog Schedule launching linked `spec_id` mission, and Missions queue/schedule/prep controls (frontmatter `status:` unchanged; standalone missions stay in Missions) | local | `just test-one ./internal/app/specbridge TestMissions_OverlayPriorityAndActiveLimitIndependence && just test-one ./desktop/ui TestSSETypes_Golden && node --test desktop/ui/tests/mission-queue-schedule.test.mjs desktop/ui/tests/kanban-overlay.test.mjs desktop/ui/tests/mission-waiting.test.mjs desktop/ui/tests/mission-worktree.test.mjs desktop/ui/tests/plans-kanban.test.mjs` | ✅ confirmed at 1963f59 (hub check run): specbridge overlay + SSE golden + 5 UI suites PASS |
| G7 | Declarative `.agentink/` migration (`agentink-cli spec migrate`) and safe non-destructive `agentink-cli spec sync` preserve `## Session`, keep `SKILL.md` banner idempotent, fail loud on malformed config, block self-sync onto `skills_embed.go`, keep Workflow Studio `checks`/`transitions` + `session_instructions`/`model_matrix`, and leave `docs/specs/*.md` + `flow.sh` intact (`just flow-test` green) | local | `just test-one ./internal/specflow/domain/workflowkit TestMigrateProjectSpecFlow_RoundTripAndIdempotentSync && just test-one ./internal/specflow/syncskills TestSync_PreservesSessionIdempotentAndSelfSyncGuard && just test-one ./internal/cli TestSpecSync_FailsLoudOnMalformedWorkflow && node --test desktop/ui/tests/workflow-editor.test.mjs && just flow-test` | ✅ confirmed at 1963f59 (hub check run): migrate + safe sync + fail-loud CLI + workflow-editor + flow-test 116/116 PASS |
| G8 | All new mutation routes (`POST /v1/missions/{id}/finish`) sit behind `LocalLaunchGuard` (`403` on non-loopback / `--http-allow-any` / bearer), `scopegate/routes.go`, and route goldens; `#m-skip-permissions` defaults OFF (no `localStorage` auto-ON) with unattended-queue warning | local | `just test-one ./internal/app TestRoutes_Golden && just test-one ./internal/app TestRoutesScope_Golden && just test-one ./internal/app TestFinishMission_LocalLaunchGuardRefusesRemote && node --test desktop/ui/tests/mission-launch.test.mjs` | ✅ confirmed at 1963f59 (hub check run): route goldens + LocalLaunchGuard + mission-launch UI PASS |
| G9 | Full repository quality, architecture size ceilings, race, contracts, golden, and end-to-end verification | local | `just gate && just race && just contracts && just e2e` | ✅ confirmed at 1963f59 (hub check run): full gate, race, contracts, e2e (27/27) PASS (9m18s, exit 0) |
| G10 | Real macOS Rex Server free rehearsal: `A (worktree) → agentink-cli mission finish (block.close) → C` chains from clean `agentink/<A>` with `exit.on_completion: false` and zero LLM tokens | live Rex | `just smoke-queue-rehearsal` | ✅ confirmed by owner in panel at 1963f59: macOS Rex PASS (A=01MB3JJJ5P8D4B9JHDG9B3DM9T -> C=01MB3JJJ8P4DDMH6AZHWKBQ6M8, main untouched, .data/qa/INK-73/smoke-queue-rehearsal.txt) |
| G11 | Owner-started live CLI smoke: read-only pre-clarification (`claude` + live verification of `agy` read-only `--print=` and re-authed `pi`) posts Inbox question → owner answers → dependent execution receives `question_id` ref only (`Guardrail #13`) and completes via `mission finish` (writes evidence to `.data/qa/INK-73/`) | paid, owner starts | `just smoke-queue-live` | ✅ confirmed by owner in panel at 1963f59: live claude PASS (session MID=01MB3KWJNN346643QWXHJG24VM and owner run MID=01MB3R3T6RWJW8J2JQ8WJ8P3CA, Guardrail #13 clean, .data/qa/INK-73/smoke-queue-live-20261230-161145.txt) |

## Decisions
- **D1–D19** (2026-12-30) — Dependency-aware queue (`depends_on`), single-timer `not_before` scheduling, two-stage read-only pre-clarification via strict JSON stdout + hub `askquestion` bridge (`Guardrail #13`), interactive `mission finish` default + opt-in `auto_exit` (`skip_permissions` default OFF), local Review Accept calling `Finish`, clean `agentink/<A>` worktree chaining without auto-merge, Quest Board backend `specbridge.Missions` overlay without frontmatter drift, and declarative `.agentink/` `spec-flow` migration (`agentink-cli spec migrate` + non-destructive `spec sync`) · [ADR 0077](../../adr/0077-dependency-aware-mission-queue-pre-clarify-and-declarative-spec-flow.md)

## Open
- Parallel spec-flow worktrees (`ErrWorktreeForSpec`) → tracked in `INK-29` (`D1`).
- Mobile Zen chat x-axis responsiveness and task-closing UX → deferred out of scope (`D1`).
- Live `just smoke-queue-live agy` and re-authed `just smoke-queue-live pi` profile checks (`claude` verified live in `G11`) → follow-up when `pi` OAuth is refreshed.
- Pre-existing timing flake in untouched `internal/platform/session/feed_test.go:491` (`time.Sleep(100ms)` under parallel load, observed once on first `G9` run; passed clean on re-run) → follow-up outside `INK-73`.

Working notes: `git show e6cab91:docs/specs/INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs.md` · vault `Tickets/INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs/`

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
- 2026-12-30 14:30 — developer done: 1963f59 feat(missions,specflow): dependency-aware queue, pre-clarify, and declarative spec-flow
- 2026-12-30 14:50 — G10 (live Rex) and G11 (paid) waiting on owner: just smoke-queue-rehearsal / just smoke-queue-live
- 2026-12-30 14:57 — answered: B — running owner-approved just smoke-queue-live (claude)
- 2026-12-30 15:00 — G10 and G11 passed live; waiting on owner confirmation in panel
- 2026-12-30 16:22 — qa done: gate green
- 2026-12-30 16:23 — closed
