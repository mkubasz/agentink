# INK-27 — contract

The surface that INK-27 adds. It follows the owner's answers of 2026-12-22: Q1 A, Q2 A with a note, Q4 A, Q5 B, Q7 A.
MUST, SHOULD and MAY are RFC 2119. Every new field is optional, so logs written before INK-27 replay
unchanged.

## 1. Events

| Event | Subject | New data |
|---|---|---|
| `MissionQueued` | `mission/<id>` | `worktree` (`{dir, branch, from}`, `from` is the project folder it was asked for); `cwd` is then the planned directory; `share_folder`, `tags`, `skip_permissions` and `restorable: true`, so that a waiting mission can be rebuilt |
| `MissionRequeued` | `mission/<id>` | `share_folder`, or `worktree` and `cwd`: what the owner changed on a waiting mission |
| `MissionLaunching` | `mission/<id>` | `start_commit`, `start_dirty` (count) |
| `MissionRunning` | `mission/<id>` | the existing `start_commit`, now also for a session registered from a hook |
| `MissionFinished`, `MissionFailed`, `MissionStopped` | `mission/<id>` | `end_commit`, `end_dirty` (count); `MissionFailed` and `MissionStopped` also `end_unconfirmed` (bool) |
| `MissionEndConfirmed` | `mission/<id>` | `by` (`rex` or `owner`): the folder of a mission with an unconfirmed end is free |
| `MissionReopened` | `mission/<id>` | `start_commit`, `start_dirty`: the reopen of a mission that ended in the queue is its start. Any other keeps its start, and the event repeats it. The event clears the end |
| `MissionWorktreeRemoved` | `mission/<id>` | `dir`, `branch`, `branch_deleted`, `commit` (where the directory stood, empty when nobody can tell), `leftovers` (bool) |
| `ReviewCommentPut` | `review/<review-id>` | §4 |
| `ReviewCommentRemoved` | `review/<review-id>` | `comment_id` |
| `ReviewFinished` | `review/<review-id>` | `mission_id`, `verdict` (`accept` or `changes`), `note`, `comments` (count) |
| `ReviewDelivered`, `ReviewDeliveryFailed` | `review/<review-id>` | `how` (`input` or `reopen`); `reason` |

- `contracts/event.schema.json` MUST list the new types and accept the `review/` subject.
- Each new type that the panel uses MUST be in `core/realtime.js` and `core/sse-worker.js`.

## 2. What a mission changed

**Evidence.** At the start, at each `turn_end` and at the end the hub records, beside the mission's
activity, each path that changed since the start with its sha256, its modification time and the
evidence that ties it to a mission (at most 2,000 paths and 32 MiB read; more sets `truncated`, and
untracked paths are dropped first). A path is a mission's when one of these holds:

1. `hook`: a file tool of that mission wrote it;
2. `commit`: it is in a commit whose committer time falls, within 1.5 s, inside a recorded shell command
   of that mission that names a committing git command (`commit`, `merge`, `rebase`, `cherry-pick`,
   `revert`, `am`, `pull`);
3. `mtime`: its modification time falls, within 0.5 s, inside a recorded shell command of that mission.

A file tool call with no recorded end counts only for a file written within 0.5 s of it. A command
with no recorded end lasts until the end of the turn or of the mission (the last record of its own
session before that session began again, when the hub did not see that end), and counts for nothing when
it asked for a permission: it may have been refused. The turn around an agent that a command started ends
that agent's commands too. A recorded end that comes later wins, and the end of a mission ends no command
that began after it. While such a command still runs, nobody is named by
time where it fits, and no path of the mission becomes `shared` there: its end will say. The record of a
mission that ended before that stays as it is. A command longer
than 10 minutes gives no evidence. When commands of two missions fit, rules 2 and 3 give no evidence: the
shorter command is not a safe guess. Evidence once recorded stays, so a later
commit by somebody else does not remove it. In a mission's own worktree every change is the mission's:
what no rule explains there has the evidence `directory`, and only another mission makes a path
`shared`. A path that only came in with a commit made elsewhere stays `commit_outside`.
Recording has a 2 s limit and MUST NOT delay or fail a launch, a turn or an end; a failed look is
`incomplete` in `notes`.

