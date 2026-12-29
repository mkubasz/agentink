# 0074 — Checks run in the checkout, their results live in the hub, and two moves ask for them

- **Status:** accepted (2026-12-26, INK-2 gate rows G1 to G29: the local ones at `da1518d`, G26 with real models on the owner's word; renumbered during multi-profile alignment in [ADR 0076](0076-align-evidence-and-improvement-to-multi-profile-hub.md))
- **Date:** 2026-12-24
- **Spec:** [INK-2](../specs/archive/INK-2-evidence-backed-spec-flow.md) · **Decision points:** D2–D5, D7, D12, D16–D18, D22, D26
- **Supersedes:** [ADR 0010](0010-evidence-backed-workflow-controller.md)

## Context
An agent says that a stage is ready, and nobody can see whether the tests it ran describe the code as it
is now. The hub keeps the commands of agents, but not their outcome: of 167 runs of `just gate`, 33 were
red, and 32 of those look the same in the hub as a green one. A move of a spec checks neither its plan
nor a result (`internal/specflow/movespec/handler.go:97-112`).

ADR 0010 answered this in November with a Go program beside the hub that keeps receipts below the common
Git directory and reads a JSON copy of the plan. Its plan checker was built
(`internal/platform/specguard/`), the rest was not. Since then the hub writes specs itself, a project
declares its stages and guards in `.agentink/workflow.json`, and missions run in worktrees (ADR 0033), so
a second store of the same facts would have to be kept in step with the hub. On 2026-12-24 the owner
chose `agentink-cli` and the hub (D12).

`go test` with no matching test exits 0. 16 of 40 red gates in the records were a missing tool and not a
failing check. Another spec's file was written during 6 of 16 QA windows, so a fingerprint that counts
`docs/` would call most results stale for nothing.

## Decision
- **`agentink-cli check run` runs a row of the plan's gate table in the caller's checkout.** `agentinkd` never executes
  a row. The hub stores the outcome as an event on `spec/<ID>` with the row's identity, the end of the
  output and a fingerprint of the code.
- **The plan is the table people read.** There is no JSON copy of it. The project's own gate is a row
  that every spec has without writing it.
- **The fingerprint is the content of the files**, tracked and new, minus the paths the project leaves
  out (agentink: `docs/`). It does not depend on commits, staging or file times, and taking it writes
  nothing to the repository.
- **A row has five states:** confirmed, failed, not run, stale, waived. The first two say what they rest
  on: a command that ran, something seen with its evidence, or the owner. No matching test, a skipped
  test, a missing tool and code that changed during the run are *not run*.
- **Whether a result is current is computed when somebody asks.** Only two things are stored as
  accepted: the plan at Developer, and every row's state at Done.
- **The hub reads the spec in the checkout that asks**, so a spec built in a worktree is judged by the
  worktree's text and not by an older copy in the project's main folder.
- **The hub refuses two moves:** to QA without ticked tasks and a current gate, and to Done without every
  row current. An accepted row does not leave the plan quietly: it comes back, or the owner waives it.
  A close ends the plan, so a spec that is taken up again needs a new one in every checkout, and the hub
  need not know that it was reopened. The rule is a guard in the project's workflow file, so a project without it moves as before.
- **The owner is the way past it:** a waiver answers a question the hub wrote about that row, and a pass
  is given in the panel, on a route that does not exist on the agents' socket.
- **When the hub does not answer, a guarded move stops.** It is not written locally. A free move, such as
  a step back or a wait for the owner, never asks.
- **The agent hands each review round to the hub.** After the close a report counts, without a model,
  what the review found, how much of it was right and what came out later. It blocks nothing.

```mermaid
flowchart TD
  P[Plan in the spec] --> C{Plan complete?}
  C -- no --> P
  C -- yes --> D["Developer: agentink-cli check run"]
  D --> H[Hub: result and fingerprint of the code]
  H --> Q{Results current?}
  Q -- "no: refused, with what to run" --> D
  Q -- yes --> Z[QA, then Done]
  Z --> R[Report: what the review caught and missed]
```

## Alternatives
- **The separate program of ADR 0010.** Works with no hub running. It keeps a second store, sees one
  checkout, and its results are not in the panel.
- **`agentinkd` runs the checks.** One place for everything, but the hub would execute commands an agent wrote
  into a table, with the owner's rights and outside the agent's own limits.
- **Read results from the recorded commands of agents.** No new verb. Their records lose the exit code
  for some agents, and nothing ties a command to a row.
- **Ask only at Done** (Q16). Cheaper, but QA would start on red code.
- **Count documents too** (Q17, the rule of D7). Every close edits documents, and so do other specs.
- **A warning and no refusal** (Q16). It would undo D3.

## Consequences
- An agent runs the gate again after a code edit before a move: about 3 minutes in agentink.
- When code changes between the acceptance and the last step of the close, usually by taking in `main`,
  every row is asked again, the browser rows included.
- A documents-only change never makes a result stale. The gate passed with `docs/` deleted on 2026-12-24.
  A test that starts to read `docs/` has to change the project's `ignore`.
- This protects from mistakes. A program with the owner's account can still write to the socket and the log.
- An `agentinkd` from before this change refuses every move in a project whose file has the new guards. The
  settings go in after the binary, and out before it.
- Specs at Developer or QA on the day of the switch are listed by name and move as before (D5).
- Six new event types stay readable for as long as the log does (frozen under ADR 0053 / [ADR 0076](0076-align-evidence-and-improvement-to-multi-profile-hub.md)).
- Remote hosts are not covered until INK-19 gives them spec routes. No result can come from a host, so a
  guarded project would then refuse every move made there: INK-19 has to settle that first.
- A row in an owner place has one way to a result, the owner's pass in the panel. Changing the code after
  a paid run makes that result stale like any other.
- The exact settings, states and exit codes are in
  [spec evidence and improvement runs](../architecture/spec-evidence-and-improvement.md), section 4.
