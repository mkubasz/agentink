# Mission folders, changes and review

How the hub keeps two missions out of each other's files, schedules dependency-aware overnight runs, says what one mission changed, and lets the
owner send it back. Built in [INK-27](../specs/archive/INK-27-mission-isolation-change-review-and-verification.md) and extended in [INK-73](../specs/INK-73-dependency-aware-mission-queue-and-pre-clarified-overnight-runs.md).
Decisions and their reasons: [ADR 0033](../adr/0033-one-mission-per-folder-and-worktrees-by-choice.md)
(folders and worktrees), [ADR 0034](../adr/0034-mission-changes-by-evidence-and-reviews-in-the-hub.md)
(evidence and reviews), and [ADR 0077](../adr/0077-dependency-aware-mission-queue-pre-clarify-and-declarative-spec-flow.md)
(dependency queue, read-only pre-clarification, and unattended completion). This note holds the rules that the code follows and that a reader cannot see in
one place.

```mermaid
flowchart LR
  L[Launch] --> F{Folder free?}
  F -- yes --> A[Agent works]
  F -- wait --> Q[Queue] --> A
  F -- own directory --> W[Worktree and branch] --> A
  A --> C[Changes: this mission / other]
  C --> R{Finish review}
  R -- send back --> A
  R -- accept --> E[Mission closed, folder free]
```

| Part | Code |
|---|---|
| Folder rule, queue, restart, requeue, release | `internal/agents/dispatchmission/`, `internal/agents/domain/folder_queue.go` |
| Worktree: make and remove | `internal/platform/gitworktree/`, `internal/agents/cleanworktree/` |
| Evidence and the recorder | `internal/agents/domain/authorship.go`, `internal/agents/recordchanges/` |
| Reading a repository | `internal/platform/gitrepo/` |
| `GET /v1/missions/{id}/changes` | `internal/app/mission_changes.go` |
| Review | `internal/agents/reviewchanges/`, `internal/web/assets/app/mission-review.js` |
| Text cleaning | `internal/platform/plaintext/`, `internal/web/assets/core/plain-text.js` |

## 1. Who holds a folder

- The folder is the root of the registered project, with links resolved. A mission in a subfolder holds
  the whole project. A mission in its own worktree holds only that directory.
- A mission holds the folder from `MissionLaunching` until its end is **confirmed**, also while it waits
  for a prompt. Launch and reopen reserve the folder under one lock before they call Rex.
- A terminal session, a Scout and the hub's own data folder are outside the rule.
- `share_folder` starts the next mission anyway. It does not pass a silent Rex or launching switched off.

**A waiting mission** says why in `waits_for.reason`:

| Reason | It waits for |
|---|---|
| `folder` | the mission that holds the folder |
| `folder_unsure` | proof that a mission the hub lost sight of is over |
| `slots` | the limit of active missions |
| `runtime` | the first answer of Rex after a restart of the hub |
| `launching_off` | the owner to switch launching on |
| `dependency` | an upstream parent mission in `depends_on` to finish cleanly |
| `dependency_blocked` | an upstream parent failed, stopped, ended unconfirmed, or ended dirty (`EndDirty > 0`) |
| `not_before` | the mission's scheduled UTC `not_before` timestamp |
| `pre_clarifying` | the read-only pre-clarification pass to finish |
| `prep_questions` | the owner to confirm open Inbox questions from pre-clarification |
| `prep_failed` | the owner to retry or stop after a failed/interrupted pre-clarification pass |

A mission whose folder is free never waits behind one whose folder is taken, and a mission blocked on `dependency`, `dependency_blocked`, `not_before`, `pre_clarifying`, `prep_questions`, or `prep_failed` never claims `claimed[folder]` (eliminating head-of-line folder starvation). While something waits with `runtime` or `folder_unsure`, the dispatcher asks Rex every 30 s, outside its lock; `dispatchLoop` wakes `not_before` missions via a single managed timer (zero per-mission goroutines).

