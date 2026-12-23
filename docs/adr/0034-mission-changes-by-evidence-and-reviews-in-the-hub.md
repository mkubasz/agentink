# 0034 — A mission's changes are named by evidence, and its review is kept in the hub

- **Status:** accepted (2026-12-23, INK-27 gate rows G1 to G16 green on `1fb5fc0`, G15 on `0c8adf7`)
- **Date:** 2026-12-22
- **Spec:** [INK-27](../specs/archive/INK-27-mission-isolation-change-review-and-verification.md) · **Decision point:** Q4 (changes the second half of INK-17 D12; carries out INK-13 D1 and D3)

## Context
The Changes tab compares a file with the mission's start only when a hook
recorded the agent editing it. Agents now write files through the shell, which
the hooks do not recognise, so a mission that committed 53 files showed four
files of other people. INK-17 D12 (owner, 2026-12-19) shows the agent's files
since the start and foreign files only while they are uncommitted, so work the
hub fails to recognise disappears once it is committed.

A commit alone does not say who wrote a file. Of 46 commits made in this
repository's folder since 2026-12-16, 32 match a `git commit` command of exactly
one mission; 14 match none, and at least three of those hold files that missions
wrote and the owner committed.

Line comments live in the page's memory and are lost on reload. "Finish review"
(INK-13 D1) exists only as a prototype.

## Decision
- The hub records the commit a mission starts from and the one it ends at. After
  the end, the list of files and their groups no longer change.
- A path is the mission's when there is **evidence**: its file tool wrote it, a
  commit made during its command holds it, or the file's modification time falls
  inside its shell command. Evidence is recorded at the start, at the end of each
  turn and at the end of the mission, and is never withdrawn.
- Two missions that fit equally give no evidence. The hub does not guess.
- In a directory made for one mission (ADR 0033) every change is that mission's,
  also one that no evidence explains.
- The tab shows two groups: "Ta misja" and, collapsed, "Inne od startu", where
  each file says why it is there. This replaces the second half of D12.
- Reading the diff runs no program that the repository configures and does not
  write to the repository.
- Comments and verdicts are events on a `review/<id>` subject. Only the panel's
  HTTP listener writes them, behind `LocalLaunchGuard`, as with the module map
  (ADR 0021). The socket and `ink review show` only read.
- The agent receives the review's id and a command, never the text.

## Alternatives
- **Keep D12 with the new evidence (Q4 B).** The shortest list, but a file with
  no evidence still disappears once somebody commits it.
- **One list of everything since the start (Q4 C).** Needs no evidence, and mixes
  the work of everybody who shares the folder.
- **The shorter command wins a tie.** Tried on today's files: it gave
  `styles/04-missions-inbox.css` to the wrong mission.
- **Comments in a file in the repository.** They would travel with the code, but
  the agent under review could edit them.

## Consequences
- A wrong match moves a file between two visible groups; it hides nothing.
- A file the owner saves while a mission's command runs counts as the mission's.
  Commands of up to ten minutes run for about 10% of a mission's time.
- Files of overlapping commands land in "Inne od startu": 5 of 20 on the day of
  the measurement. A worktree (ADR 0033) removes the question.
- Missions from before this change have no recorded start and keep the old
  comparison, which the tab says.
- The new event types stay readable for as long as the log does.
- The guard checks the address and the origin, not who is calling, as in
  ADR 0021.
- When git does not finish the first look in 2 s in a repository without a commit,
  the list may be incomplete and nothing says so.
- Verified at the gate: rows G1 to G8 of INK-27.
