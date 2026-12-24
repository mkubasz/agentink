# Formats — the note, the index, the summary, the spec

What each file in the two places looks like. The shell that writes them is `scripts/flow.sh`; the loop that fills them is in `SKILL.md`.

## An actor note

```markdown
---
ticket: AW-28
actor: architect              # analyst|researcher|architect|developer|qa
critic: hard                  # hard|balanced|none (qa)
---
`#spec/AW-28` · `#actor/architect`

# Architect — how

## Work
## Clarify
## Critique
## Feedback
## Log
```

The four sections are the loop, in order; qa's note has no `## Critique`, and a
note whose level gives it no critic pass holds *critique: none at <level>* there.
A `light` spec has three notes: the architect's, as planner, the developer's and
qa's. The note's `## Log` says which steps
ended (*work written*, *clarify answered*, *critique settled*, *feedback written*);
a re-run continues at the first step whose line is missing, so a stop at clarify
resumes at clarify.

## The index

```markdown
---
id: AW-28
title: Managed run retention window
step: architect               # analyst|researcher|architect|developer|qa|done
status: blocked               # todo|doing|blocked|done
mode: session                 # session|subagents
branch: feature/retention
repo: aiwatcher
spec: docs/specs/AW-28-managed-run-retention-window.md
created: 2026-10-12
updated: 2026-10-13
tags: [spec/AW-28, step/architect, branch/feature-retention, status/blocked]
---
<!-- spec-card -->
`#spec/AW-28` · `#step/architect` · `#branch/feature-retention` · repo `aiwatcher`

# AW-28 — Managed run retention window

- [[summary]] · [[01-analyst]] · [[02-researcher]] · [[03-architect]] · [[04-developer]] · [[05-qa]] · [[postmortem]]
- spec: `docs/specs/AW-28-managed-run-retention-window.md`

## Log
```

## The summary

The owner's page. Every section is short and in plain words; the long form is in
the actor's note. Each actor fills its own sections and leaves the others; `bump`
rewrites *Where it stands*. `## Decisions` takes every answered question, whichever
actor asked it (a developer's QD, qa's QA-Q), a line each, written when the answer
is recorded.

````markdown
# AW-28 — Managed run retention window

## Where it stands
architect · blocked — 3 decisions waiting on the owner (2026-10-13 14:02)

## Why
<analyst: the problem, for whom, what done looks like — three lines>

## What
<analyst: what is delivered, what is out — then the researcher's *Constraints*:
what binds it, what already exists>

## How
<architect: one paragraph — what this change does and where it plugs into the existing user/business flow of the product>

```mermaid
flowchart LR
  <the process this change implements — the flow of the thing, not of the work>
```

## Decisions
- **D1 — <the question>** → **A, <option>** — <owner, 2026-10-13>
  - for: <…> · against: <…>
  - lost: B — <why>
- ADR: [ADR_0065](../ADR/ADR_0065.md) — proposed
````

## Clarify questions

The question and answer markers remain the same. Between `### Q<n>.` and its
options, write the brief: where the decision sits, the owner's earlier answers
it rests on, today's problem, an analogy, a small example, its ASCII picture and
the same picture under each option. Each option has a _Plus_ and a _Minus_ line,
the recommended one first; a `**Recommendation:**` paragraph (the letter, the
reason, what would change it, the way back) sits between the options and the
answer line. See [decision-briefs.md](decision-briefs.md) for the parts, a
complete example, and the structured YAML Decision Pack format
(`contracts/decision-pack.schema.json`) used to render voice/e-ink booklets.
A compressed A/B table is a recap, not the question itself.

## The repository layout

```
docs/specs/
├── README.md                  # what this folder is + the project hook
├── <ID>-<slug>.md             # the spec: the plan and the log while open, the final record after
└── <ID>-<slug>.contract.md    # optional, and only while the change is being built
```

The **extra file** is one of two, never both: `.contract.md` when the change has a
surface somebody else calls, or `.architecture.md` when it moves a boundary. The
architect writes it, the developer builds against it, close deletes it.

## The spec

Frontmatter is written once by `/spec-new`; `step`, `status`, `updated` and `tags`
are the fields a later actor rewrites, `mode` the one `/spec <ID> subagents`
or `/spec <ID> session` rewrites, and `level` the one `set_level` rewrites, each
time with a log line that says who and why:
`- 2026-10-12 10:01 — level medium — spec: a new filter in one service, no tripwire`.

```markdown
---
id: AW-28
title: Managed run retention window
step: architect
status: blocked
mode: session
level: medium                 # light|medium|high; no line: the spec predates levels and runs high
branch: feature/retention
repo: aiwatcher
vault: Tickets/AW-28-managed-run-retention-window
created: 2026-10-12
updated: 2026-10-13
tags: [spec/AW-28, step/architect, branch/feature-retention, status/blocked]
---
<!-- spec-card -->

# AW-28 — Managed run retention window

## Summary
<analyst: one or two lines — what this delivers, and why>

## Plan
**Delivers:** `docs/plans/<plan>.md` §<item> · **Built by:** <one implementer | orchestrator over n> · **Extra file:** <contract | architecture | none> · **ADR:** [ADR_0065](../ADR/ADR_0065.md) proposed | none
**Mechanism:** <who retries, who buffers failures, what state outlives a request — the contract the change leans on outside its own lines> | none

- [ ] 1. <task> — D1 · proved by `<test>`
- [ ] 2. <task> — D2 · proved by `<test>`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | <what a user of the product sees> | <a place from the hook> | `<command>` | — |

## Log
- 2026-10-12 10:00 — spec opened on `feature/retention`
```

A row has an id of its own, never `gate` or `plan`. *Where* starts with the place:
the text before the first comma. *Command* is one command in backticks and nothing
else, with a `|` written `\|`, or it starts with `by hand`. A task ends in `proved
by` and one or more commands, each in backticks; the decisions it names are in the
spec's `## Decisions`. A red row that goes back to the developer is a task without
a number: `- [ ] fix: G1 — <what was red>`, proved by that row.

The architect writes `## Plan`, the developer ticks the tasks, qa fills *Result*
with what the command printed. When the owner cuts or replaces the plan mid-run,
the actor that takes the answer restates `## Plan`, its gate rows and the extra
file to the new scope in that round. What was superseded (tasks, rows and their
status) moves to `history.md` in the ticket folder, with one line in the spec
pointing there. The spec shows only the work in hand. At close `## Plan` becomes `## Shipped` and the
decisions come in as a line each: that is the final record, about forty lines.

## A plan's queue

A plan under the hook's plans may hold one queue, and `/spec <plan file>` works
through it in order:

```markdown
<!-- spec-queue -->
1. AW-69 — the agent team (M0, M1, M4)
2. AW-70 — the model relay (M2, M3)
3. Record act 1 on the data VPS — M5; needs AW-69 and AW-70 closed
```

The marker line, then one numbered list with no blank line inside it; a line
indented under an entry belongs to it. An entry that starts with an ID is that
spec. Any other entry is a brief nobody opened: its title is the text before the
first ` — `, written as the spec's title will be, and the rest is a note for the
analyst. `/spec` opens it when the queue reaches it and writes the ID in front
(`queue_claim`). An entry is never ticked or deleted: a closed spec is passed by
because its file says `status: done`. The order is the owner's, changed by editing
the list.
