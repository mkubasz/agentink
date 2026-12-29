---
id: INK-2
title: Evidence-backed spec flow
step: done
status: done
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-2-evidence-backed-spec-flow
created: 2026-11-03
updated: 2026-12-26
tags: [spec/INK-2, step/done, branch/agentink-01MAKPJQDTSX9FTZZHD7103KF6, status/done]
---
<!-- spec-card -->

# INK-2 — Evidence-backed spec flow

## Summary
An agent said "the stage is ready" and nobody could see whether its tests described the current code. Now checks run
through `agentink-cli`, the hub keeps each result with a fingerprint of the code, and a spec reaches Developer only with a
complete plan and QA and Done only on current results. In Orders one model proposes changes to a spec or a prompt and
another judges them on the owner's own past decisions; the owner accepts or rejects each one. After the close a report
says what the review caught and missed. Out of scope: a model of the owner's preferences (INK-9), deciding for the owner.

## Shipped
- Evidence: `cc17b19`, `18e7bb8`, `87e3fed` run, outcomes, plan · `2677059`, `104de54` guards, waiver, evidence ·
  `fdd664f` `bump` asks first · `7cb6be3`, `97de220` panel, review report · `7049a31`..`5a63fb4` seven review rounds ·
  `623d58c` switched on in agentink
- Improvement: `521003a` cases · `3a2c03a`, `192e334`, `19cfe6f` runs, golden tests, accept and reject · `2dac7e6` panel ·
  `db2dff2` e2e and the live recipe · `0a12dde`..`da1518d` review fixes ·
  `2e28d7f`, `96de9e2`, `bacc883` tests that a busy computer broke
