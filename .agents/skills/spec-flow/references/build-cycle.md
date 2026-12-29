# The build cycle

The developer's critique and qa's work, run in rounds until everything holds.


The developer's critique and qa's work are one **cycle**, run by the session in
rounds until everything holds, and the user is asked only when a round is stuck.
It is the same at every level; what the level changes is named where it applies
(`references/levels.md`).

> **review + tests → fixes → delta review + tests → fixes → …**

The review and the tests of a round start **together**, on one tree: the session
takes `T=$(snap)` (`flow.sh`: the working tree as a tree object, untracked files
in it), re-reads the spec's **Goal Anchor** (the one-sentence goal, *Done* and
*Out* from `summary.md` `## Why` / `## What`) to keep the round from drifting out
of scope, starts the reviewer, and runs the tests while the reviewer reads. Nothing
edits the tree until both have reported; a mutation, which does edit it, waits for
the reviewer to return. The round's line names its tree. `snap` snaps `$REPO`, the checkout `flow.sh` was
sourced in: when the round's code sits in an integration worktree, take
`T=$(REPO=<wt> snap)`. Sourced in the main checkout, it snaps other sessions' files
and none of the spec's code (AW-79's round 1).

| Step | Who | What it is |
|---|---|---|
| review | the **reviewer**: a fresh balanced critic, new each round, on the model and effort the level gives (`SKILL.md`, *Who runs on what*) | **round 1, the full review**: the diff against the summary, the spec and the contract: correctness, the guardrails, modularity and the practices the area's `AGENT.md` names, a test that would pass with the change removed, anything generated and stale, anything secret; at `high`, `/code-review` folded in where the session offers it. **Every later round, the delta review**: `git diff <the tree before> <this tree>` and the round's findings — each finding closed or not, and what the fix broke in the lines it touched and their callers (`references/critic.md`) |
| tests | the session, by the hook's commands, while the reviewer reads | the proof of every touched task (the single-test command, one test by name, never a whole e2e file or the suite: those run once, at the spec's close, below), the pre-commit command (the linter and the hygiene the hook names), and the plan's gate rows whose place the session can start — the product running: `just dev`, Tilt, the e2e recipe, the panel. A proof counts once it has been **seen red**: a new test red before the code landed, or else one **mutation** — the smallest compiling break of the task's own code, the proof run, the break reverted — and the proof must fail on that task's assertion, not on a missing symbol. A proof of an order between threads or callbacks holds the racing step through the test's own hook or a latch, so that it is red on every run without the fix; a mutation red once by thread timing proves nothing (UB-21 task 74: red 3 of 11 until the upload was held through `beforeFileResponse`). The round's line carries each as `broke: <file:line> → FAILED` or `→ SURVIVED → proof rewritten`. A survivor is a line the proof does not read: make the proof read it and run the same mutation again, never widen the mutation until it fails (AW-79 widened `sso_stack.py:370` to `:372`, and the test still matches only the message). A proof that survives it again is a `blocks`. A reverted mutation is restored by content and then `touch`ed, with `cp -p` never used: it puts back the old mtime, cargo keeps the mutated binary, and every later verdict reads the mutation (AW-55's C1: two suites red on byte-identical sources). A forecast from a judged grid (acceptance, precision) is the fresh reviewer's blind count, the builder's beside it. A test that fails only sometimes is closed by its cause, shown in an instrumented failing run, never by a proof that forcing an order turns it red, and its round is green only after ten runs in a row of that test's file on the round's tree (the full suite's ten runs belong to the close): UB-4's round 6 called the UB-3 absence test's 1-in-5–7 failure a race in the test, red by order and green twice, and `just verify` failed it again until round 8's instrumentation found a livelock in UB-4's own `flush` |
| fixes | the developer — the session in `session` mode; in `subagents` mode its subagent, continued or started again from its note, or two in worktrees when the fixes split by file | every `blocks` and `should`, every failing proof, every red row; it writes what it changed under `## Work`. A finding the review has made before at another place is fixed for its kind: the developer searches every place the fault can occur, holds the rule at the boundary where there is one (one handler around a function's body, not one per call), and the round's line names the search |

**Why the delta.** A fresh reviewer handed the whole diff again does not check the
fix: it reviews again, and a careful reader always finds a sixth thing. AW-45's
slice 1 took seven such rounds, the `should` count falling 11, 3, 5, 3, 4, 1, and
its CI round drew one `should` on the same paragraph four times, worded
differently each time. The delta review keeps the fresh eye and takes away the
second first reading: it is given the two trees and the findings, it says of each
finding *closed* or *open* with `path:line`, and it reads the delta for what the
fix broke. It does not look for defects in code the delta left alone; one it sees
anyway is reported at its level, marked *outside the delta*. One **full review of
the final tree** follows the last green delta at `high`, when
`git diff --name-only <round 1's tree> <the last>` names a file that round 1's
findings did not; never at `light` or `medium`.

**When a later round is a full review.** A delta review checks a fix; it does not
read new behaviour against the decisions. So a round is a full review, by round
1's brief, of `git diff <the last tree a full review read> <this tree>` when it
lands a task no full review has read (a re-run after a raise, a reopened
decision, a fix that was not one, a red gate's `fix:` task), and of the whole
diff when the previous round's line names no tree: a cycle begun before trees
were recorded, or a tree a `git gc` pruned. That round counts as round 1 for
what follows.

A finding about the **wording** of the spec, the ADR or a note is a `note`, unless
the words promise a behaviour the code does not have. The session fixes a `note`
in the round it arrives, without a review of the fix.

Where the project guards its moves (`references/shell.md`, *Guarded moves*) a gate row
with a command runs as `agentink-cli check run <ID> <row>`, and the whole verification as
`agentink-cli check run <ID> gate`: the hub keeps the result with the code it ran on, and qa and
the bumps read it from there, not from the round's line.

There, each round's findings are handed over too, once its fixes are in:
`agentink-cli check review <ID> --round <n> --findings <file>`, where the file is
`{"scope": "full" | "delta", "model": "…", "findings": [{"id", "severity": "blocks" |
"should" | "note", "title", "where", "outcome": "fixed" | "accepted_risk" | "follow_up" |
"not_real" | "spec_conflict" | "open"}]}`. A round's file holds only the findings new in
that round, and `[]` when it found nothing. A finding still open is brought up to date by
sending its own round again, whole. The report on the closed spec counts from these files
what the reviews found, how much was right and which rows failed after a clean round; it
stops nothing, and a round nobody handed over is missing from it.

A round is **green** when the review returns no `blocks` and no `should`, every
proof and the pre-commit pass, and every local gate row shows what the plan said
it must. A row shows it when each clause of its Behaviour, for each thing the
clause names, is matched in the round line to the named test or the line of output
that proves it; a Command that runs a whole test file shows only that the file
passes, and a clause matched to nothing is a `should`. A review that returned
without its `Coverage:` line did not run and makes no round green: the reviewer is
started once more on the same tree (`references/critic.md`). A round whose findings hold
no behaviour defect, only a test gap it closes, a gap in a gate-only tool that only
a probe shows, or a rewording of the spec's own `## Plan` with the code diff, the
proofs and the verification unchanged, is the last: the session fixes them, logs
the rest as `follow-up:` in the round line, starts no further review and does not
ask the owner. The green round is followed by the hook's commit gate where it names one (e.g. a fast pre-commit/gate required before every commit), and then the developer's commit by path with the hooks on;
a slow full verification command (the full suite, every e2e file) is **not** run per
task or per commit unless the hook requires it. It runs at the close, on the final tree (qa's first step, before
`/spec-close`), and as a **checkpoint every three committed tasks** (the hook may name
another number): on the third task's commit, in a separate checkout, beside the next
task's build and never blocking it; a red checkpoint is a round on the task it points
at (owner, UB-28, 2026-12-10: full tests only at the close, or every few tasks). A
task's commit carries its proofs, run by name, and the pre-commit/commit gate;
the commit itself proves the pre-commit. The close's whole run counts only if
every new file was in the index when it started (`git add -N <files>`: a check
that lists tracked files passes over the rest; in `subagents` mode the session runs
it, before its verification run, and a developer subagent leaves the shared index
alone) and nothing but the spec was
edited after it ended. A late fix, a `note` included, means the run again. The
round's line names the log and when it ended. A row whose place is the user's —
paid, shared — is not in the cycle: it is qa's question after the commit.

## Evidence for live gate failures

Before a live run, configure bounded logs for the owned components and probes.
Keep startup and error events in the hook's private evidence directory, outside
anything teardown removes. Record the run, component, phase, time and outcome;
include a correlation ID when available. At a health check, distinguish transport
errors and timeouts from a non-success HTTP status or an invalid response. Do
not discard the only error stream unless a safe diagnostic record replaces it.
Cap the evidence and retain it on failure, including failed startup and cleanup.
Use structured fields or sanitized logs; never retain credentials, environment
dumps, request or response bodies, or source data as diagnostics.

If a run reports only a generic wrapper code or omits the implicated service's
logs, say what is missing and keep the original result. Before another live
attempt, extend logging at that boundary and prove with a controlled failure
that the new evidence distinguishes the plausible causes and survives teardown.
For example, AW-55's `datafusion-health-http` alone could not distinguish a failed
connection from a non-200 response. Record the diagnostic change and evidence
path in the round. This does not turn an unrun gate green or extend its launch
authorization.

The cycle has **two tiers, in order**. *Local* first, as above, until green and
committed. Then *CI/CD*: before each push the developer runs `git merge main` into the spec
branch, a conflict being a round; then it pushes the branch it is on and watches the
pipeline the hook names; a red job is a round — fix, commit, push — under the same
cap. **On a host** (`FLOW_MODE=folder`, INK-19) there is no CI tier: `main` comes in
by `agentink-cli host merge-main`, never `git merge`, and nothing is pushed; the spec and the
extra file are never staged, the hub keeps them. A push to a branch that deploys (the hook says which) is the owner's: the
cycle prepares it and asks. At `light`, where the hook's push hook runs the
verification command and the cycle itself pushes this branch, that run is the one:
the session does not run it whole before the commit as well. A branch the owner
pushes, or one with no remote, gets the session's one run at the close as at
every other level. A finding, a proof, a row or a job still red after
three rounds, or anything the developer cannot fix, is a question for the user with
the attempts: the cycle never loops on what it cannot fix.
A local row on a stack the session owns needs no permission beyond the plan's; the
owner is asked only for what the hook keeps theirs (paid, cluster, deploy, a push to
main, sudo). A question never carries a time window or attempt count the session set
itself, and never asks to renew one (AW-46's QG11 chain: nine answers in 21 hours).
At `light` the cap is two rounds, and the question carries the option of raising the level. At `high`, in
`subagents` mode, the fix of an item red a second time is given to a builder at
`xhigh` (`references/levels.md`, *Why these models*). A task or slice whose third
delta round still returns a new `should`, not one reopened, goes to the owner the
same way: one more round, or the fix with its test and no further review. AW-37's
integration slices ran to ten delta rounds, each finding something new, until the
owner stopped them ("koniec wiecej review"). That answer covers the item it was
asked on: a fix qa sends back later, or a task added after the answer, starts with a
review of its own diff. AW-76's P17, a new "Save to my folder" control, went in
unreviewed under Q46 A, and qa round 3 found its focus falling to `body`, hence P18.
Each round is one dated line in the developer's note under `## Critique`, written
with `section_line "$(note developer)" Critique "round n: …"` so the time is the
script's, never typed —
*round n (full | delta), tree <sha>: <findings> · <proofs> · <rows>* — so the
post-mortem can read what was hard, and the next reviewer which tree came before. A finding refused in a round stays in that line with its kind and evidence
(`SKILL.md`, *Critique*), so the next reviewer, fresh, reads it and does not raise
it again.

qa, after the commit, records the gate rows in the spec; at `light` that is the
session, in the same run, with no agent. A local row the cycle ran
green at this very commit is cited from the round, not run again; a row the commit
has moved since runs again; the user's rows are handed over as the loop says.

