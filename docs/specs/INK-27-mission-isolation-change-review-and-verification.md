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
The owner sees exactly what one mission changed, including what it committed, and can send it back
with line comments that survive a reload. Two missions can work in one project without writing over
each other.

One of the specs that close the gaps found in
[`marshal-factory-v2-rekonesans.md`](../research/marshal-factory-v2-rekonesans.md) (concepts only,
ADR 0003). Follows [INK-13](archive/INK-13-mission-change-review-with-codemirror-diffs.md), whose open points
it takes over, and carries the whole of
[INK-21](archive/INK-21-recognise-the-files-an-agent-changes-by-command.md): files an agent changes
by command are the mission's (owner, 2026-12-22, "INK-27 wraz z INK-21 jako jedno"). Uses the report from
[INK-26](INK-26-mission-report-control-and-inbox.md). The `verify` skill, the Go lint hook and the document
checks moved to [INK-28](INK-28-verify-skill-lint-hook-and-document-checks.md) (Q7 A).

## Why
- The Changes tab compares a file with the mission's start commit only when a hook recorded the agent
  editing it (INK-17, D12); every other file is compared with `HEAD`. Claude Code now writes files
  through the shell, which the hooks do not recognise: 0 writes found in 3,006 `Bash` calls of four
  missions, and a mission that committed 53 files shows 4 others
  ([INK-21](archive/INK-21-recognise-the-files-an-agent-changes-by-command.md)). Committed work disappears
  from the review.
- The start commit is worked out from the mission's creation time (`startCommit` in
  `internal/app/mission_changes.go`), so a rebase or a switch of branch can move it.
- Missions run in the project folder under one global limit (`AGENTINK_MAX_ACTIVE_MISSIONS`, default
  4). Two missions in one project can edit the same files; the review can only tell them apart by
  the edits each agent's hooks recorded.
- Line comments live in the page's memory (`internal/web/assets/code-review.js`) and are lost on
  reload. "Finish review", decided by the owner in INK-13 (D1: A), exists only as a prototype.
- Only `ink mission show` cleans agent text (`inert()` in `cmd/ink/mission.go`), and it lets through
  bidi and zero-width characters, which can make a diff read differently from what will run.

## What
1. **What a mission changed.** The hub records the commit a mission starts from and the one it ends at.
   The Changes tab shows two groups: "Ta misja", the files with evidence that this mission wrote them
   (its file tool, a commit made in its command, or a write during its command), also when somebody
   else committed them; and, collapsed, "Inne od startu", everything else changed since then, each with
   its reason (Q4 A). After the end the list stays the same. Older missions keep today's comparison
   and say so. A base that no longer exists is reported.
2. **Read-only diff.** Computing the diff never changes the agent's repository and runs no hooks,
   external diff tools or filters set in its git config.
3. **Isolation by choice.** One mission at a time works in a folder; the next waits, also across a
   restart of the hub, unless the owner starts it anyway (Q2 A). A mission can start in its own
   worktree and branch; the box is ticked in advance when somebody already works in the folder (Q1 A).
   A mission that leads a spec gets one only after INK-29 (Q5 B). The hub never deletes a worktree with
   uncommitted or unmerged work.
4. **Review that ends.** Line comments are stored per mission and file version. "Finish review"
   accepts the work or sends it back; the agent gets an id and reads the comments with
   `ink review show`. A comment on a line that has since changed is marked as outdated.
5. **One sanitizer.** A package in `internal/platform` removes terminal sequences and control
   characters and makes invisible ones visible. It is used by the CLI, the API and the panel,
   including diffs, reports and mission activity. Raw data on disk is not changed.

## Constraints
- The mission folder may hold the owner's own uncommitted work. The hub never stashes, resets or
  cleans it. Changes already present at the start are listed as "before the mission".
- Merging stays with the owner; the hub does not merge, push or open pull requests.
- Hooks, `.agents/hooks.json` and `info/exclude` handling must work in a worktree, where `.git` is a
  file (`worktreeCommonDir` in `internal/app/hooks.go`).
- Comments are the owner's words: the agent receives an id and a command, never text typed into its
  prompt (brief §7).
- Missions on another machine already work in a worktree per spec (`internal/hostd/projects.go`), and
  their changes belong to INK-19, task 8. This spec covers missions on the Mac and reuses what fits.
- The "Kluczowy moduł" marks of the Changes tab (ADR 0021) stay.
- ADR 0033 (worktree and folder limit) and ADR 0034 (evidence and reviews); the sanitizer also updates
  `docs/architecture/security.md`.

