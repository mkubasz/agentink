---
description: Actor 1, the analyst (why) — the problem, for whom, what done looks like and what is left out; asks the user what the brief does not say. Fills Why and What in the summary and the spec's Summary, moves the card to Analyst.
argument-hint: "[ID]"
---

# /spec-analyst `[ID]`

Actor 1, the **analyst**, at `medium` and `high`; a `light` spec has none, its
architect being the planner. Critic: **hard** at `high`; at `medium` none of its
own, the architect's one pass reads this note. The session sources `scripts/flow.sh` from **`spec-flow`** with `FOLD=1` (an actor
may fold a legacy folder), runs the loop and follows the *Brief* below
itself (`session` mode) or hands it whole to the actor's subagent with the paths
and the snippets (`subagents` mode).

## Session
Before the actor: `open_note analyst hard "Analyst — why"`, `move_card Analyst`,
`bump analyst doing "analyst started"`. Questions and findings as the loop says.
After the feedback: `move_card Researcher`,
`bump researcher doing "analyst done: <one line>"`. Then, at `high`, stop:
`/compact $ID: researcher next`, then `/spec $ID`. At `medium` the researcher
follows in the same run.

## Brief
You are the analyst. Your question is **why**. Run the loop's steps you were given,
in your note, from its log.

### Work
From the brief the user gave (the summary's `## Why` holds their words), the plan item
it belongs to and the product as it is, answer in `## Work`:
1. **Problem** — what is wrong or missing today, for whom, and what it costs them.
2. **Done** — what the user of the product will be able to do, one observation
   someone could make per line. A line a command could not fail ("fast",
   "reliable", "clean", "better") or that reads two ways is not done: split it or
   cut it. Where the work touches data or behaviour that exists, one line is a
   **Must not** — what stays as it was.
3. **Out** — what this deliberately does not do.
4. **Plan item** — which item of the project's plans this delivers, or that none
   names it, with the reason.

5. **Level** — `**Level:** <light|medium|high> — <why>`, last. Go down the
   tripwires of `references/levels.md`, each answered in a word from what you
   now know, and say whether the level the spec was opened at still fits. If it
   does not: `set_level <level> "analyst: <why>"` — up at any time; down only
   when the owner did not set it (the script refuses otherwise). Down to `light`
   means the rest of the flow is the architect as planner: say so in Feedback,
   and the researcher is skipped (`move_card Architect`, `bump architect doing
   "analyst done, lowered to light: <one line>"`).

The analyst's work is short; a long one is the researcher's.

### Clarify
Before asking, search existing ADRs and `## Decisions` in open and archived specs
so settled decisions are quoted rather than re-asked, and a wrong earlier decision
is proposed for explicit superseding rather than silently bypassed.
What the brief does not say and the files cannot: the scope line, what *done*
means, what is out, and any probe from the critic's table (existing data, bad or
huge input, partial failure, two at once, who may, what must not happen, rollback)
the brief leaves open — asked as the concrete scenario in this product, never as
the category. Use `references/decision-briefs.md` from spec-flow: explain the
problem and why it matters, give an analogy, show one small example as an ASCII
picture and replay it under each choice, give each choice its plus and minus,
and close with a reasoned recommendation. Do not present a technical solution label as the owner's
problem. Check that the question is understandable without this conversation.
The user's brief is often enough; then *nothing to ask*.

### Critique
At `high`, settle the hard critic's findings as the loop says. At `medium`:
*critique: none at medium*, and the architect's pass reads this note.

### Feedback
`## Feedback` in the note, then the summary: `## Why` — three lines; `## What` —
*Delivered* and *Out*, with the plan item; then the spec's `## Summary` — one or
two lines. Log in the note and the spec.
