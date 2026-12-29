---
description: Open a spec — the spec file under docs/specs/, the ticket folder with its summary in the vault, the card in Backlog.
argument-hint: "[fix] [ID] <title> [session|subagents] [light|medium|high]"
---

# /spec-new `[fix] [ID] <title> [session|subagents] [light|medium|high]`

Opens a spec in both places. Load **`spec-flow`** for the layout and
source its `scripts/flow.sh`. The ID is optional:
`/spec-new "Managed run retention window"` allocates the next free one from the
project hook's prefix.

## Steps

1. **Source the script, read the hook**: `. "$FLOW"` as `spec-flow` shows, then
   `spec_check` and `hook`. If `$SPEC_ROOT/README.md` is missing or there is no
   board, run `/spec-board init` first.

   **On a host** (`FLOW_MODE=folder`: `agentink-cli host where` said this directory is a
   host mission's, INK-19) the hub numbers and writes the spec, so steps 3 to 5
   are not run here: nothing is allocated, guarded or written by hand, and there
   is no `vault_open`. Take only the kind, the mode and the level from step 2, then
   `spec_new_title "$TITLE" "$MODE" "$LEVEL"`: the daemon writes the hub's file
   into this worktree's `docs/specs/`, and the call resolves it (`ID`, `SPEC`) and
   opens its folder under `notes_dir`. In a worktree the daemon does not know (one
   an agent made itself) the file lands in the clone's `docs/specs/` instead, and
   the call refuses, naming it: go on in the clone. No connection is a refusal that wrote
   nothing: say so and stop; a retry with the same title returns the same spec.
   Then fill `## Summary` in that file (`$SPEC`) with the user's words, the
   summary's `## Why` with `set_section`, and the level's line with `set_level`
   as in step 5; the `light` and `fix` paragraphs of step 5 hold as written.
   `register_spec` and `move_card` do nothing there: the panel's board shows the
   card. The spec file never enters a commit on a host: the hub keeps it.

2. **Resolve the kind, the ID, the mode and the level.** A leading `fix` before
   the title, never the title's first word, is the kind (`KIND`, default `change`); the word `subagents` or `session` is the mode
   (`MODE`), default `session`; a bare `light`, `medium` or `high` outside the
   title is the level (`LEVEL`) and `WHO=owner`. With no such word, the level is
   the one `/spec` classified (`WHO=spec`), or, run directly, classify it now by
   `references/levels.md`: a `fix` is `light` unless the brief holds a tripwire,
   a `change` you cannot place is `medium`. If the rest starts with something matching
   `^[A-Z]{2,5}-[0-9]+$`, that is the ID and the rest is the title. Otherwise allocate:

   ```bash
   PREFIX=$(sed -n 's/^- \*\*ID prefix:\*\* *//p' "$SPEC_ROOT/README.md" | head -1 | tr -d '`')
   PREFIX=${PREFIX:-$(printf '%s' "$REPO_NAME" | tr -cd '[:alnum:]' | cut -c1-2 | tr '[:lower:]' '[:upper:]')}
   N=$( { find "$SPEC_ROOT" -maxdepth 2 -name "$PREFIX-[0-9]*"; obs folders | grep "^Tickets/$PREFIX-[0-9]"; } \
         | sed -E "s#.*/$PREFIX-([0-9]+).*#\1#" | sort -n | tail -1)   # the vault sees every branch; the checkout sees one
   ID="$PREFIX-$(( ${N:-0} + 1 ))"
   TITLE="Managed run retention window"          # <- from the command args
   SLUG=$(printf '%s' "$TITLE" | tr '[:upper:]' '[:lower:]' | tr -cs 'a-z0-9' '-' | sed 's/^-//;s/-$//')
   NAME="$ID-$SLUG"; SPEC="$SPEC_ROOT/$NAME.md"; TDIR="Tickets/$NAME"; IDX="$TDIR/_index.md"
   ```

3. **Guard against duplicates** — never overwrite a spec:

   ```bash
   { find "$SPEC_ROOT" -maxdepth 2 -name "$ID-*"; obs folders | grep "^Tickets/$ID-"; } | grep . \
     && { echo "$ID exists"; exit 1; }
   ```

4. **Write the spec** (the `<!-- spec-card -->` line is what board sync enumerates):

   ```bash
   cat > "$SPEC" <<EOF
   ---
   id: $ID
   title: $TITLE
   step: analyst
   status: todo
   mode: ${MODE:-session}
   level: ${LEVEL:-medium}
   branch: $BRANCH
   repo: $REPO_NAME
   vault: $TDIR
   created: $TODAY
   updated: $TODAY
   tags: [spec/$ID, step/analyst, branch/$BTAG, status/todo]
   ---
   <!-- spec-card -->

   # $ID — $TITLE

   ## Summary
   <what the user said, in their words — the analyst makes it one or two lines>

   ## Plan

   ## Log
   - $NOW — spec opened on \`$BRANCH\`
   EOF
   ```

   Then `register_spec`: when this repository is a project agentinkd knows, the hub
   reads the file at once and the card shows on its board (INK-8); with the hub
   down nothing is lost, its scan finds the file. A refusal (exit 1) names the
   problem in the file: fix it, then call `register_spec` again.

5. **Open the ticket folder** with `vault_open` from `spec-flow` — it writes the
   index and an empty `summary.md` — then put the user's words under the summary's
   `## Why` with `set_section`, and the card: `move_card Backlog`. Then the level's
   log line, which says who chose it:
   `set_level "$LEVEL" "$WHO: <the owner's word, or the reason in a line>"`.

   **A `light` change** (kind `change`; a `fix` takes the paragraph below
   instead, whatever its level) skips the analyst and the researcher: the
   architect is its planner. `bump architect doing "light: entered at the
   architect as planner"`, then `move_card Architect`.

   **A `fix`** skips the three who think. Write the plan now, from the brief:
   `## Summary` is the symptom in one line; `## Plan` has `**Delivers:** none ·
   **Built by:** one implementer · **Extra file:** none · **ADR:** none`, one task
   `- [ ] 1. fix: <symptom> — proved by \`<the test that fails today, or the one to
   write>\``, and one gate row, `G1`, at the place where the bug shows, in the table
   of `references/formats.md`. In the summary,
   `## Why` is the symptom, `## How` the cause as far as it is known, `## What` the
   fix in a line. Then `bump developer doing "fix: entered
   at the developer"` and `move_card Developer`. Where the project guards its moves the
   bump reads this plan and stops on its gaps: fix what it names, then both again.

6. **Confirm**: the spec, the folder, the card, the kind, the level with who
   chose it, and the next step — `/spec $ID` (the analyst; the architect as
   planner at `light`; the developer for a fix). Mention the branch it recorded; if the
   user is on `main`, say so, because the flow records the branch and does not
   create one.