**Groups** in `GET /v1/missions/{id}/changes` (`files[].group`, `files[].evidence`):

| Group | Contains |
|---|---|
| `mission` | paths with evidence for this mission |
| `other` | every other path changed between the start and the end, with `why`: `unknown`, `mission:<id>` or `commit_outside` |
| `before` | paths uncommitted at the start and the same now, whoever wrote them in between; one written after the start but before the first look is not among them |

`unknown` is a path saved in this folder by nobody known, committed or not. `commit_outside` is one that
only came in with a commit made elsewhere. The totals and `agent_files` leave `before` out.

Commits count when their committer time lies between the start and the end (`git log --all`); one that is
not in `HEAD` counts only when the mission made it, because it changed nothing in the folder. The
difference between two trees is never used to find them. A path whose two sides are equal is not listed,
unless it is untracked or `changed_after_end`. A `mission` path that somebody else also changed has
`shared: true`.

**Sides.** Old: the file at `start_commit`, or at the parent of the mission's first commit of that path
when `start_commit` is not its ancestor. New, while the mission runs: the disk. New, after the end: the
version at `end_commit` for a path that was committed by then, otherwise the disk with
`changed_after_end: true` when its sha256 differs from the one recorded at the end. A path whose last
mission commit is not in `HEAD` shows that commit's version and its `branch`, or the commit's short id
when no branch holds it. `files[].base` is the old side's commit (absent for a new file), `files[].at` the
new side's (absent for the disk) and `files[].sha256` names the content that "viewed" belongs to: its
sha256, `stat:…` for a file too big to read, or `blob:…` for a version on another branch.

- GIVEN a mission whose shell command writes and commits `a.go`, WHEN the tab is read, THEN `a.go` is in
  `mission` with its full diff.
- GIVEN a mission's shell command writes `a.css` and the owner commits it by hand, THEN `a.css` stays in
  `mission`.
- GIVEN the owner saves `b.go` in an editor while no command of the mission runs, THEN `b.go` is in
  `other` with `unknown`, committed or not.
- GIVEN commands of two missions run while `c.go` is written, THEN `c.go` is in `other` with `unknown`.
- GIVEN a clipped command whose recorded text no longer names `git commit`, THEN rule 2 gives nothing and
  rules 1 and 3 still apply.
- GIVEN the mission amends or rebases, THEN its rewritten commits are still its own.
- GIVEN the folder moves from `develop` to `main` during the mission, THEN commits older than the start
  are not listed.
- GIVEN the mission commits on a new branch and the folder returns to `main`, THEN those files are in
  `mission` with `branch`.
- GIVEN the mission ended and somebody then edits `a.go` or commits `d.go`, THEN the list and the groups
  are unchanged, and an uncommitted `a.go` has `changed_after_end`.
- GIVEN the mission is reopened, THEN the old start holds and the list grows again.
- GIVEN the mission has not started, THEN the answer is 200 without files and with `notes: [not_started]`.
- GIVEN that mission ended in the queue and is reopened, THEN its list begins at the reopen.
- GIVEN a mission with no recorded start, THEN today's comparison is used and `notes` has `no_start`.
- GIVEN `start_commit` is no longer in the repository, THEN the answer is 200 with `notes: [base_gone]`
  and only the uncommitted files.
- GIVEN the worktree was removed, by the button or by hand, THEN the files come from the mission's commits
  and `notes` has `dir_gone`. A directory that git does not know any more is read in the same way. The
  project's folder is never shown in its place. A file that somebody committed after the mission left it
  otherwise has `changed_after_end`.
- GIVEN the hub is still making the worktree, THEN the mission has `not_started`, also when it was stopped
  meanwhile: a file that git has not written yet is not a deleted one.

