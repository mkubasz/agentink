# INK-2 — Evidence for specs and improvement runs: implementation contract

The one extra file of [INK-2](INK-2-evidence-backed-spec-flow.md); deleted at the close, when its
scenarios live on as tests. It replaces the contract of November 2026, which described a separate Go
controller (D6, superseded by D12); that text is in Git history and in the ticket's `history.md`.
MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

**Words.** *Row*: a line of the plan's gate table. *Folder*: the checkout a command runs in, the
project's registered folder or a worktree of it. *Fingerprint*: one id for the code in a folder.
*Accepted plan*: the rows and tasks the hub stored when the spec entered Developer.
*Owner place*: a gate place only the owner starts. *Closed*: Done was accepted with status `done`, and
the spec's step is still done.

**Which copy of the spec.** Its text, ticks and step are read from the file with that id in the folder
that was sent, found under the project's specs folder there, also when the hub has never seen it. So a
spec that is written and built in a worktree is judged by the worktree's text. Results, waivers and
acceptances belong to the spec's id and not to a folder.

## 1. Scope and trust

- `inkd` MUST NOT run a row's command. `ink check run` runs it in the caller's process and folder.
- This guards against mistakes: a forgotten run, a result from other code, a test that matched nothing.
  It is not protection from a hostile program with the owner's account, which can write to the socket,
  to the loopback port and to the log, and can answer a question as the owner. Documents and the panel MUST NOT claim more.
- A confirmed row says that its command passed on this code. It does not say that the test is good.
- `internal/platform/eventlog` is not changed. Remote hosts are out: on a host `bump` asks nothing and
  says *not checked: a host has no spec routes*. When INK-19 lets a host move specs, no result can come
  from there and a guarded project would refuse every such move. INK-19 has to settle that first.
