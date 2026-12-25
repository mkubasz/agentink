# Spec evidence and improvement runs

How the hub knows that a spec's checks describe the code as it is now, and how a second agent proposes
changes to a spec or a prompt. From [INK-2](../specs/INK-2-evidence-backed-spec-flow.md): the checks are
built, and so are the improvement runs. Decisions and their reasons: [ADR 0035](../adr/0035-checks-run-in-the-checkout-results-live-in-the-hub.md)
(checks) and [ADR 0036](../adr/0036-improvement-runs-with-a-writer-and-a-judge.md) (improvement). Until the
close, the exact fields and exit codes are in the
[contract](../specs/INK-2-evidence-backed-spec-flow.contract.md).

```mermaid
flowchart LR
  T[Plan table in the spec] --> R["ink check run, in the checkout"]
  R --> E[Event: outcome and fingerprint]
  E --> H[Hub: state of every row]
  H --> M{Move to QA or Done}
  M -- current --> OK[Moved]
  M -- missing or stale --> F[Refused, with the fix]
  A[Owner's answers] --> J[Judge]
  X[Spec or prompt] --> J --> W[Writer proposes] --> J2[Judge scores again] --> O{Owner, one by one}
  O -- accept --> X
  O -- reject --> A
```

| Part | Code |
|---|---|
| The plan's table, its gaps, running a row | `internal/platform/specguard/` |
| Fingerprint of a checkout | `internal/platform/gitrepo/tree.go` |
| States of a row, guards, the review report | `internal/specflow/domain/` |
| Results, waivers, the owner's pass | `internal/specflow/recordcheck/` |
| Accepted plan · review rounds · writing an accepted change | `internal/specflow/acceptplan/` · `recordreview/` · `editspec/` |
| Cases, runs, strategy | `internal/orders/domain/`, `internal/orders/improve/` |
| What crosses between the two contexts | `internal/app/improve_sources.go` |
| Verbs | `cmd/ink/check.go` |
| Panel | `internal/web/assets/app/spec-checks.js`, `orders-improve.js`, `orders-improve-map.js` |

## 1. Who does what

- `ink` runs commands and takes fingerprints, and sees by itself that a move is free. The hub stores results, takes a fingerprint when a move
  asks, and never runs a row.
- `specflow` owns rows, plans, waivers and the spec's file. `orders` owns runs, proposals and the
  strategy. They do not import each other (ADR 0001): `internal/app` hands `orders` the text of a spec and
  the owner's answers, and takes back an accepted change.
- The owner's acts (a pass, the start of a run, accept, reject, the strategy) exist only on the panel's
  listener. An agent can ask for them through the Inbox.

## 2. What is stored and what is computed

| Fact | Where | Rebuilt after a restart |
|---|---|---|
| Result of a row, waiver, accepted plan, acceptance at Done, review round, decision on a proposal | event log | yes, by replay |
| State of a row of an open spec | nowhere, computed from the newest result and the fingerprint | — |
| State of a row of a closed spec | in the acceptance event | yes, never recomputed |
| Whole output of a command | `.agentink/checks/` in the checkout, 14 days | no |
| Improvement runs and the strategy | one private file beside `orders.json` | yes; a run that was going is marked interrupted |

## 3. Rules that are easy to break

- The spec's text, ticks and step are read in the folder that asks, never from the board's copy. The
  board's copy is the registered folder's, and work often happens in a worktree.
- `bump` comes before `move_card` and before anything is deleted, because `bump` can now refuse.
- A guard is data in `.agentink/workflow.json`. Once a project lists one transition, it has to list every
  move it allows, moves of a stage to itself included.
- The workflow file has two loaders, one for the board and one for the Workflow Studio. Both have to know
  a new guard and a new key.
- New settings go in after the new `inkd` runs, and out before it is replaced by an older one. This
  repository's went in on 2026-12-24. A branch made before that is not checked until it has `main`.
- A result counts in every checkout with the same files, so a second worktree does not hide the first.
- Exit code 0 is not enough for a row that names a Go test: with no matching test `go test` exits 0 too.
- A new browser event has to be listed in `core/sse-worker.js` and `core/realtime.js`.
- The review report measures "missed" from the first moment a round had no open `blocks` or `should`, by the
  clock and not by the round's number. It reads `gate red:` lines of the spec's log beside the hub's own
  results, because a move made in a worktree leaves its red gate only there. No round handed over is said in
  words, never shown as 0 findings.
- The judge's instructions are an Order (`ord-improve-judge`). Its id is refused on the socket in every write
  of `internal/orders/manage/`: a new write route there has to refuse it too, or an agent picks its own judge.
- An accepted change is written only into the text the run knows: the hash is compared and the file written
  under one lock (`specstore.LockWrite` for a spec, the store's own for a prompt). `specguard.TextHash` leaves
  out the frontmatter and the log, so a `bump` does not end a run. The change goes into the run's `folder`;
  the board and `SpecChanged` follow only when that is the project's own copy.
- The programs get their prompt on stdin (`PromptOnStdin` in `internal/app/improve_sources.go`) and `claude` gets
  `CLAUDE_CODE_SAFE_MODE=1`. A new provider for runs needs both: no argument with the owner's text, no file the dialog does not name.
- The hub does not start when `improve.json` cannot be read or names an unknown strategy. Repair or move the file.
- `history[].prompt` of an Order is the text a run's first accepted change replaced. A client that saves the history
  has to send it back, as `orders.js` does, or the way back is lost.
- The text is written before the decision is recorded. When the log then fails, the run still says
  *accepted* and the answer is an error that says the change is written.
- A stored `prod_status`, score or candidate is never evidence. A run shows a golden test as passed only
  after the model's output was judged in that run.
- An improvement can be tried for free. `just qa-improve` opens a hub in the browser whose `claude` and `pi` are
  stand-ins (`e2e/testdata/improve/bin`), and `just smoke-improve-rehearsal` makes both runs of G26 against them, then
  says what your own hub would send, to whom and in how many calls. Only `just smoke-improve-live` asks real models.
  A new kind of prompt needs an answer in `e2e/testdata/improve/answer.sh`, or the stand-in fails.
