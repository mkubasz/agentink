---
name: spec-flow
type: reference
description: >
  The spec flow — five actors, analyst (why) → researcher (what) → architect (how)
  → developer → qa, each in its own note in the Obsidian "Manager" vault through
  work → clarify → critique → feedback, with the owner's summary beside them, while
  the record — one spec file with the plan and the log, and the decision record —
  stays in the repository under `docs/specs/`. Auto-load this whenever a /spec*
  command runs, or whenever the user talks about specs (or names one by its ID),
  the actors, the board, a ticket folder in the vault, the summary, the
  post-mortem, or spec-driven development. Holds the shape, the two modes, the three levels (light, medium,
  high), the loop, where the user decides, the command table, the project hook and
  the rules; the shell contract is
  scripts/flow.sh and the long form is under references/.
---

# Spec flow

`DESCRIPTION.md` beside this file says what the flow is and why, in a page;
`INSTALL.md` puts it on a machine. This file is the contract.

Every unit of work is **one spec**, and five **actors** take it in turn:

> **analyst** (why) → **researcher** (what) → **architect** (how) → **developer** → **qa** → close

Each actor runs the same loop in its own note, and the loop is where the user
decides:

> **work → clarify → critique → feedback**

| Actor | Answers | Critic | Writes | Asks the user about |
|---|---|---|---|---|
| analyst | why: the problem, for whom, what done looks like, what is out | hard | summary `## Why`, `## What`; spec `## Summary` | scope, success, what to leave out |
| researcher | what is true now: plans, decisions, structure, what exists; no opinion | hard | summary `## What › Constraints` | nothing, usually |
| architect | how: decision points, the ADR as proposed, the plan, the gate rows | hard | summary `## How`, `## Decisions`; spec `## Plan`; the ADR | **every decision point**; at `high` also the plan and who builds |
| developer | the plan's tasks, each with its proof; the build cycle; the commit | the reviewer (balanced) | ticks in the spec's `## Plan` | a decision nobody took |
| qa | the change where the product runs | — | results in the spec's gate table | **paid or shared gate steps** |

The analyst, the researcher and the architect **build the ADR** between them: the
analyst's *why* and the researcher's constraints are its Context; the architect
writes the Decision, the Alternatives and the Consequences and files it as
*proposed*. Close accepts it.

## Two modes

Chosen per spec and kept in its frontmatter as `mode:`.

| Mode | Who plays the actor |
|---|---|
| `session` (default) | the session itself, from the actor's brief; it asks the user directly, and the compact at the end of each run the level gives is what clears it |
| `subagents` (`/spec <ID> subagents`) | a subagent per actor; the session is the manager — it opens the note, starts the actor with its brief, carries questions to the user and answers back, starts the critic, hands the findings to the actor, bumps and starts the next actor, with no stop for a compact. The **developer defaults to two subagents** in worktrees when the tasks split into slices with disjoint files (one at `light`), **qa to two** at `high` when the gate rows split by place (one at `medium`, the manager itself at `light`) |

In both modes **the brief is the actor's command file** (`/spec-<actor>`), handed
whole with the paths — never the session's reasoning, never a summary of what the
predecessors wrote: the actor reads their `## Feedback`. The critic is always a
fresh agent (`references/critic.md`): *hard* for the three who think; the
developer's is the **reviewer**, balanced, the build cycle's review step; **qa has
none** — its rows are what a command printed, and the reviewer already read the code.

## Three levels

How much of the flow a spec gets, kept in its frontmatter as `level:`. The kind
(below) says where a spec enters; the level says how heavy each step is. A spec
with no `level:` line predates levels and runs `high`.

