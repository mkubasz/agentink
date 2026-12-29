# The levels — light, medium, high

How much of the flow a spec gets. `SKILL.md` has the table; this is how a level is
chosen, raised and lowered, and what each actor does differently at it.

The **kind** says where a spec enters (`change`, `fix`, `continue`); the **level**
says how heavy each step is. It is kept in the spec's frontmatter as `level:` and
written only by `set_level <level> "<who>: <why>"`, which adds the log line that
says who chose it. A spec with no `level:` line predates levels and runs `high`.

## Choosing

The level is how far a mistake would reach, never how many lines change.

| Level | Every line of this holds | Such as |
|---|---|---|
| `light` | one area (one guardrail file's paths); the files are known, or one search finds them; no choice that is expensive to reverse; no tripwire | a panel element that renders or behaves wrong, spacing, a colour, copy, a label, a missing empty state, a flaky test, a log line, one handler's validation, a page of docs |
| `medium` | decisions, inside boundaries that exist; at most two areas; a surface others call is only **added to** (a field, a parameter, an optional flag), with the contract regenerated | a new panel page or section over the API as it is, a filter end to end in one service, a refactor inside one crate, a CLI flag |
| `high` | a tripwire fires | below |

**The tripwires.** One is enough for `high`:

1. a surface somebody else calls is new, or changes or drops what callers rely on:
   a route's shape, a schema, an SDK name, a wire format;
2. stored data is migrated, rewritten or deleted;
3. sign-in, permissions, secrets, or who sees whose records;
4. money: a paid place, a rented machine, billing;
5. state that outlives a request: retries, queues, leases, a lifecycle (the plan's
   **Mechanism** would be anything but *none*);
6. more than two areas, or a boundary between areas moves;
7. rollout: CI, deploy, the cluster, a change that cannot be taken back by a revert;
8. a decision record already binds this, and the change amends it.

Unsure between `light` and `medium`: `medium`. Unsure whether a tripwire fires:
`medium`, and the first actor finds out. Raising is cheap, because the work done
carries over; a `light` that should have been `high` is what costs.

A brief that builds a point an accepted decision record names and the code does
not yet do fires tripwire 8 at open: building it settles what the record left
open, so the spec's own ADR amends it. UB-2 opened `medium` on ADR_0002 point 5;
three actors read "carries it out" as "does not amend", and ADR_0003 changed
points 2, 4 and 5.

A `fix` whose cause is behaviour a decision record or an owner's answer chose
fires tripwire 8 at open, even when a later record calls it a bug: before
`set_level light`, grep `docs/ADR` and the specs' contracts for the behaviour
the brief names as the cause. UB-37 opened `light` as "one function" on
ADR_0017's word "Błąd"; the behaviour was UB-20 Q91 A, and amending it took five
tasks.

A new network listener/transport or making a required contract field conditional
fires tripwire 1 (not `medium`'s "added to" an existing surface); answer each
tripwire yes/no and raise at analyst rather than hedging with "partial" or
"borderline" to defer to the architect (INK-3 opened `medium` and deferred 4
firing tripwires from analyst to architect).

A carry-over or catch-all fix ticket spanning more than two areas still fires
tripwire 6 even when each fault is small, and appending new scope to an open
backlog ticket requires re-checking its tripwires before analyst starts (INK-20
opened `medium` as "several areas, each fault small" and had to be raised to
`high`).

## Who chooses

1. **The owner**, with a bare word in `/spec`'s arguments, at open or at any time
   after: `/spec "…" light`, `/spec AW-50 high`. It is written
   `set_level <level> "owner: <their word>"` and it is the floor: an actor may
   raise it and nobody but the owner lowers it. The script refuses the rest.
2. **`/spec`**, when the owner gave none: it classifies the brief by the table
   above, as it classifies the kind, and says both in its first line with the
   reason: `set_level <level> "spec: <why>"`. A `fix` is `light` unless a
   tripwire is in the brief.
3. **The analyst** (medium, high) ends `## Work` with `**Level:** <level> —
   <why>`: the level as opened, or another, each tripwire answered in a word. **The
   architect** checks it once more against the plan, the tripwires and the caps,
   before the plan is handed on. At `light` the architect is the planner and does
   both. A change is `set_level <level> "<actor>: <why>"`, said in the line the
   actor's run ends with; it is not a question and does not stop the flow. The
   owner's next `/spec <ID> <level>` overrules it.
4. **The reviewer**, below `high`: a diff that trips a wire is a `blocks` whose
   settlement is a raise. It is handed this file and the spec's level for that.

An actor lowers a level only before the developer has started: a check withdrawn
from code already written is a check nobody ran.

## Raising

`set_level <higher> "<who>: <the tripwire or the cap>"`. What exists stands. The
steps that remain run at the new level, and the first of them is the one the lower
level left out for the actor that stands:

| Raised at | Because | Goes on as |
|---|---|---|
| the planner (`light`) | a tripwire, a third question, a fourth task or gate row, an ADR or an extra file is needed | the same architect, same note, at the new level: decision points, the hard critic, the ADR. `## Work`'s *Why* and *What is true* stand for the analyst's and the researcher's, and the architect fills the summary's `## Why` and `## What` and the spec's `## Summary` from them before the gate rows are held against `## What` |
| the planner or the architect | nobody can say why this is wanted or what done is | `bump analyst doing "raised to <level>: <why>"`, and the flow runs from the analyst |
| the developer or the reviewer | the diff reached a tripwire | the code stays as it is; `bump architect doing "raised to <level>: <why>"` and `reopen architect "raised to <level>"`, as a fix that is not a fix. The tasks it adds are read by a full review, not a delta (`references/build-cycle.md`) |

A raise to an actor whose note is finished is always the bump **and**
`reopen <actor> "<why>"`; without it `next_actor` passes that actor by. In
`session` mode a raise ends the run: the level that asked for the stop is the
new one.

## What changes with the level

**Runs** (`session` mode). A run ends where the context has grown enough to be
worth a compact, and at `light` that is nowhere:

| Level | Runs, each ending with the stop for a compact |
|---|---|
| `light` | one: planner → developer → the gate → close. It stops only for a question, a gate step the owner starts, or a stuck round |
| `medium` | four: analyst + researcher · architect · developer · qa + close |
| `high` | six: one per actor, then close |

Inside a run the next actor starts when the one before has written its feedback,
bumped and moved the card; the notes are still each actor's own. At `high`, a
green QA pass in `session` mode may proceed straight to `/spec-close` in the
same run (like `medium`) instead of forcing a sixth compact stop; for
single-owner local-only repos without shared rollout, prefer `medium` unless
the owner asks for `high` or a multi-round critic pass is needed. That preference
ends where the analyst already counts a plan at the `medium` cap with tripwires
firing: raise it there, because any answer can add the ninth task (INK-27 answered
tripwires 1, 5, 6 and 8 yes with eight tasks, stayed `medium` by this sentence, and
went to `high` through Q8 an hour later). In `subagents`
mode there are no compact stops at any level, and the level decides which agents
exist: at `light` a planner and a developer, with the gate and the close in the
manager's session.

**The critic's budget** on the three who think:

| Level | Hard passes |
|---|---|
| `light` | none. The plan is three tasks; the reviewer reads it with the diff, and *behaviour nobody specified* covers a plan that was wrong |
| `medium` | one, at the architect, before clarify, given all three notes. One more is bought by an answer that went against the recommendation or opened a decision point, or by a `blocks` still open, and it reads only what that changed |
| `high` | at each actor: one before clarify, then one after each round of the owner's answers, reading only what the answers changed — the loop as it always was |

At `light` and `medium`, past the budget, a finding that was fixed in the work is
not critiqued again, and nothing but the two conditions above buys a pass. A
question that a fix opens joins the next round to the owner with no critic first.

**No `assumed` without a reader.** The loop lets an actor write `assumed — <reason>`
because the hard critic reads every one as open. Where no hard pass follows a
clarify — at `light`, and at `medium` after its one pass — an actor writes none:
the choice is a question in that round. An owner's "you pick" is still
`assumed — user delegated, <date>`; it goes into the summary's `## Decisions`,
which the reviewer is handed, and the reviewer reads it as open. **What a pass returns.** Every `blocks`, always. At `medium` the hard critic
returns at most five `should`, the five that cost most if left, and three `note`;
at `high` it has no cap.

`high` keeps every pass on purpose: on AW-37 (34
tasks, 41 gate rows) the passes after the second and third owner rounds each found
a decision the owner had to take (D25–D28). That is what `high` is for, and why a
panel fix should not be one.

**Questions.** `light`: at most two, each a real decision with two defensible
answers; a third raises. `medium`: the decision points. Whether the plan stands and
who builds are not questions at `light` or `medium`: the answers to the decision
points are the approval, one implementer builds, and at `medium` in `subagents`
mode two do when the files are disjoint. An architect with no decision point then has *nothing
to ask* and the build starts. `high`: as the architect's brief says.

**The plan.** `light`: up to three tasks and three gate rows, no ADR, no extra
file, `**Mechanism:** none`. `medium`: up to eight tasks; the ADR when something is
expensive to reverse; the extra file when two build. `high`: no cap. A plan past
its cap is a raise, never a split into two specs to stay under it.

**The build cycle.** The same at every level — a proof seen red, one full review,
then delta reviews — with these differences:

| | `light` | `medium` | `high` |
|---|---|---|---|
| Rounds on one item before the owner hears | 2 | 3 | 3 |
| A full review of the final tree | never | never | when the fixes reached a file the first review's findings did not name |
| `/code-review` folded in | no | no | where the session offers it |
| The verification command whole (full suite, every e2e file) | once per spec, at the close (no checkpoint at `light`); where the hook's push hook runs it and the cycle pushes this branch, that run is the one; a branch the owner pushes, or none, gets the session's run | at the close, and a checkpoint every three committed tasks | at the close, and a checkpoint every three committed tasks |

**qa.** `light`: no agent and no run of its own, in either mode. The session, in
the developer's run, cites the rows the cycle ran green at the commit, runs the
rest, records the results; the owner's rows go to the owner as always. In
`session` mode qa is the session at `medium` and `high` too; in `subagents` mode
it is one agent at `medium`, and two at `high` when the rows split by place.

**The post-mortem.** `light`: none, unless the owner corrected the run, a
recommendation was overruled, or an item was red twice; then the session writes a
three-line entry itself, *Did not work*, *Decisions*, and at most one proposed
action. `medium`, `high`: the fresh agent, as `references/postmortem.md` says.

**The notes.** A note is as long as its level: `light` one screen a section;
`medium` and `high` as long as the citations need. At every level `## Work` holds
what was found with `path:line` and the lines of output that prove it, never a
whole log.

## Why these models

The table is in `SKILL.md`, *Who runs on what*. It was set on 2026-11-10 from the
per-effort results Anthropic published with Claude Sonnet 5.5 (2026-09-28): score
and cost per task on three coding benchmarks. The launch page shows them as
charts; the figures below are as two write-ups that read the charts give them,
and the two agree.

| Model, effort | Terminal-Bench 4.0 | CursorBench 4.0 | FrontierCode 1.1 |
|---|---|---|---|
| Sonnet 5.5, `medium` | 28.8% · $0.83 | 39.2% · $0.70 | 36.5% · $0.24 |
| Sonnet 5.5, `high` | 43.0% · $1.94 | 47.8% · $1.67 | 49.4% · $0.42 |
| Sonnet 5.5, `xhigh` | 61.5% · $5.30 | 53.1% · $3.88 | 52.1% · $1.59 |
| Opus 5.5, `low` | 38.5% · $1.29 | 43.7% · $1.17 | 47.3% · $0.40 |
| Opus 5.5, `medium` | 57.6% · $2.94 | 52.5% · $2.91 | 54.6% · $0.80 |
| Opus 5.5, `high` | 64.2% · $3.88 | 56.0% · $3.97 | 54.0% · $1.09 |
| Opus 5.5, `xhigh` | 66.4% · $7.35 | 56.0% · $6.98 | 51.4% · $2.25 |

What it says, and what the table took from it:

- **Analyst and Researcher default to a lighter tier (`sonnet` at `medium` or `carbon-medium`).** Framing problem/done criteria (`analyst`) and gathering `path:line` codebase citations (`researcher`) are bounded reading/summarizing tasks; burning top-tier coding Opus/Neon High on early discovery adds latency and cost without improving the architect's decision quality (`INK-4` and `INK-8` post-mortems, `docs/architecture/spec-flow-practices.md`). Projects can override any stage's `model`, `effort`, `default_level`, and `critic` declaratively in `.agentink/workflow.json` and `.agentink/spec-flow.yaml`.
- **The `light` builder is Sonnet at `high`, not `medium`.** `medium` loses 9 to
  14 points for about half the cost; that is a builder that buys review rounds.
  Sonnet at `high` costs 53 to 66% of Opus at `medium` and scores 5 to 15 points
  lower, which a three-task plan with a proof per task and an Opus reviewer can
  carry. Above `high` Sonnet stops being the cheap one: at `xhigh` it costs as
  much as Opus at `high` or more, and scores lower on all three; against Opus
  at `medium` it costs 1.3 to 2 times as much for +3.9, +0.6 and −2.5 points.
  So when a `light` builder proves too weak, the step up is Opus at `medium`,
  never Sonnet at `xhigh`.
- **The `medium` and `high` builder is Opus at `high`.** Over `medium` it gains
  3.5 to 6.6 points on two benchmarks for about a third more.
- **The builder is not `xhigh`.** Over `high` it costs 1.8 to 2.1 times as much
  for +2.2, 0.0 and −2.6 points. So at `high` the builder stays at `high`, and
  `xhigh` goes to the fix of an item that is red a second time: paying the higher
  effort only where the lower one failed held the pass rate for a little over
  half the cost in Anthropic's coding runs.
- **The reviewer is Opus, one step above the builder's effort where there is
  one** (`high` over Sonnet, `xhigh` over Opus at `high`). No published number
  measures a review: the benchmarks score building. This is the owner's choice
  (2026-11-10), resting on the rule that the reviewer is never weaker than the
  builder, and its cost is small beside the build because a review reads far more
  than it writes.

Read the table again when a model in it changes, or when a post-mortem shows a
level's builder losing rounds to the reviewer: effort names do not mean the same
amount of work from one model to the next. These are a vendor's benchmarks, not
this repository's tasks; the post-mortems are the measurement that counts here.

## What does not change

At every level: the owner decides and an `assumed` choice is asked before it is
built; a proof counts once seen red; a gate row is what a command printed; the
reviewer is a fresh agent that did not write the code; a paid or shared step is
the owner's; the commit is by path with the hooks on.
