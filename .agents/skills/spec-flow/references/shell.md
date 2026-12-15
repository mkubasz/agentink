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
`BRANCH`, `BTAG`, `NOW`, `TODAY`, `FOLD`, `VAULT_DIR` (`SPEC_VAULT_DIR` overrides; the vault's folder on disk). Then the functions:

| Function | Does | Sets |
|---|---|---|
| `obs <cli args>` | the Obsidian CLI with the banner stripped and a 15 s alarm | — |
| `vault_read <path> <marker>` | a note's content, read up to five times, 1.5 s apart, until it holds the marker (an ERE); then the file in `VAULT_DIR` if it holds the marker; else names the path and returns 1 | — |
| `vault_write <path> <file> <marker>` | overwrites a note with the file's content; refuses content without the marker, and reads it back | — |
| `spec_check` | Obsidian open, the vault there, the board scaffolded; else says what to do | — |
| `hook` | prints the project hook from `docs/specs/README.md` | — |
| `resolve_spec [ID]` | the spec by ID, or the open one on this branch; folds a legacy folder when `FOLD=1`; opens the ticket folder for a spec that names none (no `vault:` line) and whose index does not read | `ID TITLE NAME SPEC EXTRA TDIR IDX MODE LEVEL` (`high` for a spec with no `level:` line) |
| `note <actor>` | the actor's note path in the vault | — |
| `open_note <actor> <hard\|balanced\|none> <title>` | the note, if it does not exist | — |
| `set_section <note> <Section> <file>` | replaces one section of a note with the file's body; refuses a body with nothing but blanks | — |
| `section_line <note> <Section> <text>` | appends `- <date> — <text>` at the end of one section, the date from the clock when it is written | — |
| `note_log <note> <line>` | appends a dated line to the note's `## Log` | — |
| `move_card <Column> [x]` | the card under that column, blank runs squeezed | — |
| `bump <step> <status> <line>` | the spec's and the index's frontmatter, a log line in both, *Where it stands* in the summary | — |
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
| `board_init` | the seven columns, never over cards | — |
| `board_sync` | this repository's cards rebuilt from its spec files | — |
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