- Adapted to the modular multi-profile hub in `INK-70` ([ADR 0076](../../adr/0076-align-evidence-and-improvement-to-multi-profile-hub.md)).
- How it works: [spec evidence and improvement runs](../../architecture/spec-evidence-and-improvement.md)
- CI: none, local gate only

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | A result is recorded, is current, and goes stale after a code edit | local | `just test-one ./internal/cli/check TestCheckLoop_RunRecordStale` | ✅ `TestCheckLoop_RunRecordStale` passes |
| G2 | No matching test, a skip (through `just test-one` too), a missing tool, an interruption or a change during the run is never a pass; a secret is not stored | local | `just test-one ./internal/platform/specguard TestRun_Outcomes` | ✅ `TestRun_Outcomes` passes (1.5 s, `specguard`) |
| G3 | A plan with a gap is refused by name; a one-row fix passes | local | `just test-one ./internal/platform/specguard TestCheckPlan_TodaysTable` | ✅ `TestCheckPlan_TodaysTable` passes (0.1 s, `specguard`) |
| G4 | INK-2's own plan passes the check | local | `just build && ./.bin/cli/agentink-cli check plan INK-2` | ✅ "the plan of INK-2 is complete: 15 tasks, 29 gate rows" |
| G5 | A plan with a gap does not enter Developer; a complete one does and is stored; an edited row is not run, a removed one is refused, also by `--accept` | local | `just test-one ./internal/specflow/movespec TestMoveSpec_PlanAccepted` | ✅ `TestMoveSpec_PlanAccepted` passes (1.69 s, `movespec`) |
| G6 | QA asks for ticked tasks and the gate, Done for every row; a refusal names the changed files and the fix | local | `just test-one ./internal/specflow/movespec TestMoveSpec_ChecksGuards` | ✅ `TestMoveSpec_ChecksGuards` passes (5.06 s, `movespec`) |
| G7 | A project without guards, a spec listed as begun before, `qa → developer` and `qa blocked` move as today; any other spec without an accepted plan does not reach QA | local | `just test-one ./internal/specflow/movespec TestMoveSpec_FreeAsBefore` | ✅ `TestMoveSpec_FreeAsBefore` passes (0.68 s, `movespec`) |
| G8 | A waiver needs the owner's waiving answer to a question about that row; "no", or an answer to another question, is refused | local | `just test-one ./internal/specflow/recordcheck TestWaive_NeedsOwnersAnswer` | ✅ `TestWaive_NeedsOwnersAnswer` passes (2.73 s, `recordcheck`) |
| G9 | The flow asks before Developer, QA and Done, stops when `agentinkd` is silent, from a worktree too, a refused move leaves the card and the summary as they were, and a close in its real order passes, in bash and zsh | local | `just flow-test` | ✅ "flow-test: 116 checks in bash, 116 in zsh" |
| G10 | After a restart the states are the same, and a closed spec keeps the states it closed with | local | `just test-one ./internal/app TestChecks_SurviveRestart` | ✅ `TestChecks_SurviveRestart` passes (2.84 s, `app`) |
| G11 | The owner's pass, a run's start, accept, reject and the strategy do not exist on the socket, and it cannot write the judge's Order | local | `just test-one ./internal/app TestOwnerRoutes_WebOnly` | ✅ `TestOwnerRoutes_WebOnly` passes (2.3 s, `app`) |
| G12 | The panel shows every row's state and basis; the owner passes a stale one with a reason | browser, isolated hub | by hand, steps in the working notes' contract, §14 | ✅ all 5 steps, 2026-12-25: 4 states with basis and folder; an empty reason refused; the owner's word kept over a reload; refused after `hours.txt` changed |
| G13 | The report says what the review caught, how much of it was right, and what came out after it | local | `just test-one ./internal/specflow/domain TestReviewReport_CaughtAndMissed` | ✅ `TestReviewReport_CaughtAndMissed` passes (0.5 s, `specflow/domain`) |
| G14 | The report is visible on a closed spec | browser, isolated hub | by hand, steps in the working notes' contract, §14 | ✅ both steps, 2026-12-25: SHP-19 shows 2 rounds, right 3, wrong 1, missed G2 and G3; SHP-20 says that no round was handed over |
| G15 | Cases keep their six kinds, a new answer joins the next run, a held-back spec never reaches the judge | local | `just test-one ./internal/orders/domain TestCases_KindsAndHoldBack` | ✅ `TestCases_KindsAndHoldBack` passes (0.1 s, `orders/domain`) |
| G16 | Extra rounds are counted per actor | local | `just test-one ./internal/orders/domain TestRounds_ByActor` | ✅ `TestRounds_ByActor` passes (0.1 s, `orders/domain`) |
| G17 | One model writes, another judges, before and after; a restart leaves the run interrupted; no model, no score | local | `just test-one ./internal/orders/improve TestImprove_RunWithTwoModels` | ✅ `TestImprove_RunWithTwoModels` passes (0.05 s, `orders/improve`) |
| G18 | Golden tests are run, not declared | local | `just test-one ./internal/orders/improve TestImprove_GoldenTestsAreRun` | ✅ `TestImprove_GoldenTestsAreRun` passes (0.19 s, `orders/improve`) |
| G19 | An accepted instruction is in the judge's next prompt | local | `just test-one ./internal/orders/improve TestImprove_JudgeCarriesInstructions` | ✅ `TestImprove_JudgeCarriesInstructions` passes (0.10 s, `orders/improve`) |
| G20 | Each proposal has its reason and its small test; one with no reason, an unknown case or a text not found once is dropped and named | local | `just test-one ./internal/orders/improve TestImprove_ProposalsTestedOrDropped` | ✅ `TestImprove_ProposalsTestedOrDropped` passes (0.4 s, `orders/improve`) |
| G21 | One accepted and one rejected change give a text with the first only; a changed text is refused | local | `just test-one ./internal/orders/improve TestImprove_DecideAndApply` | ✅ `TestImprove_DecideAndApply` passes (0.06 s, `orders/improve`) |
| G22 | The owner picks a strategy in Settings, starts a run on a spec, sees who writes, who judges, which companies get the text and the extra rounds, reads each reason and the map with what a change affects, accepts one, rejects one | browser, isolated hub with stand-ins for `claude` and `pi` | by hand, steps in the working notes' contract, §14 | ✅ all 8 steps, 2026-12-25: 3 changes, 0 of 2 before and 2 of 2 after, 1 dropped with its reason; one accepted, one refused, the third refused by the hub after an edit by hand |
| G23 | Everything builds, tests and lints | local | `just gate` | ✅ exit 0: tests, lint, web-check, "provenance: clean", flow-test |
| G24 | No data race | local | `just race` | ✅ exit 0, every package ok |
| G25 | The whole product loop still runs, with evidence, and after part 2 with an improvement | local | `just e2e` | ✅ `e2e` ok in 28.0 s |
| G26 | A real run on INK-2's own spec, and the judge's hits on held-back cases beside "always the recommended" | paid, the owner starts it | `just smoke-improve-live` | ✅ the owner's word, 2026-12-26: 8 calls, Opus writes, Sonnet judges; INK-2 8 of 8 before, 10 of 10 after, 2 proposals; the judge's prompt 3 of 3 before, 2 of 2 after, 3 proposals; each has its reason; held-back cases: 49 of 51 named, 48 with the changes, "always the recommended" 40 |
| G27 | A browser or by-hand result needs its evidence, and an agent cannot record a row whose place the owner starts | local | `just test-one ./internal/specflow/recordcheck TestSeen_NeedsEvidence` | ✅ `TestSeen_NeedsEvidence` passes (3.33 s, `recordcheck`) |
| G28 | The strategy chosen in Settings survives a restart and is what the next run starts with; without a choice it is Opus and Sonnet | local | `just test-one ./internal/orders/improve TestImprove_StrategyFromSettings` | ✅ `TestImprove_StrategyFromSettings` passes (0.07 s, `orders/improve`) |
| G29 | An accepted change reaches the file only on the text the run read, never the four protected parts, with one log line | local | `just test-one ./internal/specflow/editspec TestEditSpec_OnlyWhatWasAccepted` | ✅ `TestEditSpec_OnlyWhatWasAccepted` passes (0.16 s, `editspec`) |

