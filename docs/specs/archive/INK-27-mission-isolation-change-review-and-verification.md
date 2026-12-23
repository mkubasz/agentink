---
id: INK-27
title: Mission isolation, change review and verification
step: done
status: doing
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-27-mission-isolation-change-review-and-verification
created: 2026-12-22
updated: 2026-12-23
tags: [spec/INK-27, step/done, branch/main, status/doing]
---
<!-- spec-card -->

# INK-27 — Mission isolation, change review and verification

## Summary
The owner sees exactly what one mission changed, also what it committed or wrote through the shell, and
sends it back with line comments that survive a reload. One mission works in a project folder at a time;
the next one waits, also over a restart, or gets a worktree of its own. Carries the whole of
[INK-21](INK-21-recognise-the-files-an-agent-changes-by-command.md) and the open points of
[INK-13](INK-13-mission-change-review-with-codemirror-diffs.md).

## Shipped
- `db190e9` changes by evidence and the review · `0eb01f1` comments in the panel, clean outside text ·
  `41cc249` one mission per folder, waiting over a restart · `517421a` a worktree per mission and its safe removal
- `ed2c30d`, `1fb5fc0` tests that measured time removed or made to wait for the answer · `0dfd26e` documents ·
  `0c8adf7` the smoke test records an agent that does not start
- Live in `inkd` and `ink` on `main`, local and not pushed. How it works:
  [mission folders, changes and review](../../architecture/mission-folders-changes-and-review.md)
