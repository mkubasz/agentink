---
description: The one command — find the spec, work out which actor it is with and at which level (light, medium, high), run that actor to its feedback (in the session, or as a subagent with the subagents mode), and stop where the level ends the run so the context can be compacted (session) or go on to the next actor (subagents); the last run closes the spec and runs the post-mortem.
argument-hint: "[fix|continue] [ID | title | plan file] [session|subagents] [light|medium|high]"
---

# /spec `[fix|continue] [ID | title | plan file] [session|subagents] [light|medium|high]`

Finds the spec and detects which actor it is with. In `session` mode it runs
that actor, goes on to the next where the spec's level keeps them in one run
(`light`: all of it; `medium`: analyst + researcher, and qa + close), and stops;
in `subagents` mode the session manages fresh actor subagents
and continues until a question, required approval or owner-started gate, unresolved
blocker, or close. The last run closes the spec and runs the one post-mortem.
Source `scripts/flow.sh` from **`spec-flow`** (the preamble and every snippet)
and follow the actor loop. The actor commands stay for running one actor on
purpose; `/spec-critic` for a critic alone.

## Steps

1. **Source the script, read the hook.** `FOLD=1 . "$FLOW"`, then `hook`: this
   command may fold a legacy folder.
2. **Find the spec.**
   - An ID: resolve it. A legacy folder is folded here, as for any actor command.
     An ID that resolves to no spec but names an item in the hook's plans (`PL-01`)
     is a brief: `/spec-new`, kind `change`, with the item's title, and the item as
     the Plan's *Delivers*.
   - A path to a file that holds a queue (`<!-- spec-queue -->`, `references/formats.md`),
     such as `/spec docs/plans/SHOWCASE.md`: the plan says which spec is next, and
     keeps saying it run after run.

     ```bash
     QUEUE=docs/plans/SHOWCASE.md                  # <- the argument
     queue_next "$QUEUE"; echo "rc=$? entry=$QN id=$QID title=$QTITLE"
     ```

     `QID` is resolved as an ID is. `QTITLE` is a brief nobody opened: classify it
     as below, `/spec-new` with the title as written and the entry's note and the
     plan's path in the spec's `## Summary`, then `queue_claim "$QUEUE" "$QN" "$ID"`
     so the entry names its spec. Return 1 is a queue with every spec closed: say
     so and stop. Return 2 is a file with no queue or an entry naming a spec that
     has no file: say which and stop. The queue never passes an open spec by: one
     that is `blocked` gets its question put again (*A blocked spec*), and the
     entries after it wait. A level or mode word beside the path sets it for the
     spec this run takes, not for the queue.
   - No argument: the open spec on this branch. If there are several, list them and
     ask which. Listing changes nothing and folds nothing:

     ```bash
     grep -rlx '<!-- spec-card -->' --include='*.md' "$SPEC_ROOT" \
       | xargs grep -l "^branch: $BRANCH\$" | xargs grep -L '^status: done$' | while IFS= read -r f; do
       printf '%s  %s/%s  %s\n' "$(sed -n 's/^id: *//p' "$f" | head -1)" \
         "$(sed -n 's/^step: *//p' "$f" | head -1)" "$(sed -n 's/^status: *//p' "$f" | head -1)" \
         "$(grep '^- [0-9]' "$f" | tail -1 | cut -c1-100)"
     done
     ```

   - Words that are not an ID: a brief. **Classify it** as `spec-flow`'s *Where the
     flow enters* says — `fix` when it names a wrong behaviour with a known cause
     and one sensible fix, `continue` when it names an existing spec, `change`
     otherwise — unless a leading `fix` or `continue` says so. **Classify its
     level** by the rubric in `references/levels.md` (`light`, `medium`, `high`;
     the tripwires decide `high`; unsure between two, `medium`) unless the owner's
     word gives it. Say both in the first line, the level with its reason and who
     chose it: *kind: change · level: light (spec) — one panel component, no
     tripwire*. Then `/spec-new [fix] <title>` and carry on, handing it `LEVEL`
     and `WHO=spec`; the bare level word is passed on only when the owner typed
     it, or the classified level would be logged as the owner's floor. `fix`
     and `continue` are the kind only before the title, never as its first word:
     `/spec "fix the badge colour on the runs page" light` is a `light` *change*,
     planned by the architect, unless the brief names the cause and the one fix; `continue` of a closed
     spec is `/spec-new` with the old record's *Why* and *What* and `step:
     researcher`; `continue` of an open one is the resolve below.
   - The word `session` or `subagents` anywhere in the arguments sets the mode for
     this spec from now on: `set_mode subagents`. Without it, the spec's `mode:`
     holds, `session` by default.
   - A bare `light`, `medium` or `high` before or after the title, never a word
     inside it (`/spec "light theme toggle"` names no level), is the **owner's
     level**: `set_level <level> "owner: <the word>"`, at open or on a spec that
     exists. It is the floor from then on. Lowering it on a spec the developer has
     started withdraws checks from code already written: say which, and do it,
     since it is the owner's word. Without the word, the spec's `level:` holds;
     a spec with no such line runs `high`.
3. **Detect the actor** from the files, never from memory of the session:

   ```bash
   next_actor   # flow.sh: done → closed, blocked → its step, todo → analyst, step done → close,
                # a note whose log says "feedback written" → the next actor, else the step
   ```

   It is the script's function, not a copy here: a command file's `$1` is replaced
   by the command's argument when it is rendered.

   At `light`, a `NEXT` of analyst or researcher is the planner — a spec the
   owner made `light` before either had finished, or a `continue` that entered
   at the researcher: `move_card Architect`, `bump architect doing "light:
   entered at the architect as planner"`, and detect again. A note either had
   begun stays, and the planner reads it.