## Decisions
- D1 (November) questions explain the problem, an example and the cost of each option · D9, D24 one builder, a fresh reviewer
- D2, D3, D4 the plan is checked before the work, current results before "ready", one result per promised behaviour · [ADR 0074](../../adr/0074-checks-run-in-the-checkout-results-live-in-the-hub.md)
- D5 which work it covers → new specs and the next parts of open ones; those already begun move as before · ADR 0074
- D7, D18 what a result is tied to → the content of the checkout, without `docs/` · ADR 0074
- D12 where checks live → `agentink-cli` and the hub; replaces D6 (a separate Go program) and the plan of D8 · ADR 0074
- D16, D22 the review → a report after the close that blocks nothing, from rounds the agent hands over · ADR 0074
- D17 where a missing result stops the agent → before QA and before Done · ADR 0074
- D26 a closed spec taken up again → needs a new accepted plan · ADR 0074
- D13, D14 whole-spec improvement → in Orders with prompts, judged on the owner's decisions · [ADR 0075](../../adr/0075-improvement-runs-with-a-writer-and-a-judge.md)
- D15, D20, D21 what the second agent may do → propose with a reason; the hub writes an accepted change at once; a map shows it · ADR 0075
- D19 who writes and judges → Opus and Sonnet, "strategia do wyboru w settingsach" · D25 no model, no score · ADR 0075
- D23, D27, D28 evidence first and into the local `main`, its review ended after seven rounds, no push
- D10, D11 the model and the tools of November 2026: no longer used

## Open
- Moves of a spec from a remote host are not checked, and with guards on they would all be refused → [INK-19](../INK-19-remote-agents-on-a-vps-through-a-host-daemon.md)
- `TestRestoreQueue_WithItsOwnDirectory` failed twice on a very busy computer, cause unknown; it now prints the mission's reason → [INK-25](../INK-25-durable-delivery-and-hub-reliability.md)
- 3 proposals for the judge's prompt wait in Orders for the owner. They made it no better: 48 of 51 against 49
- `just smoke-improve-live` and the second half of its rehearsal name INK-2, which as a closed spec cannot be a target any more
- No spec holds it: the panel writes "1 blocks" and "1 notes"; the refusal "the text has changed since this run" is not
  checked in the Polish panel; a tab opened before a restart of the hub keeps the old Orders view until it is reloaded
- No spec holds it: many long rejected changes can push the owner's other answers out of a run's 96 KB

Working notes: `git show 139bf1d:docs/specs/INK-2-evidence-backed-spec-flow.md` (and `.contract.md` beside it) · vault `Tickets/INK-2-evidence-backed-spec-flow/`

