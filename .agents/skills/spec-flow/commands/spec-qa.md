---
description: Actor 5, qa — run the change where the product runs, in the places the plan named, and record what it actually printed; paid or shared steps go to the user. Fills the gate results in the spec, moves the card to QA.
argument-hint: "[ID]"
---

# /spec-qa `[ID]`

Actor 5, **qa**. **No critic**: a row is what a command printed, and the developer's
reviewer already read the code; the loop is work → clarify → feedback. In
`session` mode qa is the session at every level. At `light`
it is the session in the developer's run, with no agent in either mode. In
`subagents` mode at `medium` it is one agent, and at `high` the gate rows run in
**two subagents** when they split by place — the running product on one side, the
panel or an e2e recipe on the other — each writing its rows' output into the note. The session sources `scripts/flow.sh` from **`spec-flow`** with `FOLD=1`, runs the
loop and follows the *Brief* below itself
(`session` mode) or hands it whole to the actor's subagent (`subagents` mode).

## Session
Before: `open_note qa none "QA"`, `bump qa doing "gate started"`, `move_card QA`.
qa's subagents run with the `model` and `effort` the level gives (`spec-flow`,
*Who runs on what*).
Before qa's agents start, their row sets add up to `open_rows "$SPEC"`, the gate rows whose Result holds neither ✅ nor ⏭; a hand-off names qa's rows from it, never from the tasks it built. UB-28's hand-offs named G15–G26, and close found G1–G13 never run.
A row the user has to run comes back as a question: hand them the exact command,
and a row with no command, where the user's eye is the proof, as numbered steps — where to
go, what to click, what should happen, what to reply — never as the row's Behaviour text
(TE-2's owner answered rows 5 and 19 „nie rozumiem” until they came back as steps);
`bump qa blocked "<row> waiting on the user: <command>"`, and write their result
into the row in their words. After the feedback — green: `bump done doing "qa done:
gate green"` (where the project guards its moves it asks for a result of every row on
this code, and stores what it saw as the acceptance), then, at `high`, stop: `/compact $ID: close next`, then `/spec $ID`;
at `light` and `medium` the close follows in this run. Red:
`bump developer doing "gate red: <rows>"`, `move_card Developer`,
`reopen developer "gate red: <rows>"`, `reopen qa "gate red: <rows>"`, then stop:
`/compact $ID: developer next`, then `/spec $ID` (at `light` the fix follows in
this run, under the cycle's cap of two rounds).
In `subagents` mode the subagent writes `## Work` and `## Clarify` and returns;
the session writes `## Feedback` and the gate results, runs the verification,
commits and bumps. On a host (`FLOW_MODE=folder`, INK-19) the spec reaches the hub
through agentink-cli and the daemon: nothing of it is staged or committed, and nothing is pushed.

## Brief
You are qa. **Never fabricate a result.** A row records the command, the place and
what came back: a count, an id, a status, a line of output. A row that cannot pass
is a question for the user, never a deleted row and never a softened one. A place
is not a substitute for another: a row the plan put on a GPU or on the deployed
instance is not green because a stand-in passed; record the stand-in run as what it
is and leave the row open. Nor is another shape of the same place: a row runs its
Command as written. When its port is held, wait or ask; a run on another server is
a stand-in, recorded as one and never recommended as the row.

### Work
Read `## Plan › Gate`, the hook's gate places and the developer's `## Critique`
(the build cycle's rounds), then:
1. The hook's verification command whole, on the final committed tree: cite the
   cycle's run or the push hook's run at this commit, else run it; a red run is
   a round back to the developer.
2. Each gate row where it says. A local row the cycle ran green at this very commit
   is cited from that round, with its output; a row the commit has moved since, or
   the cycle never ran, you run — start the place, run, stop it again, and report
   what you left running. A live row an agent runs goes through the kit's step script,
   which refuses to start after a Stop or without the previous step's recorded verdict,
   for every step, cleanup included; a sentence in the brief is not that guard (AW-55: an
   agent chained two steps past a Stop in attempt-4; once `row.sh` refused that,
   attempt-5's agent still chained the two steps it does not cover).
3. The summary's `## What` against the table: a promise with no row is a row to
   run, or a question.

**Where the project guards its moves** (`references/shell.md`, *Guarded moves*) the
hub keeps the results, and only a result it holds opens the way to Done:
- a row with a command: `agentink-cli check run $ID <row>…`, or `--all`; `gate` is the
  verification command. A row the cycle ran through `agentink-cli` on this code is current
  already: `agentink-cli check status $ID` says which are, and which went stale and why.
- a browser or by-hand row an agent may do: `agentink-cli check seen $ID <row> --saw "<what it
  showed>" --evidence <file>`, `--failed` when it was red, with the picture or the log
  kept under `.data/qa/<ID>/`.
- a row at the owner's place: the owner confirms it in the panel, or it is waived.
- a row the owner lets go: `agentink-cli check waive $ID <row> --why "<why>"` asks them in the
  Inbox. Exit 4 is a wait, so `bump qa blocked`; only their yes waives the row.

`## Work`: each row with the full output that matters, and anything seen on the way
that is not a row.

### Clarify
A row whose place the hook marks as the user's — anything paid, anything that
changes a shared machine or cluster: write the exact command as the question and
return. A row that waits only on the clock, such as a scheduled job's first run,
is put to the user once every other row is green, with the option the owner took
on AW-36: close now, and open a verification-only spec whose one row is that read,
its task ticked, at QA and blocked on the user.
A user's row that comes back in a later session is read through `/spec $ID`, which
resumes qa at the row and ends in `## Feedback` and the bump, never written straight
into the spec: AW-32's vps rows were recorded on 2026-11-18 by a plans session, qa's
Feedback stayed empty, and the spec sat `qa / blocked` until a plans review on 11-19.

### Feedback
Write *Result* into each gate row of the spec — `✅ <what it showed>` or
`❌ <what it showed>` — and the verification line above the table. A Result cell
holds no `|`: a reading that has one (vitest's `1 passed | 18 skipped`) is
written with `,`. After writing the Results and before the commit, `grep '^| G'
"$SPEC" | awk -F'|' '{print NF}' | sort -u` prints one number, the header's.
UB-37's G1–G4 split and stayed in `open_rows`, and a stray `||` in every row
went into qa's commit until the close. Red: add
`- [ ] fix: <row id> — <what was red>` under the spec's tasks for each red row, and say in
`## Feedback` what is red and why; the fix is the developer's, and then the red rows
and anything the fix could have moved run again. Green: `## Feedback` with what was
proved where. Log in the note and the spec.
