# 0075 — Orders improves specs and prompts with a writer, a separate judge and the owner's decisions

- **Status:** accepted (2026-12-26, INK-2 gate rows G1 to G29: the local ones at `da1518d`, G26 with real models on the owner's word; renumbered during multi-profile alignment in [ADR 0076](0076-align-evidence-and-improvement-to-multi-profile-hub.md))
- **Date:** 2026-12-24
- **Spec:** [INK-2](../specs/archive/INK-2-evidence-backed-spec-flow.md) · **Decision points:** D13–D15, D19–D21, D25
- **Supersedes:** the `/run` and `/decision` clauses of [ADR 0020](0020-orders-bounded-context-and-writable-base-plans.md), decision 1. The rest of ADR 0020 stands.

## Context
In Orders one call to one model writes a new prompt, scores it and says which golden tests it passes. No
golden test is run, and with no model a rule stands in, which passes a test when the prompt got longer
(`internal/orders/domain/eval.go:252,384`). A spec is improved only by the agent that wrote it.

The event log holds 311 answers of the owner. In 263 the recommended option was chosen, in 44 another
one. In a blind trial two Claude models predicted 28 past decisions: Sonnet 19, Opus 18, "always the
recommended" 14 on that half-and-half set, and on the real mix the plain rule wins. So a judge can point
at a text that goes against a decision. It cannot decide for the owner.

`claude` and `pi` can run without tools. `agy` and `codex` cannot
(`internal/steward/domain/cli/dialects.go`), and a spec is text from many hands.

## Decision
- **One mechanism for specs and prompts.** The judge scores the text on cases, the writer proposes up to
  eight changes, the judge scores each change and the result. Writer and judge are two calls with their
  own prompts, by default two models: Opus writes, Sonnet judges.
- **The strategy is a setting.** The owner picks one of three pairs in Settings and can change it for a
  run. Every start names the companies the text goes to. No model is swapped in silently, and only models
  that run without tools take part. The models belong to the strategy and are not read from Steward's
  settings, which agents can change.
- **Cases come from the owner's decisions**, read from the event log at each run, with the kind of each
  one kept apart. A fifth of the specs is held back and used only to check the judge itself.
- **The judge's prompt is an Order**, versioned, and carries what was learned. It changes only in
  the panel; agents cannot write this one Order.
- **Every proposal has a reason and a small test.** The owner takes or rejects each one. The hub writes
  an accepted one at once, if the text is still what the run read. A rejection is a case next time.
- **Decisions, answers and the log of a spec are never changed by a proposal.**
- **Results are counts.** With no model there is no score.
- **The hub decides what a model gets.** The prompt goes to the program's stdin, because an argument is
  readable by every program of the computer and has a length limit. `claude` runs without the
  owner's and the project's `CLAUDE.md`, and `pi` without agents files, so they get what the
  hub sends: the spec with its extra file or the prompt, the decisions, the golden tests, the hub's own
  instructions and the judge's prompt. The start dialog names the files and counts the decisions and the
  tests; it does not show the instructions, nor the judge's prompt, which the owner reads and edits as an
  Order. What the owner sets up for the program itself still applies: managed settings of `claude`, a
  global `SYSTEM.md` or `APPEND_SYSTEM.md` of `pi`.
- **Runs are background work**, one at a time, started by the owner in the panel, kept in a per-profile
  private file (`improve.json`, [ADR 0076](0076-align-evidence-and-improvement-to-multi-profile-hub.md)),
  and marked interrupted after a restart. Their routes do not exist on the agents' socket.

```mermaid
flowchart TD
  O[The owner's decisions] --> J[Judge scores the text]
  J --> W[Writer proposes changes, each with a reason]
  W --> T[Judge scores each change and the whole]
  T --> V{Owner, one by one}
  V -- accept --> S[The hub writes the change]
  V -- reject --> O
```

## Alternatives
- **One model for both** stays as a choice in Settings. It is the cheapest and judges its own text.
- **Gemini as the judge by default.** A second opinion from another company, which then receives the
  specs and the owner's words. It is a choice in Settings.
- **Keep the scoring without a model** (Q24). It works offline and measures nothing.
- **The agent that leads the spec writes accepted changes in** (Q19). It knows the context, but the owner
  would accept one text and get another.
- **A test library such as DeepEval.** A Python dependency for a pattern that fits in one table.
- **Percentages.** 44 cases do not carry them.

## Consequences
- A spec run is 3 calls, a prompt with five golden tests about 13. The start dialog says the number.
- The old candidates in `orders.json` stay readable and cannot be promoted with a button.
- Orders cannot score anything offline.
- The judge may turn out weaker than the plain rule. The panel shows both numbers, and the owner decides.
  In the first real run (2026-12-26, Opus and Sonnet) it named 49 of 51 held-back choices, the rule 40.
  With the changes proposed to its own prompt it named 48, so a proposal is not an improvement by itself.
- Many long rejected changes can crowd the owner's other answers out of a run's 96 KB, because rejected
  ones go first. The panel says how many were left out.
- An accepted change to a spec is an uncommitted edit in the folder the run read, which the dialog names.
  An agent that works in another worktree does not see it until it is committed and merged.
- A prompt's earlier texts are kept in its history, the newest ten, as the way back from an accepted change.
- A run file that cannot be read stops the hub from starting, with the reason. Starting without it would
  overwrite the runs and the owner's strategy at the next save.
- The owner's answers leave the machine, to the company named at the start.