## Log
- 2026-11-03 14:42 — spec opened on `main` at the owner's request; create the Obsidian workshop first, then compare approaches
- 2026-11-03 14:43 — analyst started: compare factory practices with the existing spec flow
- 2026-11-03 14:53 — 4 scope questions waiting on the owner under Clarify; independent critique addressed
- 2026-11-03 15:12 — analyst reopened: dogfood understandable decision briefs; Q1-Q4 remain unanswered
- 2026-11-03 15:18 — 4 contextual questions waiting on the owner; Q2 clarified as checking the plan before work, not monitoring edits
- 2026-11-03 15:25 — clarify answered: Q2=A; no authorization for monitoring later edits
- 2026-11-03 15:25 — 3 questions waiting on the owner: Q1, Q3, Q4; Q2=A recorded in spec and vault
- 2026-11-03 15:35 — clarify answered: all four scope questions answered A
- 2026-11-03 15:35 — analyst done: Q1-Q4=A recorded; verify enforcement and evidence mechanisms before architecture
- 2026-11-03 15:44 — researcher started: inspect approved Q1-Q4 against existing contracts and behavior
- 2026-11-03 16:03 — researcher done: enforcement baseline and fix entry documented; one critique finding settled; design and gates next
- 2026-11-03 16:54 — architect started: design evidence and pre-execution plan checks from approved scope
- 2026-11-03 17:30 — 4 design questions waiting on the owner: Q5-Q8 in Clarify; corrected draft reviewed, no implementation approval yet
- 2026-11-03 17:43 — Q5-Q8 reworded with domain and mechanism after owner confusion; 4 answers still pending, no implementation approval
- 2026-11-03 17:49 — 4 revised questions Q5-Q8 waiting on owner; domain, checking mechanism, Git preparation and evolution costs explained; no A/B decisions yet
- 2026-11-03 17:57 — answered: Q5=B, Q6=A, Q7=A, Q8=A; finalize Go plan and review only answer-driven changes
- 2026-11-03 18:12 — architect done: Q5=B/Q6=A/Q7=A/Q8=A; Go plan and ADR 0010 handed off; before TDD resolve missing Go/golangci-lint in PATH
- 2026-11-03 22:57 — Q9 tool installation permission or existing paths; Q10 Opus policy vs explicit GPT-6.1 exception; two questions waiting on owner before implementation
- 2026-11-04 00:06 — Q10=A recorded; mise Go 1.27.3 verified; only Q9 remains: install or owner-provide golangci-lint and Typst
- 2026-11-04 00:10 — Go and owner-provided golangci-lint verified; only Q9 remains: install or owner-provide Typst for actual E2E
- 2026-11-04 00:31 — tools available, Q9/Q10 answered; baseline Go/worker and E2E pass with short physical TMPDIR, baseline lint findings under investigation before P1
- 2026-12-15 12:15 — owner requested diagnostic notes in contract §8: actionable `Fix:` commands on guard refusal and mechanical `catches`/flaky detection from receipt history (does not alter accepted P1–P7 digest)
- 2026-12-22 18:16 — owner (Inbox, `specs-porzadki-r1`): "C" — back to Backlog, to be finished one day; the November plan has to be written again, the code stays
- 2026-12-24 10:40 — level medium — spec: the owner launched it with spec-flow-lean, which is medium; tripwires 1, 5 and 8 fire
- 2026-12-24 10:40 — analyst started: the owner reopens INK-2 for today's repository, with the idea of a second agent that improves a whole spec
- 2026-12-24 10:42 — 5 questions waiting on the user (Inbox round ink2-scope-r1, Q11 to Q15)
- 2026-12-24 10:52 — analyst done: Q11 to Q15 = A; checks through agentink-cli and the hub, a second agent for whole specs in Orders
- 2026-12-24 10:56 — researcher done: the plan checker rejects today's plans, no stage move checks results, Orders holds one candidate and one model call; 12 decision points handed on
- 2026-12-24 11:00 — level high — architect: tripwires 1, 5, 6 and 8 fire (new hub routes, runs that outlive a request, four areas, ADR 0010 and 0020 amended), and the plan passes eight tasks
- 2026-12-24 11:32 — 9 questions waiting on the user (Inbox round ink2-architect-r1, Q16 to Q24)
- 2026-12-24 11:41 — answered: Q16 to Q24 = A; Q18 with the strategy to choose in Settings
- 2026-12-24 12:13 — architect done: plan of 15 tasks and 29 gate rows, evidence to main first, then improvement; ADR 0074 and 0075 proposed
- 2026-12-24 12:27 — build started
- 2026-12-24 16:09 — 1 question waiting on the user (Q25, Inbox round ink2-developer-r1)
- 2026-12-24 19:29 — answered: Q25 = A
- 2026-12-24 21:43 — 2 questions waiting on the user (Q26, Q27, Inbox round ink2-developer-r2)
- 2026-12-24 22:18 — answered: Q26 and Q27 = A; part 1 goes to the local main
- 2026-12-25 03:28 — developer done: da1518d test(web): a start refused and then accepted is not said to have failed
- 2026-12-25 23:01 — gate started
- 2026-12-25 23:06 — G26 waiting on the user: just smoke-improve-live
- 2026-12-26 11:27 — qa done: gate green
- 2026-12-26 11:32 — closed
- 2026-12-29 — aligned onto the modular multi-profile hub architecture in INK-70 (ADR 0076); ADRs renumbered to 0074 and 0075