**Safe read.** Every git call for a diff or a file version MUST run with `core.fsmonitor=false`, with an
empty `clean` and `process` and `required=false` for each filter the repository configures, and with `--no-ext-diff
--no-textconv`. It MUST NOT write the index, take a lock or run a hook.

`GET /v1/files/content` gains `at=<commit>&mission=<id>` for the new side. The hub MUST refuse (400) a
commit that this mission's `GET …/changes` did not name for that path. A side over 2 MiB is 413. The
content is raw, because the editor saves it back.

## 3. Folder and worktree

- `LaunchMissionRequest.worktree` and `.share_folder` (bool, default false); `ink mission launch
  --worktree`, `--share-folder`.
- `MissionPreviewResponse.worktree` says whether the mission could have one: `refused` is `spec` or
  `no_repository`, and `uncommitted` counts the files it would not have (counted when the request has
  `worktree: true`). The previewed command stays that of the project folder: it is there to be copied.
- `MissionView` gains `worktree` (`{dir, branch, removed, commit}`) and `waits_for` (`{reason, mission_id,
  can_worktree}`, `can_worktree` when "W osobnym katalogu" would be accepted, with
  `reason` one of `folder`, `folder_unsure`, `slots`, `runtime`, `launching_off`) and `end_unconfirmed`.
  The existing `branch` belongs to missions on other machines and stays as it is.
- One mission that the hub launched works in one project folder at a time. The next stays `queued`. A
  queued mission whose folder is free MUST NOT wait behind one whose folder is taken.
- The folder is the root of the registered project, with links resolved; a mission in a subfolder holds
  the whole project. A mission holds it from `MissionLaunching` until it ends, also while it waits for a
  prompt. A mission in its own worktree holds only that directory. `share_folder: true` starts the next
  one anyway. A mission without a Rex handle that a person
  resumed in a plain terminal counts as a terminal session.
- Launch and reopen reserve the folder under one lock before they call Rex, and keep it until Rex has
  answered, also when the mission was stopped meanwhile. A launch behind an older waiting mission of the
  same folder waits behind it.
- **Unconfirmed end.** A mission can end while its agent may still run. `end_unconfirmed: true` is set when:
  Rex stopped answering (three misses); a launch or a reopen was cut by a timeout, a cancel or a lost
  answer after the hub asked Rex for the pane; the mission was stopped during its launch; `Runtime.Stop`
  failed; a restart caught it in `launching`. A launch that failed before that request has a confirmed end.
  - Such a mission still holds its folder. The next one waits with `folder_unsure` and names it.
  - `MissionEndConfirmed` frees the folder. The hub writes it when `Inspect` on the known handle says the
    pane is gone or its program ended, or when a late launch was closed without an error. Without a handle
    the hub does not guess: `FindPane` looks in a session by its label, and agents rename theirs.
  - The owner writes it with "Zwolnij folder" on the card (`POST /v1/missions/{id}/release`, guarded as a
    launch is; 409 when the end is confirmed). The card says to close the agent's window first. Rex brings
    a pane back with an empty shell after its own restart, so this button is also the way out of that.
  - A `MissionFailed` or `MissionStopped` without the field frees the folder, as in old logs.
  - While its handle is known, `POST /v1/missions/{id}/focus` shows its window, so that the owner can find
    and close it. `ink mission stop` prints `end=unconfirmed: its agent may still run`.
  - The agent's `session_end` hook is no proof of the end. The same session resumed outside Rex is one: the
    mission goes on as a terminal session, which holds no folder, and its old pane is not asked about again.
  - A terminal session whose stop Rex refused shows the same card and button, though it holds no folder: the
    button then only lets the owner reopen it.
  - It does not count in the limit of active missions.
- **Who asks Rex again.** While a mission waits with `runtime` or `folder_unsure`, the dispatcher asks every
  30 s, outside its lock: a list of sessions for `runtime`, `Inspect` for `folder_unsure`. With nothing
  waiting it asks nothing. `Close()` ends it.
