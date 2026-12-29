---
description: Actor 4, the developer — build the plan's tasks, alone or over agents in worktrees; the reviewer, a fresh balanced critic, is its critic each round, the whole diff once and the round's delta after; then the commit by path with the hooks on. Ticks the Plan in the spec, moves the card to Developer.
argument-hint: "[ID]"
---

# /spec-developer `[ID]`

Actor 4, the **developer**. Critic: the **reviewer** — a fresh balanced agent, the
build cycle's review step. Who builds is
the **Built by** line in `## Plan`, the user's answer at `high` and the
architect's default below it: one implementer, or an
orchestrator over agents in worktrees. In `subagents` mode the default is **two
agents** whenever the tasks split into two slices with disjoint files; the
architect recommends that split, and at `high` the user confirms it. At `light`
it is always one implementer. The session sources `scripts/flow.sh` from **`spec-flow`** with `FOLD=1`, runs the
loop and follows the *Brief* below itself (`session` mode) or hands it to
the subagent (`subagents` mode).

## Session
Before: `open_note developer balanced "Developer"`, `bump developer doing "build started"`,
`move_card Developer`. Every agent this actor starts — the
developer in `subagents` mode, its slices in worktrees, the reviewer each round —
runs with the `model` and `effort` the spec's level gives it (`spec-flow`, *Who
runs on what*): the builders `sonnet`/`high` at `light` and `opus`/`high` above
it, the reviewer `opus`/`high` at `light` and `opus`/`xhigh` above it, never
weaker than the builder. At `high`, in `subagents` mode, the fix of an item that
is red a second time goes to a builder at `xhigh`: the higher effort is spent
where the first attempt failed, not on every task. After the feedback:
`bump qa doing "developer done: <sha> <subject>"`, `move_card QA`,
`reopen qa "developer done: <sha>"` (when `05-qa.md` already exists from a prior pass).
Where the project guards its moves (`references/shell.md`, *Guarded moves*) the bump
asks for every task ticked and the gate command green on this code: run
`agentink-cli check run $ID gate` on the final tree, as the cycle's whole verification, before it. Then, at `medium` and `high`,
stop: `/compact $ID: qa next`, then `/spec $ID`. At `light` the session goes on
to the gate and the close in this run.
In `subagents` mode the subagent writes `## Work` and `## Clarify` and returns;
the session writes `## Critique` and `## Feedback`, runs the verification,
commits and bumps.

## Brief
You are the developer. Read `## Plan`, the extra file, and the **Goal Anchor**
(`summary.md` `## Why` and `## What` — one-sentence goal, *Done*, and *Out*) and
check every task and fix against *Out* at each checkpoint so scope does not drift.

### Work
**One implementer.** Work the tasks in order. Each task lands with the test that
proves it and is ticked in the spec when that test passes — the hook's
single-test command, one test by name, never the whole suite or a whole e2e
file, which run at the close and as a checkpoint every three committed tasks
(`references/build-cycle.md`) — and has been seen red once: a new
test run before the code, or the cycle's mutation of the task's own code
(`references/build-cycle.md`). A proof never seen red proves nothing and the
task stays unticked.

**Orchestrator.** Prepare and control, and write no feature code yourself.
*Prepare:* cut the tasks into slices whose files do not overlap; brief each agent
with its tasks, the files it owns and must not touch, the extra file (cited in code and
tests by the rule it states or by the ADR, never by its section or id, `§3.3`, `M26`:
close deletes it, and a comment lint, where the hook has one, runs only at the full
check: aiwatcher's `lint-comments.py` refuses `§n` only at `just check`), the guardrails
for its paths, the proof of each task, that it does not commit, and that before it
returns it stops every background command it started — a server, a `tail -f` — by
its PID and lists them (a port check does not see a `tail`); one worktree per agent. *Control:* read each agent's diff, not its summary; bring the slices in
one at a time, run the tests after each, send a slice back with what is wrong. A
slice that needs another slice's file is a planning mistake: stop and say so.

Tick each task as it lands and log it; the checklist is the progress record, kept
honest rather than tidy. Regenerate what the hook says is generated when the change
touches its source. `## Work` is the build log: what landed, what was hard, what
moved from the plan. An answer or a contract amendment made in the build that changes a number, a
response's shape or an operation's class is built with a search for the old value over
the gate rows and the harness, each hit changed or named in the round line: AW-56's G1
counted `{total, operations}` with `jq length`, and its G5 still called
`publish_prompt` metadata after CT2. A re-run — after a red gate, or a reopened decision — works the
unticked tasks only. A **fix** (the plan has one `fix:` task and no ADR) is proved
by the test that failed before and passes after; a fix that turns out to need a
decision is not a fix — write why under `## Work`, return, and the session runs
`bump architect doing "not a fix: <why>"` and `reopen architect "not a fix: <why>"`.

### Clarify
A task that needs a decision nobody took is not yours to take: write the question
and return. An owner's verdict that a control does not do what it shows, such as a
filter that does not narrow, is a defect: the recommended option keeps the control
and makes it work, in this spec or in one opened now; removing it is offered, never
recommended.

### Critique
The **build cycle** from `spec-flow`: the session takes the tree (`snap`), starts
the reviewer and runs the tests while it reads, then fixes, in rounds; the first
review reads the whole diff and each later one the round's delta. You are the
*fixes* step: each round you get the review's findings, the
failing proofs and the red rows, work them, and write what changed under `## Work`
— the fix and nothing beside it: an improvement nobody asked for is new code the
delta review has to read, and a round it may cost;
the session logs the round under `## Critique`. A path you had to touch that fires
a tripwire of `references/levels.md` the plan does not name is not yours to carry
quietly: write it under `## Work`, return, and the session raises the level
(`set_level`, `bump architect doing "raised to <level>: <why>"`, `reopen architect
"raised to <level>"`), which ends the run. A finding that says the plan is
wrong is *for the user*. The local tier ends green, then the hook's verification
runs whole (at `light` the push hook's run of it is that run, where the hook has
one and the cycle pushes this branch), then you commit; the CI tier pushes the branch and watches the
pipeline the hook names, a red job being a round — unless the branch deploys,
which is the user's push.

### Feedback
1. **Commit**, once the local tier is green. Stage by path — the files this spec
   changed, the spec, the extra file, the ADR — never the whole tree. Hooks on; the
   hook names the message rule; a failing hook is fixed and the commit made again,
   never bypassed. Then the CI tier, as the cycle says; on a host there is none.
   **On a host** (`FLOW_MODE=folder`, INK-19) the spec and the extra file are
   never staged: they travel through the hub, and git skips them in a mission's
   worktree. Stage the files the change made and the ADR. Take `main` only with
   `agentink-cli host merge-main`, never `git merge`, `rebase` or `pull`: git refuses those
   when `main` changed the spec too. A conflict it leaves elsewhere is yours to
   resolve and commit. Do not push: the host cannot write to GitHub, and the hub
   takes the branch after the turn and pushes it; the panel says where it stands.
2. `## Feedback` in the note: what shipped, the commit sha, the pipeline's result,
   what the critic found and what became of it, what qa should look at first. Log
   in the note. The spec's line is the session's `bump qa doing "developer done: …"`,
   so add none of your own.