4. **Say what was found** in one line before doing anything: the spec, its level
   and who set it (the last `level` line of the spec's log), the actor, and what
   it is waiting for if it is waiting.
5. **Run that actor** as the loop in `spec-flow` says, in the spec's mode: the
   session's part of `/spec-$NEXT` (open the note, move the card, bump), then the
   brief — followed by the session itself in `session` mode, or handed to a
   subagent in `subagents` mode, on the model and effort `spec-flow`'s table gives
   the actor at the spec's level, the level named in the hand-over beside the
   paths, with the questions carried to the user, the critic, the findings
   carried back — then the feedback and the bump. It resumes at the
   first step its note's log does not record as finished. In `session` mode,
   **one run as the level cuts it** (`references/levels.md`): at `high` one actor,
   and when its feedback is written, do not detect again; at `medium` the
   researcher follows the analyst and the close follows a green qa in the same
   run; at `light` detect again after every feedback and go on, planner to close,
   stopping only for a question, a gate step the owner starts or a stuck round.
   An actor that changed the level (`set_level`) changes how the rest of the run
   is cut: read `LEVEL` again after each feedback. A send-back — a raise from the
   developer, a red gate above `light`, a fix that is not one — is the bump and
   `reopen <actor> "<why>"`, and it ends the run. In
   `subagents` mode, verify the actor's Feedback, detect again and run the next
   actor, until the spec waits on the user (a question, required approval or gate
   step they start), has an unresolved blocker, or is closed. Do not ask for
   `/compact` or another `/spec` invocation merely because an actor finished.
   The session-only stop/compact lines in actor briefs do not override this
   manager loop; delegated actors return to the manager, which starts successors.
   Direct `/spec-<actor>` actions remain single-actor commands. `/spec-close` runs
   in the session.
6. **Close** runs in the session when `$NEXT` is `close`: `/spec-close $ID`, whose
   last step is the one post-mortem of the whole run. A run that came from a
   queue then looks again, `queue_next "$QUEUE"`: in `subagents` mode it goes on
   with that entry, from step 2, until the queue is finished or a spec waits on
   the user; in `session` mode the close ends the run and step 7 names the next
   entry.
7. **Stop and say so**, in two lines: what this run did and what it waits for, if
   anything, with the level and, when an actor chose or changed it, its reason
   and `/spec $ID <level>` as the way to overrule it; then, in `session` mode,
   `/compact $ID: $NEXT_ACTOR next`, then
   `/spec $ID`, or `/spec $QUEUE` when the run came from a queue, which finds the
   same spec or, after a close, the next entry (in `subagents` mode the run stops only where step 5 says). In `session`
   mode, when `spec-flow`'s table gives the next actor a model other than the
   session's, say so: `/model` to the model and effort of the level's row first. The notes, the summary
   and the spec hold everything the next actor reads, so the compact loses nothing.
   A run that ends with the same actor it started with, nothing blocked and no
   feedback written, means the actor did not leave what it should have: say what is
   missing instead of running it again.

## A blocked spec
`blocked` is not an actor to redo. Read the last log line. If it waits on an answer
the user has now given, write the answer where the note's `## Clarify` wants it,
`note_log` *clarify answered*, `bump $STEP doing "answered"` and carry on at
critique. In `subagents` mode resume the delegated actor from its note's log, then
continue the manager loop after Feedback; do not add a compact or handoff stop.
If it waits on a gate step the user had to run, write the user's result into the
row and carry on at qa's critique. If it waits on the owner's merge, fetch (or read
the host's API); once `origin/main` holds the branch by content (the hook's *CI*),
write the merge and its MR pipeline into the developer's `## Feedback`, `note_log`
*feedback written*, `move_card QA`, `bump qa doing "developer done: …"` and carry on
at qa: the main pipeline is named at close, not waited on (AW-75 sat blocked from
!34's merge on 12-02 to 12-09). Otherwise put the same question again and stop.

## A folded legacy file
Its spec file holds the old headings (`## ① Investigation`, `## ③ Job`) and its
ticket folder is new, so it continues from the actor its `step` names. That actor
reads the old sections for what its predecessors' feedback would hold and fills the
summary sections they never had.