**Unattended completion & pre-clarification (ADR 0077):** Interactive Rex sessions stay inspectable (`exit.on_completion: false`) and finish cleanly via `agentink-cli mission finish [id]` (detaching from HTTP request cancellation via `context.WithoutCancel` before closing the Rex block) or opt-in `auto_exit` (`-p` / `exit 0`, allowed only with `skip_permissions: true` on `agy`/`claude`, or `pi`). Optional two-stage read-only pre-clarification runs a headless CLI with `AGENTINK_HOOK_DISABLE=1`, stripped `REX_*`/`HERDR_PANE_ID`, and zero shell/write tools, validates strict JSON questions against `contracts/question.schema.json` before posting to Inbox (`agent: {"orchestrator": "none"}`), and injects only `question_id` + `agentink-cli answer <id> --json` references (Security Guardrail #13) within `MaxPromptBytes` at execution dispatch. See [mission-queue-and-preclarify.mmd](diagrams/mission-queue-and-preclarify.mmd).

**An unconfirmed end** (`end_unconfirmed`) is set when Rex missed three polls, when a launch or reopen was
cut after the hub had asked Rex for the pane, when the mission was stopped during its launch, when Rex
refused the stop, or when a restart caught it in `launching`. `MissionEndConfirmed` ends it: `by: rex` when
`Inspect` on the known handle says that the pane is gone or its program ended, `by: owner` when the owner
presses "Free the folder". The hub never looks for the pane by label, because agents rename their sessions.
A mission with an unconfirmed end cannot be reopened.

**Restart.** The hub rebuilds the queue from the event log, oldest first; the `missions` table in DuckDB is
a copy of that log and never its source (ADR 0012). Nothing restored starts before the listeners are bound
and Rex has answered once. `inkd.lock` in the data folder keeps a second hub out. A mission launched after
that, or freed by the owner, starts at once, and fails with Rex's words when Rex is silent then.

## 2. A mission's own worktree

- Directory `<project>/.agentink/worktrees/<mission-id>`, branch `agentink/<mission-id>`, made from the
  project's `HEAD` when the mission's turn comes — or, for a dependent mission with a single clean worktree parent `A` (`status == finished`, `!end_unconfirmed`, `end_dirty == 0`), branched directly from `A`'s final commit on `agentink/<A>` without auto-merge (ADR 0077). Repository hooks are off while git makes or removes it.
- **Removing it** refuses with `KeptForDependent` (`reason: "dependent"`) while any `queued` or `launching` mission lists this mission in `depends_on`.
- Refused for a mission that leads a spec (`spec_id`, the `spec-flow` workflow, or `/spec` in the prompt),
  because the hub reads specs from the project folder. INK-29 lifts this. The rule is one domain function.
- A mission is reopened in its worktree only when git knows the directory as a finished one. Otherwise the
  agent's git would work on the project's files.
- **Removing it** is the owner's button. The hub refuses, and lists every reason at once, while the mission
  is live or unconfirmed, or when uncommitted, untracked or unmerged work would be lost. Ignored files need
  a second confirmation of the same list. It never uses `--force`, and deletes the branch with
  `git branch -d` only. No answer from git counts as an error, never as zero.
- "Unmerged" means not in the project's `HEAD`, so a branch merged by squash keeps the refusal.
- Nobody removes a worktree on a timer.

## 3. What a mission changed

The recorder looks at the folder at the start, at each `turn_end` and at the end. It stores each changed
path with its sha256, its modification time and its evidence, beside the mission's activity. It must not
delay or fail a launch, a turn or an end; a look that git did not finish in 2 s is `incomplete` in `notes`.

A path is the mission's when one of these holds:

1. `hook`: its file tool wrote it.
2. `commit`: it is in a commit made, within 1.5 s, during a recorded shell command that names a committing
   git command.
3. `mtime`: it was written, within 0.5 s, during a recorded shell command.
4. `directory`: it changed in the mission's own worktree.

Rules that keep this honest:

- When commands of two missions fit, rules 2 and 3 name nobody.
- A command longer than 10 minutes, or one that asked for a permission and has no recorded end, is no
  evidence.
- Evidence is never withdrawn, so a later commit by somebody else changes nothing.
- The difference between two trees is never used to find commits: a switch of branch would list the work of
  others.

| Group | Holds |
|---|---|
| `mission` | paths with evidence for this mission |
| `other` | the rest changed between start and end, with `why`: `unknown`, `mission:<id>` or `commit_outside` |
| `before` | paths uncommitted at the start and the same now |

After the end the list and the groups stay as they are; a file edited later gets `changed_after_end`.
`notes` says when the answer is weaker than usual: `not_started`, `no_start` (a mission from before
INK-27), `base_gone`, `dir_gone`, `incomplete`.

**Reading runs nothing.** Every git call for a diff or a file version runs with `core.fsmonitor=false`, with
each configured filter emptied and not required, and with `--no-ext-diff --no-textconv`. It writes no
index, takes no lock and runs no hook. The panel may read a file at a commit only when this mission's
changes named that commit for that path.

## 4. Review

One open review per mission, on the subject `review/<id>`. `ReviewFinished` closes it and the next comment
opens another. Only the panel's listener writes; the socket and `ink review show` read.

- A comment keeps its lines, a quote and the sha256 of the side it was written on. Same sha256: it stands.
  Another one, and the quote occurs exactly once: it moves there. Otherwise it is `outdated` and shows its
  quote. The hub decides this, not the panel.
- **Send back** types one line into the agent's pane: the review's id, the mission's id and
  `ink review show <id>`. No path and none of the owner's words are in it (security.md, row 13).
- **Accept** changes no file and no branch. For local missions (`Host == ""`) with `Close: true`, it finishes cleanly via `Finish` (`EventMissionFinished`), freeing the folder and unblocking waiting dependents (ADR 0077); remote host missions (`Host != ""`) keep `Stop` (`EventMissionStopped`). When the end is not confirmed the answer says so.
- A delivery that cannot happen ends as `ReviewDeliveryFailed` with a reason: a held folder, an agent that
  waits for a permission (the line and its Enter would answer it), a mission on another machine, a restart
  of the hub. Nothing is sent again by itself; the owner presses the button.

## 5. Text on the screen

`plaintext.Clean` removes ANSI sequences and control characters and writes characters that do not show as
`‹U+202E›`. Where it is applied: security.md, row 31. Two rules to keep when a route or a view is added:

- Paths and quotes stay raw in the API, because they come back in requests. The panel cleans them where it
  shows them.
- A text that the panel edits and sends back stays raw as well, or the marks would be saved as words.

## 6. Left out

Adopting a pane after a lost launch (INK-25), the mission's report (INK-26), a worktree for a mission that
leads a spec (INK-29), changes of missions on other machines (INK-19), merging and pull requests (the
owner's).
