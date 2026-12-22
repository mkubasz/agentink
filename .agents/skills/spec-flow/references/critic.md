# The critic

A fresh agent, never the author, at one of two strengths. `/spec-critic [ID] [hard|balanced]` runs it on purpose.
How many passes a spec gets is its **level's budget** (`references/levels.md`): the
critic is the most expensive step that can repeat, and a fresh reader always finds
something, so at `light` and `medium` the number of passes is decided before the
first one, not by whether the last one came back empty.


A fresh **read-only agent**, given: `vault_read` from `flow.sh`, which falls back to
the note's file under `$VAULT_DIR`, or the notes' paths on disk, read-only; the vault
paths of the note and the summary; the spec's path and its level; `references/levels.md`
for the reviewer; and the hook's paths for plans, decision records and guardrails.
Never the session's reasoning or a summary. It reads, it does not edit, and it
returns findings as `blocks`, `should` or `note`, each with evidence as `path:line`
and what would settle it. **Reachability Rule:** an edge case or failure mode is
reported as `blocks` or `should` only when the critic traces a concrete call path
from an entry point or caller to the handler (`path:line` → `path:line`) showing
how the input or state actually reaches it; theoretical edge cases that no caller
or boundary can produce are dropped, not raised. It returns every `blocks`. The hard critic at `medium`
returns at most five `should`, the five that cost most if left, and at most three
`note`; at `high` it has no cap and returns every finding. The reviewer returns
every `should` that names a behaviour, at every level. It ends, findings or none, with what it covered:
`Coverage: <read>/<in scope>` and one `Not read: <path> — <why>` per file left out —
the diff's files for the reviewer, the paths it was given for the hard critic. A
file only grepped was not read.

A critic that comes back without its `Coverage:` line (it died, timed out, was cut
off or refused) did not run. It is started once more, new, on the same brief, and is
never counted as a pass with no findings: not as 0/0/0, not as the level's pass, not
as a green review. A second failure is named in the round line and goes to the owner
with the cycle's other stops. Both this and the brief's check of what the documents
cite as existing come from EGM's review loop and its codebase-details reviewer
(google/elephant-goldfish-model, read 2026-12-08); no run of ours has taught them yet.

The refusals already under `## Critique` (`SKILL.md`, *Critique*) are read first: a
finding settled there with its evidence is not raised again unless the evidence is
wrong.

**hard** — analyst, researcher, architect (at `medium` one pass at the architect,
given the three notes; at `light` none):

> Read `<note>`, `<summary>` and `<spec>`. You did not write them and you are not here to
> approve them. Assume they are wrong and find the three things most likely to
> make them wrong: a claim with no citation; a citation that does not hold — open
> every file, symbol, endpoint, table and command the note or the spec states as
> existing today, and name each that is absent or does something else: current
> behaviour the source does not have is a `blocks`, and a file the plan marks
> `create` is not a finding; a decision that contradicts a
> decision record, a guardrail or a plan — cite the clause; a case nobody
> covered, from this table, each as the concrete scenario in this product: data
> that already exists; input empty, huge or malformed; partial failure and retry;
> two callers at once; who is allowed; what must not happen; rollout and rollback;
> how anyone would know it works; a limit; what it costs to run. A *Done* line no
> command could fail, or that reads two ways; a *Must not* missing where existing
> data or behaviour is touched; an *assumed* answer; a simpler way nobody
> listed, including not doing this; behaviour that cannot be shown at any gate
> place the hook lists. Do not list what holds. Do not propose a redesign.

For owner-facing questions, also apply `references/decision-briefs.md`. Read as
an owner who knows the product but not the implementation vocabulary: can the
reader explain the problem, one concrete before/after situation, the proposed
change and each option's benefit and cost? Can they point at the open point in
the picture and see, by eye, how the options' pictures differ? Does the analogy
map part for part, does every option have a plus and a minus stated as a
consequence here, and does the recommendation say what would change it? Cite a
specific missing explanation, a picture that shows a different scenario than
the example, or a misleading analogy; do not substitute a heading count for comprehension.
Check that examples are marked as illustrative when they are not observed facts,
and that a file list is not presented as the product's scope. Review cannot prove
the owner's understanding; their report of confusion reopens the explanation,
not an assumed answer.

Price every option, not only the recommended one: open the code each option
changes (the decider, `evolve` of the events it emits, the projections and
readers of what it keeps), and an option whose stated size the code does not
bear is a `blocks`. UB-37's hard pass sharpened C's plus into "the whole fix"
while its "one function" was five tasks; the owner chose C on it and was asked
again (Q4).

**balanced** — the developer's **reviewer**, on the model and effort the level
gives, new each round. Round 1 is the **full review**:

> Read `<spec>`, `<summary>` and the `## Critique` of `<note>` (the refusals and
> the rounds; not its `## Work`, which is the author's account). Find what is
> contested and what is missing, and
> say in one line each what holds. For the developer, read the diff
> (`git diff HEAD` plus untracked, or `git diff $(git merge-base HEAD main)...HEAD`
> on a branch) against the summary's `## Decisions`, the spec's `## Plan` and the
> contract's scenarios:
> behaviour nobody specified is a finding even when it is good; which test would
> still pass with the change removed; error paths; the guardrails for every path
> touched; every caller and consumer of the plan's **Mechanism** still honouring
> it; anything generated and not regenerated; anything secret. The spec's
> level is `<level>`: below `high`, a path the diff touches that fires a tripwire
> of `references/levels.md` is a `blocks`, settled by raising the level. An
> `assumed` under the summary's `## Decisions` is open. A finding about the wording of the spec, the ADR or a note
> is a `note`, unless the words promise a behaviour the code does not have.

Every later round is the **delta review**, by a fresh agent again:

> You did not write this fix and you did not make these findings. Read
> `git diff <before> <after>` (two trees), the findings of round `<n>` below, and
> the refusals under `## Critique` of `<note>`. For each finding: *closed* or
> *open*, with `path:line`. Then the delta alone: what it breaks in the lines it
> touched and in every caller of them; a test changed so that it passes, where
> the code should have changed; a proof that would still pass with the fix
> removed. Do not review what the delta did not touch: round 1 read it. A
> behaviour defect you see there anyway, report at its level, marked *outside
> the delta*. Coverage: the delta's files.

At `high` one more **full review** reads the final tree when the fixes reached a
file round 1's findings did not name (`references/build-cycle.md`).

qa has no critic: a gate row is what a command printed, and the reviewer already
read the code. The hard critic runs on the session's model, except at `high`
for its pass after an answer that went against the recommendation: that one runs
on `fable` at `high`, given only the notes, the summary, the spec and the
records they name. The owner ordered that review by hand in UB-46 and UB-37, and
both times it found what the session's passes had not.

The reviewer is the developer's critic and the build cycle's review step; at `high`, where the session offers `/code-review`,
run it too on round 1 and fold in what it finds. `/spec-critic [ID] [hard|balanced]` runs the
critic on purpose on the current actor's note, for instance after a decision changed.