## Clarify
Architect's round `INK-27-architect-r1`, 2026-12-22, in the Inbox. The full briefs are in the
architect's note. Q6 (which CLIs lint Go at the end of a turn) moved to INK-28 with Q7 A.

### Q4. Czy Zmiany mają pokazywać także cudze zmiany z czasu misji?
- A (zalecane): Dwie grupy: „Ta misja” i zwinięte „Inne od startu” z powodem.
- B: Tylko pliki misji i cudze niezatwierdzone, D12 zostaje.
- C: Jedna lista wszystkiego od startu.

**Answer:** A — owner, 2026-12-22: "A".

### Q7. Czy narzędzia do pracy nad AgentInk zostają w tym specu?
- A (zalecane): Osobny spec INK-28.
- B: Zostają tutaj.

**Answer:** A — owner, 2026-12-22: "A".

### Q1. Kiedy misja dostaje własny katalog (worktree)?
- A (zalecane): Gdy zaznaczysz; pole jest zaznaczone z góry, gdy ktoś jest już w folderze.
- B: Zawsze, poza misjami ze specem (Q5).

**Answer:** A — owner, 2026-12-22: "A".

### Q2. Co robi druga misja w tym samym folderze, gdy nie ma własnego katalogu?
- A (zalecane): Czeka, chyba że naciśniesz jeden z przycisków.
- B: Rusza od razu, z ostrzeżeniem.

**Answer:** A — owner, 2026-12-22: "A — Zapisujmy aktywne statusy misji w duckdb zeby dalo sie odtworzyc".

### Q5. Czy misja prowadząca spec może dostać własny katalog?
- A (zalecane): Nie; pole jest wyłączone i mówi dlaczego.
- B: Tak, spec-flow nauczy się pisać do głównego folderu.
- C: Tak, na własne ryzyko, z ostrzeżeniem.

**Answer:** B — owner, 2026-12-22: "B". The spec-flow change is INK-29; until it closes, the box stays off for
these missions, as option B said.

### Q8. Plan ma teraz 9 zadań. Budować go na poziomie high czy medium?
- A (zalecane): 9 zadań na poziomie `high`.
- B: 9 zadań na poziomie `medium`.
- C: Kolejka po restarcie do INK-25, tu 8 zadań.

**Answer:** A — owner, 2026-12-22: "A".

### Q3. Co zrobić z INK-21 (pliki zmieniane komendą w terminalu)?
**Answer:** A, włączone do tego specu (owner, 2026-12-22, „INK-27 wraz z INK-21 jako jedno”).

## Out of scope
- A security sandbox for agents: a worktree separates files and is not a security
  boundary. The sandbox is INK-24.
- Automatic merge, pull requests, CI.
- Reviewing PDF, link and document changes from the INK-13 prototype.
- The `verify` skill, the Go lint hook, link and id checks: INK-28.

## Plan
**Delivers:** no plan item; gaps 2.4 and 2.6 of `docs/research/marshal-factory-v2-rekonesans.md`, INK-13's open points and INK-21 · **Built by:** one implementer · **Extra file:** [contract](INK-27-mission-isolation-change-review-and-verification.contract.md) · **ADR:** [0033](../adr/0033-one-mission-per-folder-and-worktrees-by-choice.md), [0034](../adr/0034-mission-changes-by-evidence-and-reviews-in-the-hub.md) proposed
**Mechanism:** the event log holds the review, its delivery state and the queue. Delivering a review is one attempt by an async worker; the owner repeats it with a button. After a restart the hub rebuilds the queue from `MissionQueued` and starts nothing until Rex answers; a folder is free only when Rex or the owner confirmed that its mission is gone. Lifecycles: contract §6.

Files per task are in the architect's note. Tasks 4 and 6 to 10 touch web files that another mission has
uncommitted: before task 4 look at `git status`, and ask the owner if they are still there.