- A terminal session does not hold the folder, and a Scout starts whoever holds it. The panel ticks the worktree box when any live mission or
  session works there.
- An unconfirmed mission itself cannot be reopened: 409 until Rex or the owner confirms its end.
- Reopening a mission whose folder another mission holds answers 409 with that mission's id in `mission_id`,
  unless `share_folder` is set. Missions that only wait for the folder do not hold it: a reopen goes before them. The hub's data folder has no folder limit.
- `worktree: true` is refused (422) for a mission that leads a spec: it has a `spec_id`, the `spec-flow`
  workflow, or the owner's own prompt has a `/spec` command: at the start or after whitespace, then `-`, a
  space or the end, so `docs/specs/…` does not count. The rule is one domain function, which INK-29
  removes (Q5 B). A prompt that asks for a spec in plain words is not recognised.
- `POST /v1/missions/{id}/requeue` changes a waiting mission in place, guarded as a launch is. The body
  holds exactly one of `share_folder: true` ("Uruchom mimo to") and `worktree: true` ("W osobnym
  katalogu"). The mission keeps its id, its key and its place; the prompt is composed again and names the
  new directory. The queue decides, under its lock, not the projection: a mission that is being started or
  stopped answers 409. `share_folder` does not pass `runtime` or `launching_off`. A refused worktree
  answers 422, and the mission goes on waiting. For a mission that leads a spec the card offers only
  "Uruchom mimo to".
- The directory is `<project>/.agentink/worktrees/<mission-id>`, the branch `agentink/<mission-id>`, from
  `HEAD` of the project folder. Repository hooks, those of git's settings too, are off for each git command
  that makes or removes a worktree. A repository without a
  commit, or whose project folder is not in it, is refused (422). The launch dialog says how many
  uncommitted files the worktree will not have. A project that is a folder of a repository works in the
  same folder of the worktree.
- The directory is made when the mission's turn comes, from the project's `HEAD` of then, so
  `start_commit` is that commit and `start_dirty` is 0. The launch answers `queued` and the queue makes
  the directory, because the files of a large project take git longer than a page waits.
- **Restart.** At start-up the hub puts `queued` missions back in the queue, oldest first, from the event
  log. The `missions` table in DuckDB shows the same states and is rebuilt from that log, so it MUST NOT
  be the source. The prompt is composed again from the stored one; skills are looked up in the project
  folder, never in a worktree that does not exist yet.
  - GIVEN a mission waits and `inkd` restarts, THEN it still waits, and starts once when its folder is free.
  - A hub holds a lock, `inkd.lock`, on its data folder. A second `inkd` on the same folder is refused
    before it reads or writes there, also with other ports and another socket. The restored queue starts
    moving only after the listeners are bound.
  - GIVEN Rex does not answer after the restart, THEN no restored mission starts or fails; they wait with
    `runtime` until Rex answers once. A mission launched meanwhile for another folder goes as today.
  - GIVEN a running mission and one failed `Inspect` at start-up, THEN that is one miss of the running
    poll's three, not the end of the mission.
  - GIVEN a mission was `launching`, THEN it fails as today, MUST NOT be launched again, and has an
    unconfirmed end.
  - GIVEN launching or Rex is switched off, THEN waiting missions stay `queued` with `launching_off`, and
    "Zatrzymaj" works on them. They start after launching is on again.
  - GIVEN its profile or project folder is gone, THEN it ends as `MissionFailed` with that reason, and
    the rest of the queue goes on.
  - GIVEN it was queued without `restorable`, by an older `inkd`, THEN it fails as today.
  - GIVEN a launch repeats the key of a restored mission, THEN it gets that mission.
  - Missions on other machines are not touched.
- `DELETE /v1/missions/{id}/worktree` (panel only) removes the directory of an ended mission and answers
  with its `MissionView`; a second press does too. 404: no such mission, or it has no worktree.
  - 409 `{error, reasons: [{reason, mission_id, count, detail}]}` names everything that keeps it at once:
    `live` and `end_unconfirmed` with the mission in it, `uncommitted` and `untracked` files and `unmerged`
    commits (not in the project's `HEAD`) with their count, `git` with git's own words.
  - With ignored files only: 409 `{error, ignored: […]}`. `?ignored=ok` confirms that list, and a list with
    a new name is shown again. The hub's own `.agents/hooks.json` does not count.
  - The branch goes with `git branch -d` only. `--force` MUST NOT be used.
  - The hub looks at the files once more before they go. After it the mission cannot be reopened (409), so
    the panel offers neither that nor sending a review back to its agent.
  - Git can forget the directory before it has deleted all of it (a read-only folder, a program that still
    writes there). The hub deletes the rest. When it cannot either, the directory counts as removed with
    `leftovers: true`, and the panel names the folder that the owner has to delete.
  - For a directory that is gone, `unmerged` counts the commits that only its own `HEAD` still names: no
    branch, no tag and no remote has them.
- A mission is reopened in its worktree only when git knows that directory as one and has finished it (409): else the agent's
  git would work on the project's files. A prompt that asks for a spec is refused there too (422).
- `worktree: true` with a `host` is refused (422): a machine makes a directory for each mission itself.
- `ink mission ls` prints `waits=<reason>[:<mission>]`; `ink mission launch` prints it too, and
  `worktree=<branch>`.

## 4. Review

One open review per mission; `ReviewFinished` closes it and the next comment opens another.

```json
{"comment_id":"01…","mission_id":"01…","path":"internal/a.go","side":"new",
 "start_line":12,"end_line":14,"sha256":"…","quote":"first lines, at most 400 characters","text":"…"}
```

| Route | Where | Answers |
|---|---|---|
| `GET /v1/missions/{id}/reviews` | panel, socket | open review and finished ones, `revision` |
| `PUT /v1/missions/{id}/review/comments/{cid}` | panel only | 409 on a stale `revision` |
| `DELETE /v1/missions/{id}/review/comments/{cid}` | panel only | 409 on a stale `revision` |
| `POST /v1/missions/{id}/review/finish` | panel only | `verdict`, `note`, `revision` |
| `POST /v1/reviews/{rid}/deliver` | panel only | one more attempt after a failure; `share_folder` (bool) reopens the mission also in a held folder |
| `GET /v1/reviews/{rid}` | socket | what `ink review show <rid> [--json]` prints |

- At most 200 comments a review, 4,000 characters a comment, 8,000 a note.
- `changes` needs a comment or a note (400 without either). `accept` MAY have both.
- **Outdated.** Same sha256: the comment stands. Another sha256 and the quote occurs exactly once: the
  comment moves to those lines. Otherwise it is `outdated` and shows its quote. The hub counts this, not
  the panel: `GET /v1/files/content?…&mission=<id>` answers `sha256` and `original_sha256` of the two
  sides and `comments: {"<cid>": {"start_line":…,"end_line":…,"outdated":true?}}` for the open review.
- A comment is saved with the `sha256` (side `new`) or `original_sha256` (side `old`) of that answer,
  never with `files[].sha256`, which may be `blob:…` or `stat:…`. New words keep its lines and version.
- A review that a held folder stopped carries `delivery_held_by`, the id of the mission that holds it. The hub
  works it out, with the reason, on each read; both are empty once nobody holds it. The panel then offers "Wyślij mimo to" beside "Wyślij ponownie".
- A write with nothing to send still says `Content-Type: application/json`, or the guard answers 415.
- Two columns are level at each change, not below a comment on unchanged lines between two changes.
- The agent receives one line: `AgentInk review <rid> of mission <mid>: changes requested. Read it with:
  ink review show <rid>`. It MUST NOT contain a path or any comment or note text.
- `accept` changes no file, branch or commit. With `close: true` (ticked by default) it also stops the
  mission, which frees the folder. When its end is not confirmed, the answer has `close_error` and not
  `closed`.

## 5. Text

`plaintext.Clean(s)` removes ANSI sequences (CSI, OSC, DCS and single ESC) and control characters except
newline and tab, and writes bidi, zero-width, tag and other invisible characters as `‹U+202E›`. A
zero-width joiner between two emoji stays. `plaintext.Line(s)` also folds newlines. Both are idempotent.

- `ink` cleans every string it prints that an agent, a repository or a reviewer wrote; `--json` is raw.
- The panel's listener cleans the reads that carry agent text (mission activity, titles, reports); the Unix
  socket is raw. Paths and quotes stay raw in the API, because they come back in requests; the panel cleans
  them where it shows them, and also what it unpacks from a tool's JSON. File contents stay raw; CodeMirror
  shows every character that `Clean` marks, also in deleted lines.
- A text that the panel edits and sends back comes raw, or the marks would be saved as words: an expedition's
  detail is cleaned where the panel shows it, and its editor opens only on the detail as read. A prompt that the
  owner approves in Orders is shown with controls written out, too, and approved as it is.
- Files and logs on disk are not changed.

## 6. Lifecycle

**Review**

| Way out | Result |
|---|---|
| accepted | `ReviewFinished accept`; nothing is sent; with `close` the mission is stopped |
| sent back, agent running | one line typed into its pane, `ReviewDelivered input` |
| sent back, mission ended | `Reopen` with that line, `ReviewDelivered reopen` |
| sent back, mission ended, folder held or its own end unconfirmed | `ReviewDeliveryFailed` naming the holder; the owner sends again later or with `share_folder` |
| delivery fails | `ReviewDeliveryFailed` with a reason; the card says so; "Wyślij ponownie" tries once more |
| hub restarts before delivery | the review shows as not delivered; the owner presses the button; nothing is sent at start-up |
| session without a pane | not delivered, with the command to copy |
| agent waits for an answer to a permission or a question | `ReviewDeliveryFailed` with that reason: the line and its Enter would answer it; the owner answers, then sends again. A refusal in the terminal sends no hook, so the hub may still think that the agent waits: the reason holds the command to copy |
| mission on another machine | `ReviewDeliveryFailed` with that reason: its agent cannot read the review from this hub |
| mission's activity deleted | the review stays; the list comes from the repository alone, with `notes: [incomplete]` and nobody named |

**Waiting mission**

| Way out | Result |
|---|---|
| its folder and a slot are free | `MissionLaunching`, once |
| the owner starts it anyway or gives it a directory | `MissionRequeued`, same id and place |
| the owner stops it | `MissionStopped`, also with launching off |
| the hub restarts | back in the queue; it waits for Rex to answer once |
| profile or project folder gone after a restart | `MissionFailed` with the reason |
| `MissionLaunching` cannot be written | it goes back to the head of the queue |
| the holder's end is not confirmed | it waits with `folder_unsure` until Rex or the owner confirms |

**Worktree**

| Way out | Result |
|---|---|
| owner removes it, nothing would be lost | directory and merged branch go, `MissionWorktreeRemoved` |
| something would be lost | 409 with the reasons; nothing changes |
| creating it fails | `MissionFailed` with git's reason; `MissionWorktreeRemoved` when nothing is left, else the button removes it |
| git is killed while it creates it | the button answers 409 with the advice to delete the directory; after that git forgets it |
| it is stopped while git creates it | git finishes, no agent starts, the end is confirmed; the button works |
| git cannot delete all of it | the hub deletes the rest, or says that there are `leftovers` |
| it is stopped while it waits | no directory was made: none to remove, and it cannot be reopened (409) |
| hub stops while the mission waits | it is put back in the queue; no directory exists yet |
| hub stops while it creates the directory | the mission fails at start-up as today; the button works |
| removed by hand | the tab reads from commits; the button makes git forget that entry |
| nobody removes it | it stays; the project page counts the worktrees of ended missions |