- CI: none, local gate only

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | Changes made by a shell command since the recorded start are listed | local | `just e2e` (`TestE2E_MissionCommitReviewAndAccept`) | ✅ `TestE2E_MissionCommitReviewAndAccept` PASS (1.8 s) on 1fb5fc0 |
| G2 | A mission's file committed by the owner stays the mission's; a foreign uncommitted one is under "Inne"; a tie and a clipped command give no evidence | local | `go test ./internal/agents/domain/ -run '^TestAuthorship_' -count=1 -v` | ✅ 35 pass, 0 skip |
| G3 | The list survives rebase, amend, a branch switch both ways, reopen, edits after the end, a lost base and an old mission | local | `go test ./internal/app/ -run '^TestMissionChanges_' -count=1 -v` | ✅ 20 pass, 0 skip |
| G4 | Reading runs nothing and changes nothing, also with `required=true` filters | local | `go test ./internal/platform/gitrepo/ -run '^TestSafeRead_' -count=1 -v` | ✅ 6 pass (13 with subtests), 0 skip |
| G5 | Two files under "Ta misja", one under "Inne od startu" with its reason | local, browser | side hub with the fake Rex: the mission commits 2 files, the test 1; `agent-browser` | ✅ "This mission · 2": `bidi.go` "saved while its command ran", `price.go`; "Other since the start · 1": `notes.txt` "author unknown"; g5-g8-changes.png |
| G6 | A comment is there after a reload and turns outdated when its line changes | local, browser | same hub: comment, reload, change the line; half a comment, another file and back | ✅ half a comment survived another file and back; the saved one was there after a reload; after line 4 changed: "outdated" beside the old line; g6-outdated.png |
| G7 | Send back types only the id and the command; accept closes the mission | local, browser | same hub: send back, read `<block>.typed`, accept | ✅ the pane got only "AgentInk review <id> of mission <id>: changes requested. Read it with: ink review show <id>"; the command printed the comment with `$(id)` as text; accept closed the pane, mission `stopped`; g7-*.png |
| G8 | ANSI goes, U+202E and U+2068 show, in `ink`, on the card and in the diff | local, browser | `go test ./internal/platform/plaintext/ ./cmd/ink/ -count=1`; a file and a title with those characters | ✅ both packages ok; title "Fix the price red ‹U+202E›gpj ‹U+2068›x" on card and heading; the diff shows both marks and a visible ESC; g8-title.png |
| G9 | The second mission waits, one for another folder overtakes it, reopen is refused, "mimo to" starts it in place; a reopen and a launch at once give one agent | local | `go test ./internal/agents/dispatchmission/ -run '^TestFolderLimit_' -count=1 -v`; the same with `'^TestRequeue_'` | ✅ `TestFolderLimit_` 28 pass (30), `TestRequeue_` 7 pass, 0 skip |
| G10 | A mission that Rex lost keeps its folder and cannot be reopened; "Zwolnij folder", or closing its window, frees it within a minute | local, browser | `go test ./internal/agents/... -run '^TestEndUnconfirmed_' -count=1 -v`; side hub with the fake Rex switched to errors: wait for the failed card, press the button | ✅ `TestEndUnconfirmed_` 29 pass (63); Rex silent: failed card after 9 s, reopen refused, the next waits `folder_unsure`; "Free the folder" freed it; window closed: freed after 21 s and the next ran; g10-*.png |
| G11 | A waiting mission still waits after `inkd` restarts and starts once; with Rex silent nothing starts or fails; with launching off it waits and can be stopped in the panel; a second `inkd` starts nothing | local | by hand: two missions in one folder, `inkd` stopped and started again on the same data; `node --test internal/web/tests/mission-waiting.test.mjs`; `go test ./internal/agents/... -run '^TestRestoreQueue_' -count=1 -v`; the same with `'^TestReconcile_'` | ✅ restart: still queued, started once; Rex silent: `waits=runtime`, nothing started or failed; launching off: `waits=launching_off`, stopped in the panel; second `inkd`: "another inkd works on the data", rc=1; `mission-waiting` 32 pass; `TestRestoreQueue_` 8, `TestReconcile_` 2 (4) pass |
| G12 | Two missions of one project finish and each lists only its own files; the prompt names its directory | local | `just e2e` (`TestE2E_TwoMissionsOneProject`) | ✅ `TestE2E_TwoMissionsOneProject` PASS (2.0 s) on 1fb5fc0 |
| G13 | The box is ticked when somebody works in the folder; a mission that leads a spec is refused, by `spec_id`, workflow and `/spec` in the prompt | local, browser | `go test ./internal/agents/domain/ -run '^TestWorktreeRule_' -count=1 -v`; `node --test internal/web/tests/mission-worktree.test.mjs`; side hub with one live mission: open the launch form | ✅ box ticked with a live mission; `/spec INK-99` unticks and disables it with the reason; the API refuses by prompt, `spec_id` and workflow; `TestWorktreeRule_` 2 (15), `mission-worktree` 12 pass; g13-*.png |
| G14 | Clean-up refuses uncommitted, untracked and unmerged work and asks about ignored files | local | `go test ./internal/platform/gitworktree/ ./internal/agents/cleanworktree/ -count=1 -v` | ✅ 48 pass (62 with subtests), 0 skip |
| G15 | A real agent starts in a worktree without a trust question and commits on its branch | live Rex, the owner starts it | `just smoke-worktree-claude` | ✅ rc=0 on 0c8adf7, 2026-12-23 01:09: the first prompt came 0.7 s after launch with no question, commit `2603c49 feat: price` on its branch, project folder unchanged; g15-pane.txt. In run 1 (00:47) the agent committed too, but its start waited 2 minutes until its pane was opened; the cause was not found, see Open |
| G16 | Everything stays green | local | `just gate`, `just race`, `just e2e` | ✅ on 1fb5fc0 in a clean checkout: gate rc=0 and race rc=0 side by side at a load above 40, then e2e rc=0; that lint was golangci-lint 2.15, the project's 2.16 found two older lines outside INK-27, settled in `014cd45`, then test, lint and provenance rc=0 |

## Decisions
- Q1 when a mission gets its own directory → when the owner ticks it; ticked in advance when somebody is in the folder · [ADR 0033](../../adr/0033-one-mission-per-folder-and-worktrees-by-choice.md)
- Q2 a second mission in the same folder → waits, unless the owner presses a button; waiting ones survive a restart · ADR 0033
- Q3 INK-21 → carried by this spec
- Q4 foreign changes in the tab → two groups, "Ta misja" and "Inne od startu" with the reason · [ADR 0034](../../adr/0034-mission-changes-by-evidence-and-reviews-in-the-hub.md)
- Q5 a worktree for a mission that leads a spec → yes, once the spec flow writes to the main folder · ADR 0033, INK-29
- Q7 the tools for work on AgentInk → INK-28 · Q8 level → `high`
- Owner, 2026-12-22: "wszystkie testy wrazliwe na czas i niestabilne wyrzucamy"