- Improvement text (a spec, a prompt, the owner's answers) goes only to the companies the start dialog names.

## 2. Settings: `.agentink/workflow.json`

Two new guard names for `transitions[].guards`, and one new optional block:

| Name | Meaning |
|---|---|
| `require_accepted_plan` | the plan is complete; the hub then stores it as accepted |
| `require_current_checks` | the target stage's `terminal` flag chooses: not terminal → every task ticked and `gate` current; terminal → `gate` and every row current |

| `checks` key | Type | Default | Meaning |
|---|---|---|---|
| `gate_command` | string, 1–500 | required when a transition uses `require_current_checks` | the project's own verification, the built-in row `gate` |
| `ignore` | up to 32 repository paths; a folder ends in `/` | the project's specs folder | left out of the fingerprint |
| `owner_places` | up to 16 names | `[]` | places an agent may not record |
| `exempt` | up to 64 spec ids | `[]` | specs at Developer or later, not closed, when the guards were switched on (D5) |

- Paths in `ignore` MUST be relative, with no `..`, no wildcard and not the repository's root.
- A transition MUST NOT name both guards; that makes the file invalid.
- Both loaders (`domain/workflow.go`, `domain/workflowkit/presets.go`), the JSON schema and
  `api.WorkflowDefinition` MUST accept the names and the block, and a save from the Workflow Studio MUST
  keep them. An invalid block makes the file invalid, which refuses every move, as an invalid file does today.
- Whether a move made by the hub is guarded comes from the registered folder's file. The `checks` block
  comes from the folder being checked, or from the registered folder when that file has none. In a checkout
  whose own file has no guard `bump` asks nothing, so a branch made before the switch is not checked until
  it takes the settings from `main`.

agentink's transitions. An exact `from` wins over `*`; a listed project MUST list every move it allows:

| From | To | Guard |
|---|---|---|
| `*` | backlog, analyst, researcher, architect | — |
| developer, qa, done | developer | — |
| `*` | developer | `require_accepted_plan` |
| qa, done | qa | — |
| `*` | qa | `require_current_checks` |
| `*` | done, also from done | `require_current_checks` |

agentink's block: `gate_command` `just gate` · `ignore` `["docs/"]` · `owner_places`
`["live Rex", "devices", "orb", "paid"]` · `exempt` the specs whose step is developer, qa or done with
another status than done, on the day of the switch. `.agentink/village.json`, which the panel writes, is
not left out: D18 names `docs/` only. A change there costs a gate run, and the refusal names the file.

## 3. The plan `ink` reads

The plan is the `## Plan` people read: task lines `- [ ] 1. <task> — D1 · proved by <commands>`, one or more
commands, each in backticks, and the table `| # | Behaviour | Where | Command | Result |`. There is no second, machine-only copy.

- *Where* starts with the place: the text before the first comma. Known places are `local`, `browser` and `owner_places`.
- *Command* is one command in backticks and nothing else, or starts with `by hand`. `\|` in a cell is `|`.
- Only a `local` row with a command is run. A `browser` row and a `local` row by hand are recorded with `seen`.
- A **gap** is: no task or no row; a task without a proof; a named decision that `## Decisions` does not
  hold; a repeated or missing row id; an empty Behaviour; an unknown place; a Command of neither form;
  a box that is not a task of the list; more than 100 tasks or 100 rows.
  Every gap is reported at once, each with its line and a `Fix:`.
- A task that names no decision is not a gap, so a `fix` with one task and one row passes.
- A task has a number, or is QA's `- [ ] fix: <row id> — <what was red>`, whose proof is that row. `spec-qa.md` writes it so.
- `ink check plan` without `--accept` reads the file itself and needs no hub.
- A row's **identity** is its id with its Behaviour, Where and Command, spaces normalised. Result and ticks are not in it.
- Ids `gate` and `plan` are the hub's own rows and MUST NOT be used in a table.

## 4. Fingerprint

A Git tree id of what is in the folder: every tracked file, also one that `.gitignore` matches, and every
untracked file that is not ignored; name, mode and content; a symlink by its target; minus `ignore`.

- It MUST be the same after a commit, a stage, a `touch`, or an edit under `ignore`, and in two folders with the same files.
- It MUST change after an edit, a new, a deleted or a renamed file, also one marked `assume-unchanged`.
  So every file is hashed from disk and Git's cached state is not trusted.
- Taking it MUST NOT write to the repository: a temporary index, and new objects in
  `.agentink/checks/objects` of the folder, with the repository's objects read as an alternate. Whoever
  writes there first, `ink` or the hub, calls `gitworktree.Exclude` before. Git runs with
  `gitrepo.Reader`'s settings: no hooks, no filters, no optional locks.
- It covers the whole checkout, also when the project is registered at a subfolder. Commands run in the project's folder.
- Another repository inside the folder and an ignored file are not part of it. `ink check run` names the
  first kind it finds. A submodule counts by its commit.
- Changed files between two fingerprints come from `git diff-tree` while both trees exist; otherwise the
  answer is *not known* and never an empty list.
- Opening a spec in the panel takes one too, also in a project without guards, so the folder then gets
  `.agentink/checks/objects` and a line in `.git/info/exclude`. Nothing prunes the objects; deleting the folder is safe.
- Measured with a script of this shape on agentink: 1461 files, 0.2 s, no object written to `.git`.

## 5. States of a row

| State | Way in | Way out |
|---|---|---|
| not run | in the plan, no result for this identity (a run that could not start (126, 127) or was interrupted is only printed: nothing is stored, and an older result stays) | a result, a waiver |
| confirmed | *ran*: §6 pass · *seen*: evidence · *owner*: the owner's pass, all on this fingerprint | code edit → stale · row edited → not run · newer result |
| failed | *ran*, *seen* or *owner* said it does not work, on this fingerprint | code edit → stale · row edited → not run · newer result |
| stale | the newest result is from another fingerprint; it keeps saying *last: confirmed* or *last: failed* | a result on this fingerprint, a waiver, the code back as it was |
| waived | the owner chose the waiving option of the hub's question about this row | row edited, or a newer result |

- With several results for one identity, the newest **on the current fingerprint** counts; if there is
  none, the row is stale by the newest of all. So one worktree does not hide another.
- A row whose command and place equal another row's, `gate` included, shares its result. It does not share a waiver.
- A waiver of `gate` holds only for the fingerprint the question was asked on; the question says so. A
  waiver of another row holds until the row's way out above, and is shown with its date and the number of
  files changed since.
- `run --all` skips a waived row and says so. Only a run that names the row ends its waiver.
- `plan` waived means the owner lets this spec go on without promises: both guards then pass.
- Two marks come from history and change no state: *caught* (failed, later confirmed with the same
  command) and *unsteady* (both outcomes on one fingerprint).

## 6. `ink check`

Exit codes: **0** done, or confirmed · **1** refused, failed or not run, with the state printed ·
**2** wrong usage · **3** no answer from the hub, or no hub holds this project · **4** waits for the owner.
Every verb takes `--project` and `--json`. The folder is the checkout around the current directory, and the
project is the one whose registered folder has the same Git common directory.

| Verb | Does |
|---|---|
| `plan <ID> [--accept]` | lists gaps, 0 when none; `--accept` stores a complete plan as accepted (§8) |
| `run <ID> <row>… \| gate \| --all` | runs local rows, equal commands once; 0 only when all are confirmed or waived; `--all` names on stderr the rows it cannot run and that are not confirmed, and is then 1 |
| `status <ID>` | every row with state, basis, folder, changed files; always 0 when it can be read |
| `ready <ID> --for developer\|qa\|done [--status <s>]` | the question a move asks (§8); stores the accepted plan or the acceptance |
| `waive <ID> <row> --why "…"` | asks the owner (§9); 4 while unanswered, 0 when waived, 1 when refused |
| `seen <ID> <row> --saw "…" --evidence <file>… [--failed]` | records what a browser or a hand showed |
| `review <ID> --round <n> --findings <file>` | hands over a review round (§11) |

`run`:

1. Asks the hub for the rows first, so a silent hub costs no test time (3). At step done they are the rows
   of the acceptance, so they can be run after the close has cut the table.
2. Takes the fingerprint, runs `bash -o pipefail -c <command>` in the project's folder there, takes it again.
   A different one after the run is *not run: the code changed during the run*, with the files.
3. **Pass** means exit 0, and for a command that names one Go test (`go test … -run '^X$'` or
   `just test-one <package> X`) also a line `--- PASS: X`. `--- SKIP: X` and *no tests to run* are not a
   pass. 126, 127, a signal and the time limit (30 min, `--timeout`) are *not run*, with the reason or the missing tool.
4. Writes the whole output to `.agentink/checks/<row>-<result id>.log` (0600, kept out of Git by
   `gitworktree.Exclude`, removed after 14 days by a later run) and sends the hub the last 8 KB,
   redacted. When something was cut, the text says how much.
5. If the hub is gone after the command, the exit is 3, the log stays, and running the row again is the
   retry. A result carries an id made by `ink`, so one sent twice is stored once.

`seen` MUST have a line of what was seen and at least one existing, non-empty file up to 10 MB. The file
MUST NOT be one the fingerprint counts, because saving it would make every other row stale, and it MUST be
inside the checkout after links are resolved, because the hub reads no other file for a client: both are
refused with `Fix: keep it under <checkout>/.data/qa/<ID>/`, a folder that taking a fingerprint keeps out of Git.
The hub reads the file itself and keeps path, size and SHA-256. `seen` refuses a runnable row and an owner
place, and code that changed since the rows were read (409).
`run` refuses `browser`, by-hand and owner rows and prints what to do instead.

## 7. Routes and events

Under `/v1/projects/{slug}/specs/{id}`; on the socket and on the web unless said otherwise:

| Route | Body → answer |
|---|---|
| `GET /checks?folder=` | rows, states, the `checks` block, accepted plan's date |
| `POST /checks/plan` | `{folder}` → stored, or 409 with gaps or with dropped rows |
| `POST /checks/{row}/results` | `{result_id, folder, identity, basis, outcome, exit_code, fingerprint, tail, evidence}` → state |
| `POST /checks/ready` | `{folder, for, status}` → 200, or 409 (§8) |
| `POST /checks/{row}/waiver` | `{folder, why, agent, mission_id}` → question id; the open question again when one is waiting |
| `POST /review-rounds`, `GET /review-report` | §11 |
| **web only** `POST /checks/{row}/pass` | `{folder, fingerprint, identity, reason, outcome}` → confirmed or failed, basis *owner*; 409 when the code or the row's words are no longer the ones the panel showed (an edit under `docs/` changes the words and not the fingerprint), and when the spec is closed in the copy the panel reads, whichever copy the form was opened on: its rows stay as they stood then, and the panel drops an open form and says so |

- `ink`'s MCP move takes the spec's hash from the hub right before it moves, as `ink spec move` does.
- `MoveSpecRequest` gains an optional `folder`. Without it the hub checks the folder of the spec's newest
  result or accepted plan, whichever is later; once the spec is closed, and until there is a new plan, the
  folder where it was closed, which is the registered one for a close by the hub and for a closed spec that
  the hub took back. A folder that is gone gives the registered one. A spec that never gets a plan is read in
  the folder of its close for good when no folder is named, as in the panel; `ink` always names its own. The move itself still writes the registered folder's
  file, and its *from* is the step in that file.
- A folder MUST have the registered folder's Git common directory after links are resolved; else 400.
- **Web only** routes are mounted on `webMux` behind `launchGuard` and MUST NOT exist on the socket (404).
- Git runs before the specs' write lock is taken; the spec's hash is checked again under it. Git that
  fails or takes over 10 s refuses the move and says so. It is never a pass.

Events on subject `spec/<ID>`, folded by `bus.Subscribe`, so a restart gives the same states:
`SpecPlanAccepted` (rows, tasks, gate command, folder, fingerprint) · `CheckRecorded` (the result above) ·
`CheckWaiverAsked` (row, identity, question id, why, state, fingerprint) · `SpecDoneAccepted`
(folder, fingerprint, commit, every row with its state and basis, `closed`: status `done` was asked for,
`in_done`: the spec stood in its last stage already, `let_through`: the flow closed it under line 2 or 3
of §8, and `rows` is empty) · `ReviewRoundRecorded`. An accepted plan or an
acceptance equal to the newest one is not written again. `SpecChanged` says `checked` when the
hub's move to Done rests on judged rows and was not let through by line 2 or 3, and `was_done` when the
spec had status `done` in its last stage before the move. On `spec/<ID>` for a spec, on
`project/<slug>` for a prompt: `ProposalDecided` (run, target, old and new text up to 2 KB each, why up to 600
characters, decision, reason). Of a longer text it is the part around the first difference, with a line that says so. All six join
the enum of `contracts/event.schema.json`. An older `inkd` MUST still start on such a log.

New browser events `spec_checks_changed` and `improve_changed` MUST be listed in both
`core/sse-worker.js` and `core/realtime.js`. An open spec is also read again after its `SpecChanged`, so after
a log line too: the hub does not say there whether a row reads otherwise.

## 8. What a move asks, and how a refusal reads

`ink check ready` decides from the checkout alone whether a move is free: its settings, and the step in its
copy of the spec, read as the board reads it (a spec with status `todo` is in Backlog). For the rest it asks the hub.
**The first line that fits decides:**

| # | Case | Passes when |
|---|---|---|
| 1 | a free move, or a target other than Developer, QA, Done, or Done for a spec that has status `done` there already | always; the hub is not asked |
| 2 | `plan` is waived | always |
| 3 | to QA or Done, exempt, no accepted plan | always, as today |
| 4 | to Developer | no gaps; the plan is stored as accepted |
| 5 | to QA or Done, no accepted plan | never: `Fix: ink check plan <ID> --accept` |
| 6 | to QA | no gaps; every accepted task is still there; every task ticked; `gate` confirmed or waived |
| 7 | to Done, step not yet done | no gaps; every accepted row is still there or waived; `gate` and every row confirmed or waived; the acceptance is stored |
| 8 | to Done, step already done, status not yet | `gate` and every row **of the acceptance** confirmed or waived on the code as it is now |

- Line 8 is the close's last move. The plan is cut by then, so the table is not read. When only `docs/`
  changed since line 7 every row is still current. When `main` was taken in between, the rows run again.
- **Accepting again.** On the way in from an earlier stage a complete plan replaces the accepted one; the
  event names the rows that went, and the panel shows them. With `--accept` at Developer or later a dropped
  row is refused until it is back or waived. New and edited rows are taken in and are *not run*.
- **A close ends the plan** (D26). From then on every copy of the spec that does not stand at Done has no
  accepted plan, in whatever folder, whether it came back or stayed behind: line 5 asks for a new one, and
  the old rows are not asked for. The hub does not have to know that a spec was reopened. A plan accepted
  after the close holds, and a copy at Done keeps showing the close.
  A spec is closed by the hub's own move to status `done`, or by the flow's last move: an acceptance with
  status `done` of a spec whose step is done already (line 8). Any other acceptance closes nothing. When
  the hub moves a done spec back and holds a yes to status `done` and no close at all, that yes was its close. A later close with that one
  move alone, straight from QA, is known only in the folder it was asked from; the flow always makes two.
  A copy that stayed behind the flow's close goes to Done by merging: the refusal names the folder.
- A row that was edited after acceptance is *not run*, and the panel says *edited after the plan was accepted*.
- A closed spec shows the states stored at Done and is never computed again. A move that leaves it done in
  the same stage, as a note on its card does, asks for nothing, stores no acceptance and touches neither the
  close nor a newer plan.
- In a workflow with two last stages a move from one to the other changes nothing when the target has no guard.
  With the guard it is a close of its own, and ends the newest accepted plan. It is judged by that plan, or in a
  copy that stands at Done already, by the rows that copy was closed with. The spec stays closed meanwhile, so
  the panel takes no result; a row the owner has to pass needs the spec back in an earlier stage, or a waiver.
- A spec let through by line 2 or 3 was not judged, so its rows stay computed after the close too. It is
  the newest close all the same: the rows of an earlier one are not shown.

A refusal is HTTP 409: `error` (one line, so an old client still prints it), `guard`, `missing[]` (row,
state, last, why, up to 20 changed files, how many more) and `fix[]`. `ink` prints:

```
refused: INK-7 -> QA needs 1 more result
  gate   stale (last: confirmed 11:40)   changed: internal/app/app.go, justfile
Fix: ink check run INK-7 gate
```

`ready` exits 1 for that, and 4 when only unanswered waivers are missing.

## 9. Waiver and the owner's pass

- The hub writes the question itself, in Polish, on the spec: the row's Behaviour, its state, the files
  changed since, the agent's `--why` marked as the agent's words. It carries the asking agent and mission
  as a question of `ink ask` does (`cmd/ink/ask.go`, `withAgent`), so the answer wakes that agent. Options: **A** "Nie, ma zostać
  sprawdzone" (recommended), **B** "Tak, przepuść bez wyniku".
- Only a confirmed **B** on the question the hub recorded waives. **A**, a free-text answer without an
  option, a withdrawn question and any question made with `ink ask` waive nothing.
- A second `waive` for a waiting row returns the same question. After **A** a new one MAY be asked only
  once the fingerprint or the row has changed.
- **How it ends.** A waiver belongs to one wording of the row. A result made after the answer ends it, and so does one made
  while the question waited when it shows something else than the question told the owner. A waiver of `gate` also
  ends with the next change of the code. On code where the row is confirmed the result is shown, not the waiver.
- `plan` can be waived only while no whole plan is accepted. The question says that the hub then asks for no plan and no
  result of this spec, at QA and Done too.
- The question is written first and `CheckWaiverAsked` after it. A hub that dies in between leaves a question
  whose answer waives nothing; asking again makes a new one.
- `run --all` leaves waived rows out and names them on stderr; a run that names the row ends its waiver.
- The panel's pass needs a reason of 1–500 characters and stores *owner* as the basis. It is the way a
  row in an owner place gets its result.

## 10. The flow

- `bump developer|qa|done …` first looks for a guard name in the checkout's `.agentink/workflow.json`.
  None: it goes on as today and calls nothing. One: `ink check ready <ID> --for <step> --status <status>`,
  with 15 s for an answer; any exit other than 0 stops `bump` before the spec, the index and the summary
  are written, and prints `ink`'s words.
- A free move (`qa → qa`, `qa blocked`, `qa → developer`, `developer → developer`) goes on when the hub is
  silent. A guarded one stops with 3. A `fix` enters Developer from Backlog, so its move is guarded. A
  guarded checkout with an `ink` that lacks `check` stops, with `Fix: just build`.
- In every brief `bump` comes first, and `move_card` and the deletion of the summary only after it
  succeeded. Otherwise a refusal would leave the card in the next column and the summary gone.
- Order at the end: `bump done doing` asks with the plan whole (line 7); the close cuts the plan; `bump done done` asks again (line 8).
- It MUST behave the same in bash and zsh and from a worktree. `just flow-test` joins `just gate`.

**Rollout:** 1. merge part 1 with no settings; 2. the owner rebuilds and restarts `inkd`, `ink status`
shows the commit; 3. only then `.agentink/workflow.json` gets the transitions and the block, in its own
commit; 4. INK-2's own plan is accepted. An older `inkd` refuses every move in a project with the new
names. **Back:** revert the settings commit first, then the binary. Stored events stay and do no harm.

## 11. Review rounds and the report

A findings file: `{"scope": "full"|"delta", "model": "…", "findings": [{"id", "severity":
"blocks"|"should"|"note", "title", "where", "outcome": "fixed"|"accepted_risk"|"follow_up"|"not_real"|
"spec_conflict"|"open"}]}`, up to 200 findings; a model and an id up to 100 characters, a title and a place up to 500. The same round sent again replaces the earlier one, so
outcomes can be filled in later.

The report calls no model and blocks nothing (D16). It shows, for a spec at Done:

- rounds, and findings by severity;
- **right** (`fixed`, `accepted_risk`, `follow_up`), **wrong** (`not_real`, `spec_conflict`), still open;
- **missed**: the different rows that failed, or that a `gate red: <rows>` line of the spec's log names,
  after the first round with no open `blocks` or `should`. The log is used because a move made in a
  worktree never reaches the hub, and `spec-qa.md` always writes that line. The log is read in the registered
  folder and in the one of the newest result, since a line written in one need not have reached the other;
- "no review round was handed over" when there is none. It MUST NOT show 0 findings instead.

## 12. Improvement runs (Orders)

All routes of this section are **web only**: `GET`/`PUT /v1/improve/settings` · `POST /v1/improve/runs`
`{kind: "spec"|"prompt", project, spec_id|order_id, folder?, writer?, judge?}` → 202 · `GET /v1/improve/runs[/{id}]`
· `POST …/{id}/proposals/{n}/accept` · `…/reject {reason?}` · `POST …/{id}/stop`
· `GET /v1/improve/preview?kind=&project=&spec_id=|order_id=&folder=`: what a run would work on, how many cases
and calls, and every checkout that has the spec. It asks no model and keeps nothing; what would stop the run
is its `problem`, so that another checkout can be chosen.

**Strategy (D19).** `strategy` is one of the three; another value is 400 naming them:

| Value | Writes | Judges | Text goes to |
|---|---|---|---|
| `claude_pair` (default) | `claude-cli`, `opus` | `claude-cli`, `sonnet` | Anthropic |
| `claude_gemini` | `claude-cli`, `opus` | `pi-cli`, a `gemini-` model of the built-in catalog, at first `gemini-3.5-flash-lite` | Anthropic and Google |
| `one_model` | `claude-cli`, `opus` | the same | Anthropic |

It is chosen in Settings, kept with the runs and survives a restart. The start dialog opens on it, names
writer, judge, each company, the number of calls, whether they cost money and how many of the owner's
decisions are sent, and MAY change the pair for that run only. A chosen model that is not available, or
one whose program can use tools (`agy`, `codex`), means no start and no fallback. `claude` runs with
`--tools ""`, an empty strict MCP config and `AGENTINK_HOOK_DISABLE=1`; `pi` with `--no-tools`.
The models are kept with the strategy. A run does not read the provider's model or extra arguments in
Steward's settings, because those can be changed over the socket and would move the text to another company.

**Life of a run.** One *running* at a time over the whole hub; a second start is 409. A run that waits for
the owner holds nothing up. Stored in one file beside `orders.json`, 0600, written whole through a rename;
waiting runs and the newest 50 finished ones are kept.

| State | Way in | Way out |
|---|---|---|
| running: before, writing, after | start | waiting · failed · stopped · interrupted |
| waiting for the owner | the judge scored *after* | closed when every proposal is decided, or by stop |
| closed | every proposal decided, or none was kept | none |
| failed | a call failed, timed out (5 min), or gave no valid JSON twice | none; start a new run |
| stopped | the owner | none |
| interrupted | `inkd` ended or restarted during *running* | none; never resumed by itself |

`App.Close` cancels the running call and waits for the worker. A spec run makes 3 calls, 6 at most when
answers cannot be read. With no model the answer is *no model, no score* (D25), never a number.

**Cases (D14)** are read from the event log at every run, for the run's project:

| Kind | From |
|---|---|
| recommended · other · no recommendation · no choice | a confirmed answer and its question |
| stamp | an approval or a refusal by stamp, with no option chosen |
| rejected proposal | `ProposalDecided`, with the owner's reason |

Not cases, and not counted as rounds: the hub's own waiver questions. Not sent: the answers of the spec
under improvement, which stand in its text and would count as respected on both sides. Its own rejected
proposals do not stand there, so they are sent, also when the spec is held back.

A run sends at most 60 cases and 96 KB, *other* and *rejected* first, then the newest, and says how many
were left out. Every fifth spec by a hash of its id is **held back**: its cases are never sent in an
ordinary run and serve only to check the judge. **Extra rounds** of questions are counted per actor from
the spec's step when the round's first question was asked; an unknown step is counted as *unknown*, not
dropped. Questions with no round name that one actor asks are one round until one of them is answered. The
start dialog and the run's view show them in one line ("extra rounds: architect 9, analyst 2, in 31
specs"), and the writer gets the same line.

**Judge.** Its prompt is the Order `ord-improve-judge`, versioned like any other and created from a
built-in text at first use. On the socket `PUT`, `DELETE` and an import of this one Order are refused (403),
so its instructions change only in the panel. For each case it answers respected, not respected or does not apply, with a
line of why; a case it skips is *no answer*, never respected. Numbers are counts, "9 of 11". A run whose
target is this Order predicts the held-back cases, one more call with the prompt before and one after. They
go in the same order and under the same limit as cases, and how many were left out is said. The panel shows
the hits beside "always the recommended" on the same cases (`held_back_check`). When the judge has fewer, the panel says that it is weaker than the rule.

**Proposals (D15).** The writer returns up to 8 of `{old_text, new_text, why, cases[]}`. A proposal is
dropped, and shown as dropped with its reason, when: `why` is empty; it cites a case that was not sent, or
no case at all, so that nothing can test it; the text would be over its limit; eight are kept already; it does not go together with a kept one before it;
`old_text` is not in the text exactly once, where in a spec the frontmatter and `## Log` do not count; it changes nothing; or it touches a protected part of a spec.
Protected are the frontmatter, `## Log`, `## Decisions` and `## Clarify`. A spec's extra file is sent for
reading, the dialog and the run's view name it (`extra_file`), and no proposal can change it.

**Small test.** The judge's second call answers two things: for each kept proposal, the cases it cites on
the text with **only that change**; and all cases on the text with **every** kept change. The first is shown
at the proposal, beside the same cases from the first call. The second is the count "after", and the view
says that it is the text with all of them. When the owner took only some, the view says that this text was
not scored and offers a new run.

A prompt run also runs up to 10 golden tests, in the Order's sequence, against the prompt before and after,
with the writer's model, and the judge says *passed* or *failed* of each output. The dialog's number of calls
includes them (5 tests: 13 calls), and the rest are named as not run, as is one with an empty input. A golden test whose status is only stored is *not run* until then.

**Accept and reject (D20).** Accept writes at once: the text on disk MUST have the hash the run expects,
which each accept moves on; otherwise 409 *the text has changed since this run*, and nothing is written.
The hash leaves out the frontmatter and `## Log`, so a move of the spec does not end the run. A proposal
that an earlier accept made impossible becomes *cannot apply*. For a spec the hub reads and writes the file
in the run's `folder`, under the specs' write lock, and adds one log line with the reason, line breaks
turned into spaces and cut at 300 characters; it commits nothing. The dialog offers every checkout of the
project that holds the spec, opens on the one whose log has the newest line (of equal ones, the longer log, then one on a branch), and names the folder. For a prompt the first accept makes a new version and later ones of the same run update it.
Reject takes an optional reason. A decided proposal does not change again. The way back is Git for a spec. For a
prompt it is the version history, where the first accept of a run leaves the text it replaces (`history[].prompt`);
the newest 10 texts are kept, and the panel shows each beside its version. A closed or archived spec cannot be a target. If the spec is at Developer or
later, the dialog says that an accepted change to a row makes that row *not run*.

**The view (D21).** A map of the spec with four kinds of nodes: the goal (`## Summary`), its decisions, the
plan's tasks and its rows. Links come from the text: a task to each decision it names, and a task to the row
with the same command. A node without a link hangs on the goal. A change is drawn on its node, *changed* or
*new*, with its number, state and reason, and the nodes one link away are marked as *affected*. A change in
another place is shown under the map by its heading. Of a big spec only the changed nodes and those one link
away are drawn, and the view says so. For a prompt the nodes are its headed parts and the golden tests whose
result changed. One line above the map has the counts before and after. It MUST be readable without colour,
and the same content MUST be there as a list.

**Old data.** `POST /v1/orders/{id}/run` and `/decision` are removed with the scoring that needs no model
(D25). Candidates in `orders.json` stay in the file and are shown as *an old candidate, never tested*,
with no button to promote them. No stored score is changed. `just smoke-orders-live` goes.

## 13. Limits

A spec up to 128 KB and a prompt up to 64 KB for a run; a spec's extra file up to 128 KB; an
answer of a model up to 256 KB · 8 kept proposals · 10 golden tests · 100 rows and
100 tasks in a plan · 8 KB of output in an event · 20 changed files in a refusal · one improvement run.
Past a limit the answer is an error that names it. Nothing is cut silently: the output of a golden test over
16 KB is cut with a line that says so, and tests and proposals over their number are shown as left out.
The project's gate needs `node` and `zsh`: without them it is red, not shorter.

## 14. Steps of the rows done by hand

G12 and G14 run on `just qa-checks`: an isolated offline hub with a throwaway repository made from
`e2e/testdata/evidence/`. G22 runs on `just qa-improve`: the same with stand-ins for `claude` and `pi` first in
`PATH`, which answer from fixtures. It refuses to start when it would find the real ones.

**G12.** 1. Open the fixture project's spec with four rows: one confirmed, one failed, one stale, one not
run. Each shows its state in words, its basis and its folder. 2. On the stale one choose *pass*, leave the
reason empty: refused. 3. Give a reason: the row is confirmed, basis *owner*, with the reason. 4. Reload: the same. 5. Leave the
dialog open, edit a code file of the fixture, choose *pass* on another row: refused, the code has changed.

**G14.** 1. Open a closed spec with two review rounds: the report shows rounds, right, wrong and missed. 2. Open
a closed spec with none: it says that no round was handed over.

**G22.** 1. In Settings choose *Claude writes, Gemini judges*; reload; it is still chosen. 2. Start a run on
the fixture spec: the dialog names both models, Anthropic and Google, 3 calls, the folder and the extra
rounds per actor. 3. Change the pair for this run to two Claude models: Google disappears. Start. 4. The view
shows "before" and "after" counts and the map: a changed task, linked to its decision and its row, both
marked as affected, and the reason after a click; one proposal is listed as dropped, with why. 5. Accept one,
reject one with a reason. 6. The spec's file holds the first change only and one new log line.
7. Edit the file by hand, accept a third: refused, the file is as you left it. 8. Settings still say *Gemini judges*.

**G26 (paid, the owner starts it).** `just smoke-improve-rehearsal` first: free, prints what will be sent,
to whom and how many calls. Then `just smoke-improve-live`: a run on INK-2's spec with the strategy from
Settings, then the judge on the held-back cases. Passes when it ends with proposals, reasons, both counts
and the judge's hits beside the rule. It accepts nothing.

## 15. Scenarios

| Row | GIVEN | WHEN | THEN |
|---|---|---|---|
| G1 | a fixture spec with one local row and no result | `ink check run`, `status`, an edit in code, `status` | confirmed; then stale, last: confirmed, naming the file |
| G1 | a confirmed row | an edit under `docs/`, a commit, a `touch` | still confirmed |
| G1 | a spec that exists only in a worktree | `run`, `ready` there | works; the hub reads the worktree's text |
| G2 | a row whose test does not exist, is skipped, or whose tool is missing | `run` | not run with the reason, exit 1 |
| G2 | a command that edits a tracked file, or prints a token | `run` | not run, the file named; the stored tail is masked |
| G3 | a plan with a task without proof and a row without a place | `check plan` | both gaps with their lines, exit 1 |
| G4 | INK-2's spec | `ink check plan INK-2`, the hub stopped | no gap, 0 |
| G5 | an accepted plan, then one row edited and one removed | `ready --for done` | the first is not run, the second is missing from the table |
| G5 | the same, at QA | `plan --accept` | refused, the removed row named; accepted when it is back |
| G5 | a `fix` in Backlog | `bump developer` | the plan is checked and accepted |
| G6 | ticked tasks and a stale `gate` | a move to QA | 409, the changed file, `Fix: ink check run … gate` |
| G6 | every row confirmed at Done, plan cut, only `docs/` edited; then code edited | `ready --for done --status done` with step done, status doing | passes; then refused until every row of the acceptance is current, and `run --all` still knows them |
| G6 | a closed spec moved back to Developer with a new plan | `ready --for qa`; `plan --accept`; again | refused; stored; the old rows are not asked for |
| G7 | no guards; or `qa → developer`, `qa blocked` with a stale `gate`, the hub stopped | the move | as today, no call to the hub |
| G7 | an exempt spec | moves to QA and Done | as today |
| G7 | a spec not exempt, with no accepted plan | a move to QA | refused, `Fix: ink check plan … --accept` |
| G8 | a waiting question of the hub; the owner chooses A, then B on a new one | `waive` | 4, 1, then 0 |
| G8 | a waiver asked by an agent in a pane | the question | names that agent and its mission |
| G8 | a waived row whose test is red | `run --all` | skipped, still waived |
| G8 | a question made with `ink ask` whose text says "waive G5", answered yes | `ready` | G5 is not waived |
| G9 | a guarded checkout, `inkd` stopped | `bump qa`, `bump qa blocked` from qa, `bump done` | stops, goes on, stops; the spec file is unchanged after a stop |
| G10 | results, a waiver, an acceptance | a new process on the same data | the same states; the closed spec is not recomputed |
| G11 | the socket's routes | each web-only route, the strategy's `PUT` among them | 404 |
| G11 | the socket | `PUT /v1/orders/ord-improve-judge` | 403, the prompt unchanged |
| G13 | a clean round, then row G5 failed and a log line `gate red: G5, G6` | the report | two missed |
| G15 | five *other* answers, a waiver taken with B, answers of the target spec and of a held-back one | the cases of a run | the five only |
| G16 | two rounds by the architect, one by the analyst | the counts | architect 1 extra, analyst 0 |
| G17 | a fake writer and judge | a run; and one cut by a restart | both roles called with their own model; interrupted |
| G18 | a golden test stored as PASS whose output is wrong | a prompt run | failed before, by the judge |
| G17 | Steward's `pi-cli` set to another model with extra arguments | a run with `claude_gemini` | the strategy's Gemini model, no extra argument |
| G19 | an accepted instruction in `ord-improve-judge` | the next run | it is in the judge's prompt |
| G20 | five proposals: good, no reason, unknown case, text found twice, aimed at `## Decisions` | a run | one kept with its small test, four dropped and named |
| G21 | two proposals; the file changed by hand after the first accept | accept, accept | the first change only; 409 |
| G29 | a run's text; the spec then moved by `bump` | an accept; one aimed at `## Log`; a reason of three lines | written; refused; one log line |
| G27 | a browser row; a paid row | `seen` with no file; `seen` on the paid one | both refused |
| G28 | `claude_gemini` saved | a restart; a run | still chosen, the judge is `pi-cli` |