| | `light` | `medium` | `high` |
|---|---|---|---|
| It is | one area, the files known, nothing expensive to reverse: a panel element that renders wrong, copy, a style, a small bounded behaviour | a change with decisions, inside the boundaries that exist | a **tripwire**: a surface others call is new or breaks, stored data moves, sign-in or permissions, money, state that outlives a request, more than two areas, rollout |
| Who thinks | the architect alone, as **planner** | analyst → researcher → architect | the same three |
| Runs in `session` mode | one, to the close | four: analyst + researcher · architect · developer · qa + close | six: one per actor, then close |
| Hard critic | none; the reviewer reads the plan with the diff | one pass, at the architect before clarify, over the three notes | at each of the three: before clarify, and on what the answers changed |
| Asks the owner | at most two questions; a third raises the level | the decision points | every decision point, then the plan and who builds |
| ADR, extra file | none | the ADR when expensive to reverse; the extra file when two build | as the architect's brief says |
| Plan | up to 3 tasks, 3 gate rows | up to 8 tasks | no cap |
| Review | one full review, then delta reviews | the same | the same, and a full review of the final tree when the fixes spread |
| qa | the session, in the developer's run | the session; in `subagents` mode one agent | the session; in `subagents` mode two agents when the rows split by place |
| Post-mortem | none, unless the run went wrong | the fresh agent | the fresh agent |

**Who chooses.** The owner, with a bare word in `/spec`'s arguments, at open or
any time after (`/spec "…" light`, `/spec AW-50 high`); that level is the floor,
and nobody but the owner lowers it. With no word, `/spec` classifies the brief
and says the level and its reason in its first line; the analyst confirms or
changes it at the end of its work, and the architect checks it against the plan.
An actor's change is `set_level <level> "<actor>: <why>"`, said in the line its
run ends with; it is not a question and does not stop the flow. Any actor
**raises** the level the moment a tripwire fires or a cap is passed, and the
work done stands. The rubric, the tripwires, the raise and what each actor does
differently: `references/levels.md`.