- [x] 1. The flow once, end to end, API and CLI only: launch, commit through the shell, Changes, comment, send back, `ink review show`, accept — INK-13 D1 · proved by `TestE2E_MissionCommitReviewAndAccept`
- [x] 2. Evidence of authorship and a safe git read — Q4 · proved by `TestAuthorship_`, `TestSafeRead_`
- [x] 3. The Changes tab: groups with reasons, branch switch, rebase, reopen, work after the end — Q4 · proved by `TestMissionChanges_`, `mission-changes.test.mjs`
- [x] 4. Review in the panel: comments, outdated, finish, delivery state, accept closes the mission — INK-13 D1, D3 · proved by `mission-review.test.mjs`, `TestReviewAnchor_`
- [x] 5. One sanitizer for CLI, API and panel · proved by `internal/platform/plaintext` tests, `TestCLI_CleansAgentText`, `plain-text.test.mjs`
- [x] 6. One mission per folder: waiting with a reason, start anyway, reserved by launch and reopen under one lock — Q2 · proved by `TestFolderLimit_`, `TestRequeue_`
- [x] 7. A folder is free after a confirmed end: lost, cut and stopped launches, "Zwolnij folder", reopen refused — Q2 · proved by `TestEndUnconfirmed_`, `mission-waiting.test.mjs`
- [x] 8. Waiting missions survive a restart: rebuilt from the log, nothing starts before Rex answers, launching off — Q2's note · proved by `TestRestoreQueue_`, `TestReconcile_`, a restart by hand in qa (the owner had time-sensitive tests removed)
- [x] 9. A worktree at launch, also from a waiting card; refused for spec missions in one rule — Q1, Q5 · proved by `TestCreate_`, `TestWorktreeRule_`, `mission-worktree.test.mjs`, `TestE2E_TwoMissionsOneProject`
- [x] 10. Removing a worktree without losing work · proved by `TestRemove_`, `internal/agents/cleanworktree` tests

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | Changes made by a shell command since the recorded start are listed | local | `just e2e` (`TestE2E_MissionCommitReviewAndAccept`) | ✅ `TestE2E_MissionCommitReviewAndAccept` PASS (1.8 s) on adf7939 |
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
| G12 | Two missions of one project finish and each lists only its own files; the prompt names its directory | local | `just e2e` (`TestE2E_TwoMissionsOneProject`) | ✅ `TestE2E_TwoMissionsOneProject` PASS (2.0 s) on adf7939 |
| G13 | The box is ticked when somebody works in the folder; a mission that leads a spec is refused, by `spec_id`, workflow and `/spec` in the prompt | local, browser | `go test ./internal/agents/domain/ -run '^TestWorktreeRule_' -count=1 -v`; `node --test internal/web/tests/mission-worktree.test.mjs`; side hub with one live mission: open the launch form | ✅ box ticked with a live mission; `/spec INK-99` unticks and disables it with the reason; the API refuses by prompt, `spec_id` and workflow; `TestWorktreeRule_` 2 (15), `mission-worktree` 12 pass; g13-*.png |
| G14 | Clean-up refuses uncommitted, untracked and unmerged work and asks about ignored files | local | `go test ./internal/platform/gitworktree/ ./internal/agents/cleanworktree/ -count=1 -v` | ✅ 48 pass (62 with subtests), 0 skip |
| G15 | A real agent starts in a worktree without a trust question and commits on its branch | live Rex, the owner starts it | `just smoke-worktree-claude` | ✅ rc=0 on 91e5b27, 2026-12-23 01:09: the first prompt came 0.7 s after launch with no question, commit `2603c49 feat: price` on its branch, project folder unchanged; g15-pane.txt. In run 1 (00:47) the agent committed too, but its start waited 2 minutes until its pane was opened; the cause was not found, see Open |
| G16 | Everything stays green | local | `just gate`, `just race`, `just e2e` | ✅ on adf7939 in a clean checkout: gate rc=0 and race rc=0 side by side at a load above 40, then e2e rc=0; that lint was golangci-lint 2.15, the project's 2.16 found two older lines outside INK-27, settled in `df0f0ae`, then test, lint and provenance rc=0 |

**Done when:** a mission that committed its work shows all of it in the Changes tab, comes back with
line comments and is accepted on the second pass; two missions finish in one project without touching
each other's files; G1 to G16 are green, with screenshots of the browser rows in `.data/qa/INK-27`.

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
- 2026-12-23 00:21 — G15 waiting on the user: just smoke-worktree-claude (question 01MAG0Y9Z63J7QDQD5NR943DAD); G1-G14 and G16 green on adf7939
- 2026-12-23 00:32 — G15 still open: the owner answered A, but the smoke run left no result file; asked again in 01MAG198DZ1JB17KYXHT6J5466
- 2026-12-23 00:59 — G15 run 1: the agent committed on its branch, but its start waited 2 minutes until its pane was opened; second run asked in 01MAG2VFBV1XY0QSDSACRG58TP
- 2026-12-23 01:09 — qa done: gate green
