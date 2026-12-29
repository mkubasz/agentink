---
description: Close — accept the ADR, update the plan item, delete the extra file and the summary, cut the spec to its final record, commit, move the card to Done, then the one post-mortem of the whole run.
argument-hint: "[ID]"
---

# /spec-close `[ID]`

The last step, run in the session. Source `scripts/flow.sh` from **`spec-flow`** (the preamble and every snippet).

## What this leaves
Three things that last, and nothing else: the **ADR**, accepted; the **plan item**,
saying where the work now stands; and the spec cut to its **final record**. The
summary in the vault is deleted; the actor notes and the post-mortem stay.

**On a host** (`FLOW_MODE=folder`: `agentink-cli host where` said this directory is a host
mission's, INK-19) the close does not run: a spec closes on the Mac, where the vault,
the plan and the commit by path are; on the host `bump done` is refused. Say so, name
`/spec-close $ID` on the Mac, and stop.

## Steps
1. Source the script → `hook` → `resolve_spec $ID`. **Refuse** unless every row of the
   spec's gate table is ✅ or ⏭. ⏭ is a row whose place the owner starts (`vps`,
   `gpu`), left unrun because the owner closes without it: its Result reads
   `⏭ not run — <the owner's words>, <date>`, and `## Open` and the plan item name
   the row that runs it next. A ❌ row passes too when its Result ends `accepted risk:
   <the owner's words>, <date>` from a clarify, and `## Open` names the spec that takes
   it. Say which row is none of these. Where the project guards its moves
   (`references/shell.md`, *Guarded moves*), `agentink-cli check status $ID` is the judge: every
   row *confirmed* or *waived*; a ⏭ and an accepted ❌ are each a waiver the owner gave.
2. **Keep the working spec in history.** If the spec has changes since its last
   commit, commit it as it is. Take that sha:
   `NOTES=$(git -C "$REPO" log -1 --format=%h -- "$SPEC")`.
3. **ADR:** *proposed* → *accepted*, dated, brought in line with what was built — a
   consequence the build or the gate found goes in now. The summary's flow diagram
   goes into the ADR's *Decision* if the ADR has none and the process is what was
   decided. A condition the ADR's own Status names and no gate row holds — a deploy —
   does not hold the close: accept on the gate and say in the Status what accepted it;
   a deploy the plan wants is a *vps* row, set at the architect.
4. **Plan item:** in the plan the hook names, what is delivered, the date, a link to
   the spec, what stays open.
5. **Extra file:** move what lasts out of it — a boundary into the ADR or the area's
   own guide — and delete it. A contract's scenarios last as the tests that check them.
6. **Cut the spec.** Keep the frontmatter and the marker; `## Summary` grows to
   three lines from the summary's *Why* and *What*; `## Plan` becomes:

   ```markdown
   ## Shipped
   - `<sha>` <subject>
   - <what is live, and where>
   - CI: pipeline <id> <result>, holds `<last sha>` · <newer id> running · pushed <by whom, when>

   | Behaviour | Where | Command | Result |
   |---|---|---|---|
   | <…> | <…> | `<…>` | ✅ <what it showed> |

   ## Decisions
   - D1 <the question> → <the answer, in a line> · [<ADR>](<path>)

   ## Open
   - <what was left out or deferred> → <the plan item or spec that holds it>

   Working notes: `git show <NOTES>:<path of this spec>` · vault `Tickets/<name>/`
   ```

   About forty lines. The gate table is copied as it stands, results included.
   Under `## Shipped`, name the CI pipeline: the newest finished one whose commit
   holds the spec's last commit (`git merge-base --is-ancestor <last> <pipeline sha>`),
   with its id and result, a newer one still running by its id, and the push that
   carried the commit. Every product fault qa wrote under *seen on the way* goes
   under `## Open` with the plan item that holds it, or is named there as dropped.
   An `## Open` item handed to another open spec is also appended, dated, to that
   spec's `## Log` as `from <ID>: <item>`.
7. **Bump, and only then delete the summary** — the decisions are in the ADR and the
   record, the diagram in the ADR; nothing else in it lasts — and move the card:

   ```bash
   bump done done "closed" && obs delete path="$TDIR/summary.md" && move_card Done x
   ```

8. **A bump that stopped** wrote nothing. In a project that guards its moves it asks
   again for the rows qa's bump accepted, on the code as it is now; edits under the
   folders its settings leave out (`docs/`) move none of them, `main` taken in since
   does. Run what it names, `agentink-cli check run $ID <row>…`, which knows the rows from the
   acceptance though the table is cut, and then step 7 again.
9. **Commit** the close by path — the spec, the deleted extra file, the ADR, the
   plan — with the hooks on. A path the close names that also holds other work, the
   session's own or another's (`git diff <path>` shows hunks the close did not write),
   is not committed with the close: that work goes first in its own commit, or the
   close waits for it (AW-32's close carried the plans reorganisation, and its
   `ec8de431` AW-33's `justfile` hunk). Before it, `git worktree list`: remove each worktree of
   the spec whose HEAD the spec branch holds, or whose branch `git cherry <spec branch>
   <branch>` lists only with `-` (its commits came in by cherry-pick), after showing the
   owner its uncommitted files, and the scratch files the spec left in the tree. List the
   spec's trial and PoC worktrees with their branches for the owner to keep or remove.
10. **Post-mortem**, the one of the whole run: `/spec-postmortem $ID`. Put its
    proposed actions to the owner and execute the agreed ones, as that command says.
    Name in the reply what graduated, what stays open, and which actions were taken.
    At `light` there is none when the run went straight through — say *no
    post-mortem: light, nothing went wrong* — and the session's own three-line
    entry when it did not (`references/postmortem.md`). A spec whose level was
    raised on the way gets the post-mortem of the level it closed at, and the
    raise is its first line: what the opening classification missed.
