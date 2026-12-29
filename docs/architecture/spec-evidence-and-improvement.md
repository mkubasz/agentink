# Spec evidence and improvement runs

How the hub knows that a spec's checks describe the code as it is now, and how a second agent proposes
changes to a spec or a prompt. Built in [INK-2](../specs/archive/INK-2-evidence-backed-spec-flow.md) and
aligned to the modular multi-profile hub in [INK-70](../specs/INK-70-align-main-to-develop-architecture.md).
Decisions and their reasons: [ADR 0074](../adr/0074-checks-run-in-the-checkout-results-live-in-the-hub.md)
(checks), [ADR 0075](../adr/0075-improvement-runs-with-a-writer-and-a-judge.md) (improvement), and
[ADR 0076](../adr/0076-align-evidence-and-improvement-to-multi-profile-hub.md) (multi-profile storage,
event versioning, and `RemoteHandler` / desktop boundaries).
Section 4 is the reference: settings, states, moves, exit codes and limits.

```mermaid
flowchart LR
  T[Plan table in the spec] --> R["agentink-cli check run, in the checkout"]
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
| States of a row, guards, the review report, `SpecChanged` v1->v2 upcaster | `internal/specflow/domain/` |
| Results, waivers, the owner's pass | `internal/specflow/recordcheck/` |
| Accepted plan · review rounds · writing an accepted change | `internal/specflow/acceptplan/` · `recordreview/` · `editspec/` |
| Cases, runs, strategy | `internal/orders/domain/`, `internal/orders/improve/` |
| What crosses between the two contexts (per-profile wiring) | `internal/app/improve_sources.go`, `internal/app/profile.go` |
| Verbs | `internal/cli/check/` |
| Panel | `desktop/ui/assets/app/spec-checks.js`, `orders-improve.js`, `orders-improve-map.js`, `settings/improve.js` |

## 1. Who does what

- `agentink-cli` runs commands and takes fingerprints, and sees by itself that a move is free. The hub stores
  results, takes a fingerprint when a move asks, and never runs a row.
- `specflow` owns rows, plans, waivers and the spec's file. `orders` owns runs, proposals and the
  strategy. They do not import each other (ADR 0001): `internal/app` hands `orders` the text of a spec and
  the owner's answers (replayed through `Store.ReplayProject` with ADR 0053 upcasters), and takes back an
  accepted change.
- Each profile in the multi-profile hub ([ADR 0070](../adr/0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md))
  owns its own `specflow.Checks` projection and its own per-profile `improve.json` (`layout.Profile.Improve()`).
  `ProfileRuntime.busy()` reports active improvement runs so the idle sweeper never evicts a profile mid-run.
- Owner-only acts (`POST .../checks/{row}/pass` and all `/v1/improve/*` routes) exist only on `webMux` behind
  `launchGuard`: `404` on the agent Unix socket, `403` on `RemoteHandler`, allowed on `ShellHandler` (`web.sock`)
  and loopback `WebHandler`. Agent-facing check/review `POST` routes are allowed on the agent socket and local web
  surfaces and return `403` on `RemoteHandler` (ADR 0076).

## 2. What is stored and what is computed

| Fact | Where | Rebuilt after a restart |
|---|---|---|
| Result of a row, waiver, accepted plan, acceptance at Done, review round, decision on a proposal | per-profile project event log (`events.jsonl`, versioned schemas under `contracts/events/`) | yes, by replay (with `SpecChanged` v1→v2 upcaster registered before `CheckVersions()`) |
| State of a row of an open spec | nowhere, computed from the newest result and the fingerprint | — |
| State of a row of a closed spec | in the acceptance event | yes, never recomputed |
| Whole output of a command | `.agentink/checks/` in the checkout, 14 days | no |
| Improvement runs and the strategy | per-profile private file beside `orders.json` (`layout.Profile.Improve()`, `0600`) | yes; a run that was going is marked interrupted |

## 3. Rules that are easy to break

- The spec's text, ticks and step are read in the folder that asks, never from the board's copy. The
  board's copy is the registered folder's, and work often happens in a worktree.
- `bump` comes before `move_card` and before anything is deleted, because `bump` can now refuse.
- A guard is data in `.agentink/workflow.json`. Once a project lists one transition, it has to list every
  move it allows, moves of a stage to itself included.
- The workflow file has two loaders, one for the board and one for the Workflow Studio. Both have to know
  a new guard and a new key.
- New settings go in after the new `agentinkd` runs, and out before it is replaced by an older one. This
  repository's went in on 2026-12-24. A branch made before that is not checked until it has `main`.
- A result counts in every checkout with the same files, so a second worktree does not hide the first.
- Exit code 0 is not enough for a row that names a Go test: with no matching test `go test` exits 0 too.
- A new browser event has to be listed in `desktop/ui/assets/core/sse-worker.js`, `desktop/ui/assets/core/realtime.js`,
  and `desktop/ui/testdata/sse-types.golden` (verified by `TestSSETypes_Golden`).
- The review report measures "missed" from the first moment a round had no open `blocks` or `should`, by the
  clock and not by the round's number. It reads `gate red:` lines of the spec's log beside the hub's own
  results, because a move made in a worktree leaves its red gate only there. No round handed over is said in
  words, never shown as 0 findings.
- The judge's instructions are an Order (`ord-improve-judge`). Its id is refused on the socket in every write
  of `internal/orders/manage/`: a new write route there has to refuse it too, or an agent picks its own judge.
- An accepted change is written only into the text the run knows: the hash is compared and the file written
  under one lock (`specstore.LockWrite` for a spec, the store's own for a prompt). `specguard.TextHash` leaves
  out the frontmatter and the log, so a `bump` does not end a run. The change goes into the run's `folder`;
  the board and `SpecChanged` (v2) follow only when that is the project's own copy.
- The programs get their prompt on stdin (`PromptOnStdin` in `internal/app/improve_sources.go`) and `claude` gets
  `CLAUDE_CODE_SAFE_MODE=1`. A new provider for runs needs both: no argument with the owner's text, no file the dialog does not name.
- The hub does not start (or refuses to open the profile) when `improve.json` cannot be read or names an unknown strategy. Repair or move the file.
- `history[].prompt` of an Order is the text a run's first accepted change replaced. A client that saves the history
  has to send it back, as `orders.js` does, or the way back is lost.
- The text is written before the decision is recorded. When the log then fails, the run still says
  *accepted* and the answer is an error that says the change is written.
- A stored `prod_status`, score or candidate is never evidence. A run shows a golden test as passed only
  after the model's output was judged in that run.
- An improvement can be tried for free. `just qa-improve` opens a hub in the browser whose `claude` and `pi` are
  stand-ins (`e2e/testdata/improve/bin`), and `just smoke-improve-rehearsal <spec>` makes both runs of G26 against them, then
  says what your own hub would send, to whom and in how many calls. Only `just smoke-improve-live <spec>` asks real models.
  A new kind of prompt needs an answer in `e2e/testdata/improve/answer.sh`, or the stand-in fails.

## 4. Reference

This guards against mistakes: a forgotten run, a result from other code, a test that matched nothing. It is
no protection from a hostile program with the owner's account, and no document or panel may claim more.

**The `checks` block of `.agentink/workflow.json`**, read from the folder being checked, or from the
registered folder when that file has none:

| Key | Meaning |
|---|---|
| `gate_command` | the project's own verification, the built-in row `gate`; required with `require_current_checks` |
| `ignore` | up to 32 repository paths left out of the fingerprint, a folder with a `/` at its end; the specs folder by default |
| `owner_places` | up to 16 places an agent may not record |
| `exempt` | up to 64 specs that were at Developer or later when the guards were switched on |

**The plan's table.** *Where* starts with the place: `local`, `browser` or one of `owner_places`. *Command* is one
command in backticks or starts with `by hand`. A row's identity is its id, Behaviour, Where and Command, so an
edited Result changes nothing and an edited Command makes the row *not run*. At most 100 tasks and 100 rows.

**When a command passes.** Exit 0, and for a command that names one Go test also `--- PASS: <name>`. 126, 127, a
signal, 30 minutes or code that changed meanwhile are *not run*.

| State | Way out |
|---|---|
| not run | a result, a waiver |
| confirmed, failed (basis: ran, seen, owner) | code edit → stale; row edited → not run; a newer result |
| stale | a result on this code, a waiver, the code back as it was |
| waived | row edited, a newer result; for `gate` also a change of the code |

The newest result on the current fingerprint counts. *Caught* (failed, then confirmed) and *unsteady* (both on one
fingerprint) are marks and change no state.

**What a move asks.** The first line that fits decides:

| Move | Passes when |
|---|---|
| free: back, blocked, the same stage, or closed there already | always; the hub is not asked |
| any, with `plan` waived; or QA and Done of an exempt spec with no accepted plan | always |
| Developer | the plan has no gap; it is stored as accepted |
| QA or Done with no accepted plan | never |
| QA | every accepted task is there and ticked; `gate` confirmed or waived |
| Done | every accepted row is there; `gate` and every row confirmed or waived; stored |
| Done again, to status `done` | the same rows on the code as it is now, read from the acceptance, because the close has cut the table |

**Exit codes of `agentink-cli check`:** 0 done or confirmed · 1 refused, failed or not run · 2 wrong usage · 3 no answer
from the hub, or no hub holds this project · 4 waits for the owner. `status` is 0 whenever it can be read.

**Evidence** for `seen` is a file up to 10 MB inside the checkout that the fingerprint does not count:
`.data/qa/<ID>/`. Taking a fingerprint keeps objects in `.agentink/checks/objects`; nothing prunes them, and
deleting the folder is safe.

**A findings file** for `agentink-cli check review`: `{"scope": "full"|"delta", "model", "findings": [{"id", "severity":
"blocks"|"should"|"note", "title", "where", "outcome": "fixed"|"accepted_risk"|"follow_up"|"not_real"|"spec_conflict"|"open"}]}`.
The same round sent again replaces the earlier one.

| Strategy | Writes | Judges | Text goes to |
|---|---|---|---|
| `claude_pair`, the default | `opus` | `sonnet` | Anthropic |
| `claude_gemini` | `opus` | a `gemini-` model through `pi` | Anthropic and Google |
| `one_model` | `opus` | `opus` | Anthropic |

**A run** is *running*, then *waiting* for the owner, then *closed*; or *failed*, *stopped*, *interrupted*, and none of
these three goes on by itself. It sends at most 60 cases and 96 KB, other choices and rejected proposals first. Every
fifth spec by a hash of its id is held back and serves only to check the judge. A proposal never touches the
frontmatter, `## Log`, `## Decisions` or `## Clarify`. A closed or archived spec cannot be a target.

**Limits:** a spec 128 KB and its extra file 128 KB, a prompt 64 KB, an answer of a model 256 KB, a call 5 minutes ·
8 kept proposals · 10 golden tests · the newest 50 finished runs · 8 KB of a command's output in an event.