**Who runs on what.** The session passes these to every agent it starts (`model`,
`effort`); in `session` mode the actor is the session, so the stop line names the
model the next actor wants and the owner switches with `/model` before `/spec`
(at `light` the one run stays on the session's model).

| Agent | `light` | `medium` | `high` |
|---|---|---|---|
| analyst | skipped (planner) | `sonnet` at `medium` (or `carbon-medium`) | `sonnet` at `high` (or session's) |
| researcher | skipped (planner) | `sonnet` at `medium` (or `carbon-medium`) | `sonnet` at `medium` (or session's) |
| architect (the planner), the hard critic, the post-mortem | the session's | the session's | the session's |
| developer and its agents | `sonnet` at `high` | `opus` at `high` | `opus` at `high`; `xhigh` for the fix of an item red a second time |
| the reviewer | `opus` at `high` | `opus` at `xhigh` | `opus` at `xhigh` |
| qa and its agents | the session | `opus` at `medium` | `opus` at `high` |

At `high`, the hard critic's pass after an answer that went against the
recommendation runs on `fable` at `high`, fresh, given only the notes, the
summary, the spec and the records they name (`references/critic.md`).

Per-project `.agentink/workflow.json` and `.agentink/spec-flow.yaml` (editable in AgentInk's Workflow Studio) can override these stage models, efforts, levels, and actor prompts; `agentink-cli spec sync` renders skills from the active project or preset definition when present.

The numbers behind this table, and when to read them again:
`references/levels.md`, *Why these models*.

The reviewer is never weaker than the builder it reads: when the builder is the
session (`session` mode), the reviewer runs on the row's model and effort or the
session's, whichever is stronger.

## Where the user decides

**Inside the loop, at clarify, and nowhere else.** An actor asks only what the
files could not settle, in one round, a recommended answer first; an actor with
nothing to ask says so in a line and goes on. The flow stops at a question, at a
gate step the user has to start, and, in `session` mode, **at the end of each run
the level gives** (after every actor at `high`, four times at `medium`, never at
`light`) **so the context can be compacted**: the notes, the summary and the spec are
the memory, and the next actor reads them, not the conversation. In `subagents`
mode each actor is a fresh agent, so the next one starts at once. One post-mortem per spec, at close
(`light`: only when the run went wrong), proposes what the repository should learn;
the user agrees, then it acts.

## Where the flow enters

`/spec` reads the brief and names the **kind** and the **level** in its first line;
a word in the arguments overrides either (`/spec fix "…"`, `/spec continue AW-26`,
`/spec "…" light`). A `light` change enters at the architect, who is its planner;
a `fix` is `light` unless a tripwire is in the brief.

| Kind | It is | Enters at | What the skipped actors leave |
|---|---|---|---|
| `change` (default) | anything with a decision in it, or whose cause is not known — a bug with no known cause has the researcher find it by three blind finders (`commands/spec-researcher.md`) and is `medium` at least | analyst; at `light` the architect, as planner | at `light` the planner's `## Work` holds the *why* and what is true, in a screen |
| `fix` | a wrong behaviour with a known cause and one sensible fix: a failing test, an error with its line, a typo | developer, with the plan written by `/spec-new fix`: the symptom as `## Summary`, one task proved by the test that fails today, one gate row where the bug shows; no ADR, no plan item | the summary's *Why* is the symptom, *How* the cause |
| `continue` | more of a spec that exists | where that spec stands (`next_actor`); a closed one gets a new spec whose *Why* and *What* come from the old record and enters at the researcher | — |

A request that names an open spec, such as `Kontynuuj AW-49 …` or a pasted
handoff, is `/spec continue <ID>`, even when it says to build and not plan. The
owner's 'no new plan' cuts the plan, never the build cycle's reviewer or the
record.

A fix that turns out to need a decision is not a fix: the developer says so,
`bump architect doing "not a fix: <why>"`, and the flow goes on from the architect,
who reads the developer's note. **Every send-back is two lines**, the bump and
`reopen <actor> "<why>"`: a note that ends in *feedback written* is finished to
`next_actor`, which would pass the actor by, and `reopen` writes the *work
started* line that opens it again. So after a red gate (`reopen developer`), a
raise (`reopen architect` or `reopen analyst`) and a fix that is not one. The
actor then resumes at the first step missing after that line, and in `session`
mode a send-back ends the run, except a red gate at `light`, whose fix follows
in the same run. The build cycle, qa, close and the post-mortem run
for every kind.

## Two places

| | The vault — the workshop | The repository — the record |
|---|---|---|
| Where | Obsidian vault `Manager`, `Tickets/<ID>-<slug>/` | `docs/specs/<ID>-<slug>.md`, `docs/ADR/` |
| Holds | one note per actor; the index; **`summary.md`**, the owner's page — where it stands, why, what, how with a flow diagram, the decisions with their for and against; the post-mortem | **the spec, one file**: a line of summary, the plan with its gate while open, the log; at close the final record; the ADR; at most one extra file (`.contract.md` or `.architecture.md`) while building |
| Written through | the `obsidian` CLI only; Obsidian has to be open | the shell, committed by path |

The summary is temporary: close deletes it once the decisions are in the ADR and
what shipped is in the spec's final record. The ticket folder stays as history.
Formats: `references/formats.md`.

## The actor loop

A step writes its section with `set_section` and ends with its line in the note's
`## Log` — *work written*, *clarify answered*, *critique settled*, *feedback
written*. That log is the resume point: an actor started again continues at the
first step whose line is missing. A step run again replaces its section; the log
keeps every run's lines.

1. **Work.** Read the predecessors' `## Feedback`, the summary, then the files the
   question needs. `## Work` is the long form: every finding cited `path:line`,
   every option with what it costs; no citation → *Unknowns*.
2. **Clarify.** `## Clarify`: only what the files could not settle. Before asking
   the owner, search existing ADRs and `## Decisions` in open and archived specs
   for prior decisions on the same topic; quote them in context, and if an earlier
   decision turns out to be wrong, ask to supersede/refute it explicitly rather
   than working around it. Write an
   owner-facing decision brief as `references/decision-briefs.md` describes:
   where the decision sits and which of the owner's earlier answers it rests on,
   today's problem and consequence, an analogy, one concrete example drawn as an
   ASCII picture, the same example replayed under each option, then two to four
   options each with its plus and its minus, recommended first, grounded in
   Work, a closing recommendation (the letter, the reason, what would change it,
   the way back), and `**Answer:** —`. The round opens with a one-line-per-question
   map; a question the owner asks back is answered inside the same example and
   picture, and leaves the answer open. Explain before abbreviating; do not make the
   owner infer the business consequence from file lists or tool vocabulary.
   A recap table never replaces the explanation. An option is one decision: a choice its costs leave open
   ("kept beside, or removed"), or a reading it names two ways, is a question of
   its own in the same round. A question whose premise another question of the
   same round can change names the answer it assumes, and is read again once that
   answer is in: UB-1's Q40 assumed every Q39 option treated future times as a
   fast clock, and Q39 A did not. Ask, all of it in one round, four to a call, the recommended
   option first, after `bump <actor> blocked "<n> questions waiting on the user"`.
   A question held back because another answer may change it is asked in the
   same round, naming the answer it assumes. An actor with decisions still open
   after its second round sends all of them as one whole proposal: each numbered,
   with the recommended answer and its cost in a line, accepted whole or changed
   by number, and read by one hard pass before the owner sees it. UB-3 asked in
   28 rounds of one to three questions (10 at the analyst, 18 at the architect),
   each with its own hard pass, 9 of the architect's 16 at 0/0/0; the owner asked
   for more questions and fewer rounds, and a whole proposal of 58 numbers closed
   the rest in one reply.
   Write each answer in the user's own words, dated; `bump <actor> doing "answered"`.
   Where the level gives a hard pass before clarify (`high`: the analyst and the
   architect; `medium`: the architect), it reads `## Work` and the drafted
   questions before the owner does; a finding that needs the owner joins the
   same round, and the critique after the answers reads only what an answer
   changed. The developer's questions wait for that round's review; an option
   the reviewer shows is costed wrong is restated before the owner sees it.
   An option whose cost rests on a rule or a figure nobody has run (a predicate,
   a formula, a threshold, a rate measured at another size) is run once with a
   throwaway test before the owner sees it: TE-1's Q45 A was priced as one rule
   and its tests, and the rule failed review four times before D51 replaced it
   with a button.
   Nothing to ask: one line, *nothing to ask: <why>*, no stop. An answer taken
   alone is `assumed — <reason>`, and the critic reads every *assumed* as open.
   When the previous actor's round was taken whole as recommended, this round's
   highest-stakes question carries the strongest honest case for the option not
   recommended, so a yes is a choice and not a habit. "You pick" is an answer
   written `assumed — user delegated, <date>`, open to the critic like any other.
3. **Critique.** Start the critic the note names, **within the budget the spec's
   level gives** (`references/levels.md`: none at `light`; one hard pass at
   `medium`; at `high` one before clarify and one after each round of answers,
   on what they changed). At `light` and `medium`, past the budget, a finding
   fixed in the work is not critiqued again; one more pass is bought only by a
   `blocks` still open or, at `medium`, by an answer that went against the
   recommendation or opened a decision point, and it reads the changed lines
   alone; a question a fix opens joins the next round to the owner with no
   critic first. Where no hard pass follows a clarify, nobody reads an *assumed*
   as open, so none is written: the choice is a question in that round. An actor whose
   level gives it no pass writes *critique: none at <level>* and logs *critique
   settled*. Settle each finding in `## Critique`: it changes an answer the user gave → reopen and **ask again**,
   nobody overrules the user; right and changes no answer → fix the work; a risk
   worth taking → the user says so, recorded as `accepted risk: <their words>`;
   wrong → refused, as one of `not real: <the guard, caller, config or test that
   prevents it, path:line>`, `spec-conflict: D<n>` or `follow-up: <where it is
   logged>`. "Seems unlikely" refuses nothing; a `blocks` is refused only as *not
   real* or *spec-conflict*. Each refusal stays under `## Critique` with its kind
   and evidence, so the next critic reads it and does not raise it again. A
   `blocks` open or a question reopened → `bump <actor> blocked`. qa has
   no critic and no `## Critique`: its loop goes from clarify to feedback.
4. **Feedback.** `## Feedback`: what was produced (three lines), what the critic
   found and what became of it, what is handed on, what stays open. Fill the
   actor's summary and spec sections from it; one log line in the spec. Then
   `bump <next-actor> doing "<actor> done: <one line>"`, and only when it succeeded
   `move_card <Next>`. A project may guard the way into Developer, QA and Done: the
   bump then asks the hub first and stops, having written nothing, on a plan with
   gaps or a check with no current result (`references/shell.md`, *Guarded moves*).
5. **Stop and say so** (`session` mode), where the level ends the run: after
   every actor at `high`; after the researcher, the architect and the developer
   at `medium`; at `light` only at the close. What was done, who is next, the
   level and who set it, and `/compact <ID>: <next actor> next`, then `/spec <ID>`.
   Where the run goes on, say what was done in a line and start the next actor;
   past the end of a run, never start one in the same context. In `subagents`
   mode say what was done in a line and start the next actor.

The developer's critique and qa's work are one **build cycle** — review and tests
together, then fixes, in rounds, local until everything builds and runs, then CI,
until the code is reviewed clean, the proofs and the pre-commit pass and the
product runs where the plan says. The first review reads the whole diff; each
later one reads the round's **delta** (`snap`), so a fresh reviewer checks the
fix and does not start the review again. Before a live gate, arrange to retain
bounded diagnostics from its components and probes. If a failure leaves only a
generic code, add and prove the missing diagnostics before repeating the run.
Three red rounds on the same item (two at `light`), or anything unfixable, go to
the user. See `references/build-cycle.md`. The **post-mortem** at close judges the
whole run and proposes an `AGENT.md` line or a skill. `references/postmortem.md`.

## The shell contract

Every `/spec*` command starts by sourcing the script; shell state does not persist
between tool calls:

```bash
FLOW=$(git rev-parse --show-toplevel 2>/dev/null)/.claude/skills/spec-flow/scripts/flow.sh
[ -f "$FLOW" ] || FLOW=~/.claude/skills/spec-flow/scripts/flow.sh; . "$FLOW"
```

Then `hook`, `resolve_spec [ID]` (sets `ID TITLE NAME SPEC EXTRA TDIR IDX MODE
LEVEL`), `open_note`, `set_section`, `note_log`, `move_card`, `bump`, `reopen`, `set_mode`,
`set_level`, `snap`, `next_actor`, `board_init`, `board_sync`. The table and the traps — the CLI's
literal `\n`, zsh, `sed -i` — are in `references/shell.md`. A section body comes
from a file written with a quoted heredoc, never from an expanded argument.

## Actor → column → command

| Actor | Note | Column | Command |
|---|---|---|---|
| — | `_index.md`, `summary.md` | Backlog | `/spec-new [ID] <title> [subagents] [light\|medium\|high]` |
| analyst | `01-analyst.md` | Analyst | `/spec-analyst [ID]` |
| researcher | `02-researcher.md` | Researcher | `/spec-researcher [ID]` |
| architect | `03-architect.md` | Architect | `/spec-architect [ID]` |
| developer | `04-developer.md` | Developer | `/spec-developer [ID]` |
| qa | `05-qa.md` | QA | `/spec-qa [ID]` |
| close | `postmortem.md` | Done | `/spec-close [ID]`, then `/spec-postmortem [ID]` |
| any but qa | the current actor's note | — | `/spec-critic [ID] [hard\|balanced]` |

`/spec [ID | title] [session|subagents] [light|medium|high]` is the one to reach
for: it finds the spec, detects the actor from the files (`next_actor`), runs that
actor to its feedback and stops for the compact where the level ends the run
(`session`), or goes straight on to the next actor (`subagents`); the last run
closes. `/spec <plan file>` takes the spec from that plan's queue instead: the first
entry of its `<!-- spec-queue -->` list whose spec is not closed, opened first when
nobody has (`references/formats.md`, *A plan's queue*), so one command run again
and again works through a plan in its order. The actor commands are
for running one actor on purpose. `/spec-board [init|sync|show]` scaffolds,
rebuilds and prints the board; a column is the capitalised `step` (`qa` → `QA`),
`status: todo` is Backlog, `status: done` is Done.

## The project hook

`docs/specs/README.md` is written **once, by each repository**, and it is the only
place repo-specific facts live; `hook` prints it. It **points at** the repository's
own files and never restates them: the ID prefix; where the work is planned; the
decision record and its template; the guardrails; the verification and single-test
commands; the gate places and which of them the user starts; the commit hooks and
message rule; CI and which branch deploys; contract regeneration; the vault name if
not `Manager`. `/spec-board init` writes a starting one.

## Rules

- **One spec is one file in the repository and one ticket folder.** An actor
  writes its own note and its own summary and spec sections, nothing beside them.
- **Never rewrite a `## Log`.** Append. The log is what says when something was
  decided.
- **Work holds no answer the user did not give.** A choice taken alone is
  `assumed`, with its reason, and the critic reads it as open. Nor does the code:
  an `assumed` choice (a rider of an answer, or the fix a finding asks for when
  that fix is itself a choice) is asked before it is built, and the code stays as
  it was until the answer.
- **Ask once, ask everything.** A stop with no question in it is a stop people
  learn to skip.
- **The level buys speed with steps, never with the rules below.** At every level
  the owner decides, a proof is seen red, a gate row is what a command printed and
  the reviewer is fresh. A level that turns out too low is raised, not stretched:
  a fourth task at `light` is a raise, not a longer task three.
- **A finding is outside the spec only when no commit of the spec made it
  reachable.** Before saying so, find the commit that opened the path to it (the
  route, the credential, the caller; `git log -S`), not only the blame of the line
  that fails. A finding the spec opened is fixed in it, or asked as its own.
- **Never fabricate a result.** A gate row records what a command printed, where
  it ran. A row that cannot pass is a question, never a deleted or softened row.
- **The gate is not optional and not last-minute.** The architect names the places
  before any code exists; `/spec-close` refuses a red gate.
- **At most one extra file, and it does not outlive the close.** The summary does
  not either.
- **The flow commits, and the build cycle pushes the branch it is on** to run CI,
  and nothing else; a push to a deploying branch, a tag, a merge or a pull request
  happens only when the user asks. A failing hook is fixed, never bypassed.
- **The hook names the commands; the actors run them.** No actor invents a test
  command from the file tree.
- **The vault is written through the CLI only.** A note edited on disk under a
  running Obsidian is a note Obsidian may overwrite.
- **Specs opened before 2026-10-12 are folders**; `/spec` folds one on first
  resolve (`references/shell.md`).

## Codex

This directory is the one source for both agents: Claude Code reaches it through
`.claude/skills/spec-flow` and `.claude/commands/spec*.md`, which are symlinks
here; Codex through the `$spec*` stubs beside it, each of which reads this file and
its brief under `commands/`.

- Invoke **`$spec <ID | brief> [session|subagents]`** to run the next actor; the
  other `$spec-*` skills expose the single actions. A reference to another action
  means read and follow its brief under `commands/`, not run a shell command;
  paths in a brief resolve relative to this directory. `/spec*` in the briefs and
  diagrams reads as **`$spec*`**, never as a registered slash command.
- Honor the resolved spec's **`mode:`** and **`level:`**, including on resume after
  an owner answer. In **`session` mode only**, at the end of a run the level gives,
  report the ID and the next actor, ask for **`/compact`** without arguments, then
  **`$spec <ID>`**. Do not start the next actor past that point in that session or
  assume the context was compacted.
- In **`subagents` mode**, `$spec` is the manager loop: delegate each actor to a
  fresh native subagent with its full command brief and paths, verify Feedback,
  bump/move, run `next_actor` and start the next actor without a compact or another
  `$spec` invocation. Resume after owner answers through the same loop. Stop only
  for an owner question, a required approval or owner-started gate, an unresolved
  blocker, or close; an actor's completion is not a stopping condition. The
  session-only stop/compact lines in an actor brief do not override this loop.
  A direct **`$spec-<actor>`** action still runs only that actor in either mode;
  delegated actors return to the manager and never start their successors.
- Use the configured Codex model; `opus` and `sonnet` are Claude aliases. The
  developer, the reviewer and qa prefer the reasoning effort the level's row
  gives (`medium`, `high` or `xhigh`) when the runtime exposes it. Pass
  only parameters the delegation tool supports; otherwise report the effective
  configuration and ask the owner to switch through `/model`. Do not rewrite Codex
  configuration to force a model or effort.
- Use native delegation only when it exists. The critic must have a fresh context,
  even in `session` mode: without delegation, stop before that step and ask for an
  independent Codex session with the paths and the full critic brief, and never
  label the author's self-review a fresh critique. The same boundary holds for
  delegated actors, parallel research and the post-mortem.
- Ask in the conversation when no question tool exists. Every approval boundary
  holds — paid and shared gates, deploying pushes. Installing these skills does
  not authorize running a spec or changing the vault.
