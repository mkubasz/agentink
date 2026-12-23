# 0033 — One mission per folder, and a worktree when the owner asks for one

- **Status:** accepted (2026-12-23, INK-27 gate rows G1 to G16 green on `adf7939`, G15 on `91e5b27`)
- **Date:** 2026-12-22
- **Spec:** [INK-27](../specs/archive/INK-27-mission-isolation-change-review-and-verification.md) · **Decision point:** Q1, Q2, Q5

## Context
Missions of one project run in its registered folder under one global limit
(`internal/agents/dispatchmission/queue.go`). In agentink 31 of 44 missions had
their window open at the same time as another one, so two agents can write the
same file.

A mission does not end when the agent stops working. Of 38 ended hub missions 36
had been idle before their window was closed, half of them for over 9 minutes.

A worktree separates files, but starts without installed dependencies and without
the owner's uncommitted changes, and has to be merged and removed later:
unbrainrot-app holds 47 leftover worktrees and aiwatcher 25. ADR 0022 uses one
worktree per spec on rented machines, because git does not check out one branch
in two directories.

A mission that leads a spec writes to `docs/specs/`. The hub reads specs from the
registered folder and writes the owner's answers there.

After a restart with launching on, the hub marks every waiting mission as failed
(`internal/agents/watchmissions/worker.go:192`), and also a running one after a
single failed question to Rex (`:155`). With launching off they stay waiting and
nobody can stop them.

## Decision
- One mission that the hub launched works in a project folder at a time. The next
  one waits. A mission for another folder overtakes it.
- The owner can start it anyway (`share_folder`) or in its own directory. The same
  rule and the same override hold for reopening an ended mission.
- A folder is free when the end of its mission is confirmed, not when the hub lost
  sight of it. Rex confirms it, or the owner does with "Zwolnij folder". Until then
  the next mission waits and the lost one cannot be reopened.
- A worktree is the owner's choice at launch. The panel ticks the box when
  somebody already works in the folder (Q1 A).
- The directory is `<project>/.agentink/worktrees/<mission>`, the branch
  `agentink/<mission>`. Only the owner removes it, with a button, and the hub
  refuses when work would be lost. It never merges or pushes.
- Waiting missions survive a restart: the hub rebuilds the queue from the event
  log. The owner asked for the states to be kept in DuckDB so that they can be
  restored; its `missions` table holds them already, as a copy that is rebuilt
  from the log at every start (ADR 0012). Nothing restored starts before Rex has
  answered once and the listeners are bound. A lock on the data directory keeps
  a second hub from starting the same missions.
- A mission that leads a spec gets no worktree yet. The owner chose to lift this
  (Q5 B) by teaching the spec flow to write to the main folder: INK-29.

```mermaid
flowchart LR
  L[Launch] --> F{Folder taken?}
  F -- no --> A[Agent works]
  F -- wait --> Q[Queue] --> A
  F -- start anyway --> A
  F -- own directory --> W[Worktree and branch] --> A
  A --> E{End confirmed?}
  E -- by Rex or the owner --> N[Folder free, next mission starts]
  E -- no --> H[Folder held]
```

## Alternatives
- **A worktree for every mission (Q1 B).** No box to remember, but each mission
  starts without dependencies and leaves a branch to merge.
- **Start at once with a warning (Q2 B).** Nothing waits; files are still
  overwritten when the warning is missed.
- **Specs in a worktree at the owner's risk (Q5 C).** Two versions of one spec,
  while the board stands still.
- **DuckDB as the source for the queue.** It would make a disposable index durable
  and reverse ADR 0012, for data the log already holds.
- **Search Rex for a lost pane.** `FindPane` does that for hosts, in the session with
  the hub's label. Rex tells every agent to rename its session, so here it would
  answer "none" beside a live agent.

## Consequences
- An idle mission holds its folder until its window is closed. Accepting a review
  closes it by default.
- A session opened by hand in a terminal does not hold the folder: the hub cannot
  tell when it is over.
- Waiting missions can start right after `inkd` starts, without a click, also when
  launching was off for a long time. The card shows them and "Zatrzymaj" works.
- A mission that was starting when the hub stopped still ends as failed, because
  its agent may already be running. It holds the folder until the owner releases
  it; INK-25 will adopt or close such a pane.
- After Rex itself restarts, an empty shell can look like a live agent. The folder
  stays held until the owner releases it.
- An unconfirmed mission does not count in the global limit, as today.
- A session with an unconfirmed end that is resumed outside Rex becomes a terminal
  session: it holds no folder, and nobody asks about its old pane again. A shell
  left in that pane is the owner's to close.
- A terminal session whose stop Rex refused shows "Zwolnij folder" too, though it
  holds none: there the button only lets the owner reopen it.
- Scouts start outside this rule, and a reopened mission goes before those that
  wait: the owner asked for it by hand.
- A "Single Mission" that is asked for a spec in plain words, without `/spec`, can
  still get a worktree and write the spec there.
- Until INK-29 closes, no mission of unbrainrot-app so far could have had its own
  directory: all 8 ran the spec flow.
- "Zwolnij folder" while Rex is still silent starts the next mission at once, and it
  fails with Rex's error. Only missions restored after a restart wait for Rex.
- The hub refuses to remove a worktree whose branch was squash-merged, that holds
  submodules or that was moved by hand: it cannot tell that nothing is lost.
- An agent's own tools may write to its worktree. Serena makes `.serena/` there; a
  project that does not ignore it cannot remove the worktree with the button until
  those files are gone.
- Verified at the gate: rows G9 to G16 of INK-27, G15 with a real Claude mission.