## Open
- A worktree for spec missions; removal after a squash merge, with submodules, after a move by hand or a cut at 10 minutes, or with an untracked `.serena/` → [INK-29](../INK-29-spec-flow-writes-the-spec-to-the-main-folder-from-a-worktree.md)
- In one of two real runs the agent started only after 2 minutes, when its pane was opened; cause unknown → INK-29
- The `verify` skill, the Go lint hook, document checks, links to this file's old path → [INK-28](../INK-28-verify-skill-lint-hook-and-document-checks.md)
- The pane of an interrupted launch; `ListenUnix` removes a live socket; a connection without a request holds the shutdown for 5 s → INK-25 (its draft is not committed, so this is not in its log)
- No spec holds it: the first look at a repository without a commit, cut at 2 s, is not marked incomplete; `just e2e` hides the names of failed tests
- Nothing tests any more: the hook's answer within 1 s and a secret on the cut, a Claude session registering itself through `ink hook`, a hub restart end to end, slow git at registration

Working notes: `git show 4bd9f26:docs/specs/INK-27-mission-isolation-change-review-and-verification.md` (and `.contract.md` beside it) · vault `Tickets/INK-27-mission-isolation-change-review-and-verification/`

## Log
- 2026-12-22 13:17 — spec opened on `develop`
- 2026-12-22 13:17 — level medium — spec: tripwires 1, 5 fire; single-owner local hub, owner lowered high to medium before
- 2026-12-22 13:24 — moved to `main` before the analyst; facts re-checked there and corrected
- 2026-12-22 13:26 — analyst started
- 2026-12-22 13:28 — analyst done: 12 observable outcomes, INK-21 merged in, level medium kept
- 2026-12-22 13:28 — researcher started
- 2026-12-22 13:31 — researcher done: facts for six decision points; terminal sessions and reopens record no start, repo config runs on diff reads; RQ1 probe open, not blocking
- 2026-12-22 13:43 — architect started
- 2026-12-22 14:05 — 5 questions waiting on the owner: Q4 Q7 Q1 Q2 Q5, round INK-27-architect-r1
- 2026-12-22 14:12 — answered: Q4 A, Q7 A, Q1 A, Q2 A with a note, Q5 B; second critic pass for Q5 and the note
- 2026-12-22 14:25 — waiting on Q8: level for a plan of 9 tasks (critique round 2 settled)
- 2026-12-22 14:26 — level high — architect: 9 tasks, past the cap of medium; owner chose A in Q8
- 2026-12-22 14:26 — answered: Q8 A, level high; third critic pass on the settlements of round 2
- 2026-12-22 14:35 — architect done: plan of 10 tasks and 16 gate rows, contract, ADR 0033 and 0034 proposed; Q1 Q2 Q4 Q5 Q7 Q8 answered
- 2026-12-22 14:48 — build started
- 2026-12-22 23:36 — developer done: ed2c30d test: drop tests that measure time or fail on a busy machine (INK-27)
- 2026-12-22 23:37 — gate started
- 2026-12-23 00:21 — G15 waiting on the user: just smoke-worktree-claude (question 01MAG0Y9Z63J7QDQD5NR943DAD); G1-G14 and G16 green on 1fb5fc0
- 2026-12-23 00:32 — G15 still open: the owner answered A, but the smoke run left no result file; asked again in 01MAG198DZ1JB17KYXHT6J5466
- 2026-12-23 00:59 — G15 run 1: the agent committed on its branch, but its start waited 2 minutes until its pane was opened; second run asked in 01MAG2VFBV1XY0QSDSACRG58TP
- 2026-12-23 01:09 — qa done: gate green
