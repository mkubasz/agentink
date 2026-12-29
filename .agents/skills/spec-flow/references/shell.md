# The shell contract — `scripts/flow.sh`

Source it at the top of every Bash block that touches the flow; shell state does
not persist between tool calls:

```bash
FLOW=$(git rev-parse --show-toplevel 2>/dev/null)/.claude/skills/spec-flow/scripts/flow.sh
[ -f "$FLOW" ] || FLOW=~/.claude/skills/spec-flow/scripts/flow.sh; . "$FLOW"
```

When the spec's branch is checked out in another worktree, source `flow.sh` in that worktree or set `SPEC_FLOW_ROOT=<worktree>/docs/specs`, because `bump` writes the spec under `$SPEC_ROOT`, taken from `git rev-parse --show-toplevel` of the current directory; sourced from the main checkout, it leaves the spec modified there and the main checkout dirty (UB-19).

Sourcing runs the preamble: `REPO`, `REPO_NAME`, `SPEC_ROOT` (`SPEC_FLOW_ROOT`
overrides), `VAULT` (`SPEC_VAULT` overrides, default `Manager`), `BOARD`,
`BRANCH`, `BTAG`, `NOW`, `TODAY`, `FOLD`, `VAULT_DIR` (`SPEC_VAULT_DIR` overrides; the vault's folder on disk),
and last the mode from `host_where`: `FLOW_MODE` (`vault`, `folder` or `stopped`) and, on a
host, `HOST_PROJECT`, `HOST_SPEC`, `HOST_NOTES`, `HOST_ZONE`, `HOST_DIR` (see *On a host*
below). Then the functions:

| Function | Does | Sets |
|---|---|---|
| `obs <cli args>` | the Obsidian CLI (`obs_cli`) with the banner stripped and a 15 s alarm; in folder mode `folder_obs`, the same words over the files under `notes_dir`; stopped, it refuses | — |
| `vault_read <path> <marker>` | a note's content, read up to five times (once in folder mode), 1.5 s apart, until it holds the marker (an ERE); then the file in `VAULT_DIR` if it holds the marker; else names the path and returns 1 | — |
| `vault_write <path> <file> <marker>` | overwrites a note with the file's content; refuses content without the marker, and reads it back | — |
| `spec_check` | Obsidian open, the vault there, the board scaffolded; else says what to do. In folder mode nothing to check; stopped, it says to start the daemon | — |
| `hook` | prints the project hook from `docs/specs/README.md` | — |
| `resolve_spec [ID]` | the spec by ID, or the open one on this branch (on a host, the `spec` of `agentink-cli host where`); folds a legacy folder when `FOLD=1`; opens the ticket folder for a spec that names none (no `vault:` line) and whose index does not read | `ID TITLE NAME SPEC EXTRA TDIR IDX MODE LEVEL` (`high` for a spec with no `level:` line) |
| `note <actor>` | the actor's note path in the vault (on a host, `$HOST_NOTES/<ID>/…`) | — |
| `open_note <actor> <hard\|balanced\|none> <title>` | the note, if it does not exist. On a host it first brings the hub's notes (`host_notes`) and logs in the note when they are not fresh or not brought (once a change of state, not once a call), and which earlier actors left no note | — |
| `set_section <note> <Section> <file>` | replaces one section of a note with the file's body; refuses a body with nothing but blanks | — |
| `section_line <note> <Section> <text>` | appends `- <date> — <text>` at the end of one section, the date from the clock when it is written | — |
| `note_log <note> <line>` | appends a dated line to the note's `## Log` | — |
| `move_card <Column> [x]` | the card under that column, blank runs squeezed; nothing on a host | — |
| `bump <step> <status> <line>` | the spec's and the index's frontmatter, a log line in both, *Where it stands* in the summary; through `agentink-cli spec move` when the hub knows the project. Into Developer, QA and Done of a project that guards its moves it asks first and writes nothing on a no (*Guarded moves*). Always before `move_card`. On a host step `done` is refused | — |
| `register_spec` | `agentink-cli spec new <spec file>`, so the hub reads a new spec at once; nothing on a host | — |
| `spec_new_title <title> [mode] [level]` | on a host only: `agentink-cli spec new --title`, the hub numbers the spec and the daemon writes it into this worktree's specs directory; the printed `path` must be there with the printed id, and in this worktree's `SPEC_ROOT` (compared with `pwd -P`; the clone's is refused, naming it), and the file `resolve_spec` would take (`spec_find`), then `resolve_spec` on it; a refusal sets no variable and opens no folder; exit 3 opens nothing, and a retry with the same title returns the same spec | `ID SPEC` and `resolve_spec`'s |
| `host_where` | runs at sourcing: `agentink-cli host where` → `folder` at 0 (its clock, `NOW` and `TODAY`, in the hub's `zone`), `stopped` at any other exit (3, or 142 when the alarm cut it) that printed a `host:` line, or at 0 with no `notes_dir`; `vault` otherwise; returns 3 when stopped | `FLOW_MODE HOST_*` |
| `host_notes <ID>` | `agentink-cli host notes <ID>`: the hub's notes into `notes_dir/<ID>`, never over one changed here | `NOTES_FRESH NOTES_SOURCE NOTES_AS_OF` |
| `reopen <actor> <why>` | appends *work started: <why>* to a note that ends in *feedback written*, so `next_actor` runs that actor again; does nothing for a note that is open or does not exist. Every send-back is `bump` and then this | — |
| `set_mode <session\|subagents>` | the spec's `mode:` and the index's, the index read first so a refused one leaves the spec as it was | `MODE` |
| `set_level <light\|medium\|high> "<who>: <why>"` | the spec's `level:` and a log line `level <level> — <who>: <why>`; refuses an unknown level, a missing who or spec file, anyone but `owner` going below the last level the owner set, and anyone but `owner` lowering it once the step is developer, qa or done | `LEVEL` |
| `snap` | prints a tree object of the working tree as it stands — tracked and untracked, ignored files left out, a submodule by its commit only — through a copy of the index, touching neither the index nor the files; two of them are a build round's delta, `git diff <before> <after>`. Returns 1 and no tree when `git add -A` fails (a nested repository with no commit). The tree has no ref: a `git gc --prune=now` removes it, and a round whose earlier tree is gone is a full review | — |
| `finished <actor>` | true when the last of the note's *work started*, *work written* and *feedback written* log lines is *feedback written*, read through `vault_read` | — |
| `after <actor>` | the next actor, `close` after qa | — |
| `open_rows [spec]` | gate row IDs whose Result holds neither ✅ nor ⏭, one per line | — |
| `next_actor` | which actor `/spec` runs, from the files | `NEXT` |
| `queue_next <plan file>` | the first entry of the file's `<!-- spec-queue -->` list whose spec is not closed; returns 1 when every entry is closed, 2 for a file with no queue or an entry naming a spec with no file | `QN`, and `QID` (a spec) or `QTITLE` (a brief nobody opened) |
| `queue_claim <plan file> <n> <ID>` | writes the ID at the front of entry `n`, keeping its title and note; refuses an entry that names a spec already | — |
| `fold_legacy` | a six-note folder into one spec file; refuses dirty files | `SPEC` |
| `board_init` | the seven columns, never over cards; refused on a host | — |
| `board_sync` | this repository's cards rebuilt from its spec files; refused on a host | — |
| `vault_open` | the index and an empty summary for a spec without a folder | — |

## What to know

- **A section body comes from a file**, never from an argument the shell has
  expanded: `cat > "$t" <<'EOF' … EOF`, then `set_section "$(note architect)" Work "$t"`.
  The body may hold `$`, quotes and fences; a line that is exactly `## <name>`
  ends the section, so a fence never holds one.
- **The CLI turns a literal `\n` or `\t` inside `content=` into the character**,
  with no escape. A note never holds code with them: cite `path:line`. The spec
  is written by the shell and has no such limit.
- `create` without `overwrite` refuses an existing note; `append` refuses a
  missing one; multi-line `append` works.
- **A vault read sometimes comes back empty for a minute**: the vault is in
  iCloud Drive, and the CLI answers nothing under load. `set_section`,
  `note_log`, `bump`, `move_card` and `board_sync` go through `vault_read` and
  `vault_write`, so an empty read is tried again and never written back over
  the note. One that returns 1 wrote nothing: run it again. `bump` reads the
  index and the summary before it touches the spec. The CLI read AW-33's 87 KB
  architect note as nothing on every try: reads fall back to the file in
  `VAULT_DIR`, writes stay the CLI's. `scripts/flow.test.sh`
  checks this over a directory, with no Obsidian.
- The Bash tool is zsh on macOS: `status` is read-only, a `case` inside `$( )`
  does not parse, an unmatched glob fails the command, a glob in a scalar
  assignment stays literal (`f=docs/ADR/ADR_0086_*` keeps the star;
  `f=(docs/ADR/ADR_0086_*)` expands), and `echo ====` fails: a word starting with `=`
  is a command lookup. An unquoted `$P` is never split on spaces (`P="a b"; git add $P`
  names one path): several paths go in an array, `P=(a b)` and `"${P[@]}"`. Quote a tool's glob: `--include='*.rs'`. The script globs nothing.
  `$PIPESTATUS` is empty: a pipe's exit status is `${pipestatus[1]}`, or `setopt
  pipefail` first (AW-75's G4 ran twice).
- A command handed to the owner runs in the owner's shell, not the tool's, and
  the owner's is fish: one line, with no heredoc, no `for … do` loop and no
  bare `VAR=value`. Fish cannot source `flow.sh`, so its functions are handed
  over as `zsh -c '. <path>/flow.sh && <function>'`. No `<placeholder>` in it:
  zsh and fish read `<file>.jsonl` as redirects, and TE-1's left an empty file
  in the repository root; give the real value or ask for it. Check the arguments
  against the command's usage line first: TE-1 handed `teacher personal except`
  three ids, and it takes one.
- Never `sed -i`: BSD and GNU disagree about its argument. Write a temporary
  file and `mv`.
- `bump` rewrites the spec's frontmatter with `awk` and only there: a spec quotes
  YAML often enough that a `sed` over the whole file would rewrite an example.

## Guarded moves (INK-2)

A project whose `.agentink/workflow.json` names `require_accepted_plan` or
`require_current_checks` lets a spec into Developer, QA and Done only on evidence:

- `bump developer|qa|done` first runs `agentink-cli check ready <ID> --for <step> --status
  <status>` in the checkout that holds the spec, with 15 s for an answer. **0** goes on.
  Anything else stops it before the spec, the index and the summary are written, with
  agentink-cli's own words: what is missing and, after `Fix:`, the command that brings it.
  1 is a no, 3 a silent hub, 4 a waiver the owner has not answered; an `agentink-cli` with no
  `check`, or none, says `Fix: just build`.
- So `bump` comes before `move_card`, before `reopen` and before anything is deleted.
- Going back, staying and waiting (`developer` from QA, `qa blocked`) are free where the
  settings say so; agentink-cli sees that in the checkout and needs no hub for it.
- What it asks for: into Developer a plan with no gap (`agentink-cli check plan <ID>` lists
  them); into QA every task ticked and the gate command green on this code
  (`agentink-cli check run <ID> gate`); into Done every row confirmed or waived
  (`agentink-cli check status <ID>`), and at the close's last bump the same rows again.
- A result belongs to the code it ran on: a later edit makes it stale, except under the
  folders the settings leave out.
- With no guard named nothing is asked and nothing changes. On a host nothing is asked
  either, and `bump` says so.

## On a host (folder mode, INK-19)

A host mission's directory has no Obsidian. At sourcing `host_where` asks `agentink-cli host where`:

- **0** — this directory is on a host: `FLOW_MODE=folder`. The notes, the index and the
  summary are files under `$HOST_NOTES/<ID>/`, written through a file beside them and a
  rename. A path is `$HOST_NOTES/<ID>/<name>`, the ID with no dot and the name matching
  `^[A-Za-z0-9_][A-Za-z0-9._-]{0,100}\.md$` (contract §6); the daemon carries them to the hub, which keeps the main copy and mirrors them to
  the vault only when Obsidian is on. A path outside that folder is refused, so there is
  no board: `move_card` does nothing and the panel's board shows the step. `bump` and
  `set_level` go to the hub by `HOST_PROJECT` with `--timeout 8s` (the daemon waits 7);
  no answer in time writes the spec here, and the daemon sends it later. Log times are in
  the hub's zone. `bump done` is refused: a spec closes on the Mac. A new spec is
  `spec_new_title`; the spec file and the extra file never enter a commit, and `main`
  comes in by `agentink-cli host merge-main`.
- **3** with a `host:` line (read from the local file even with the daemon down), or an
  alarm-cut call that printed one — a host whose daemon does not answer:
  `FLOW_MODE=stopped`, sourcing returns 3, and every writer refuses, naming `agentink-cli host run`.
  Exit 3 with no `host:` line is not a host: the vault. Exit 0 with no `notes_dir` stops
  too (an `agentink-cli` older than the daemon).
- **1** (not a host, from a local file) and **2** (an `agentink-cli` without `host`), or no `agentink-cli`:
  the vault, byte for byte as before; `flow.test.sh` compares a run against the
  `flow.sh` of `FLOW_BASELINE` (default `28bedd4`, the commit before folder mode).

On a host, sourcing, `open_note`, `bump`, `set_level` and `register_spec` survive a caller's `set -e` and `set -u` in bash and zsh: an `agentink-cli` exit is caught
as `rc=0; out=$(…) || rc=$?`, never as `out=$(…); rc=$?`.

## Legacy folders

Specs opened before 2026-10-12 are folders of six phase notes under `docs/specs/`
(`<ID>-<slug>/_index.md`, `01-investigation.md` … `06-deploy.md`). `/spec` and
the actor commands (`FOLD=1`) fold one into a spec file the first time they
resolve it, mechanically and without dropping a line: the index, each note with
its headings one level down, every log in file order; `vault_open` then gives it
a ticket folder, and the actor that runs next reads the folded sections as its
predecessors' work. The fold rewrites links to the folder in every tracked file,
so it refuses while any of those files, or the folder, has uncommitted changes.
An untracked folder folds too — it has nothing in git to lose — but the folded
file is then the only copy, so commit it with the next commit.
`/spec-critic` and `/spec-postmortem` never fold. Old step names map to actors:
investigation, research → researcher; spec, design, critique, plan → architect;
job, build, review → developer; tests, deploy, gate → qa. Delete `fold_legacy`
and this section when no folder is left.
