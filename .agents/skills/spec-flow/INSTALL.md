# Installing the spec flow on a machine

Everything the flow needs, in the order to do it. Done once per machine; a
repository that ships the flow (this one does) needs only steps 1–3 and 6.

## 1. Claude Code

```bash
curl -fsSL https://claude.ai/install.sh | bash     # or: brew install --cask claude-code
claude --version                                   # 2.1 or later
claude                                             # log in once
```

## 2. Obsidian with its CLI and the `Manager` vault

1. Install Obsidian **1.14 or later** from <https://obsidian.md/download> and open
   it. The CLI talks to the running app; it does not launch it.
2. *Settings → General → Command line interface*: enable it.
3. Create a vault named **`Manager`** (*Open another vault → Create new vault*).
   Any name works with `SPEC_VAULT=<name>` in the environment, but `Manager` is
   the default every command assumes.
4. Put the binary on `PATH` so `command -v obsidian` finds it. macOS falls back to
   the app path on its own; Linux and Windows do not.

   ```bash
   mkdir -p ~/.local/bin
   ln -sf "/Applications/Obsidian.app/Contents/MacOS/obsidian" ~/.local/bin/obsidian   # macOS
   # Linux: ln -sf /usr/bin/obsidian ~/.local/bin/obsidian, or the AppImage / flatpak wrapper
   obsidian version                                # 1.14.x (installer 1.14.x)
   obsidian vaults                                 # lists Manager
   ```

5. Optional, for the drag-and-drop view of the board: *Settings → Community
   plugins → Browse → Kanban* (mgmeyers). The board file is Kanban-compatible
   either way.

## 3. The flow itself

In a repository that ships it, nothing: `.claude/skills/spec-flow/` and
`.claude/commands/spec*.md` arrive with the clone and are the copy that loads.

For every other repository, the same files live under `~/.claude/`. Copy them from
a checkout of this repository and keep the two identical — `~/.claude` is not a
git repository, so back up before overwriting. The blocks on this page are bash
and zsh: in fish, start `zsh` first, since fish refuses a bare `SRC=…`.

```bash
SRC=/path/to/aiwatcher
mkdir -p ~/.claude/skills ~/.claude/commands
[ -d ~/.claude/skills/spec-flow ] && cp -R ~/.claude/skills/spec-flow ~/.claude/spec-flow.bak.$(date +%Y%m%d-%H%M)
rm -rf ~/.claude/skills/spec-flow && cp -R "$SRC/.claude/skills/spec-flow" ~/.claude/skills/spec-flow
cp "$SRC"/.claude/commands/spec*.md ~/.claude/commands/
ls ~/.claude/skills/spec-flow                      # SKILL.md INSTALL.md scripts/ references/
```

What must **not** be installed beside it: the older `ticket-*` and `manager-vault`
skills. They move cards under board columns this flow no longer has.

```bash
ls -d ~/.claude/skills/ticket-* ~/.claude/skills/manager-vault 2>/dev/null && echo "remove these"
```

## 4. Tools the commands call

Standard on macOS and Linux: `git`, `perl` (the CLI timeout), `awk`, `sed`,
`find`, `grep`, `mktemp`. For the build cycle's CI tier: `glab` (GitLab) logged
in, or the forge's CLI the project hook names. Everything else — the test runner,
the dev server, the e2e recipes, the panel driver — is whatever the repository's
hook names; this repository: `just`, Docker (OrbStack), Tilt, and the
`agent-browser` skill for the panel.

```bash
for t in git perl awk sed find grep mktemp glab; do command -v $t >/dev/null && echo "ok  $t" || echo "MISSING $t"; done
```

## 5. The repository's side (once per repository)

```bash
cd /path/to/repo
just setup-hooks            # this repository: core.hooksPath = .githooks (pre-commit, commit-msg, pre-push)
claude                      # then, inside Claude Code:
```

```
/spec-board init
```

`init` scaffolds `Boards/Pipeline.md` in the vault with the seven columns, and —
for a repository that has none — writes `docs/specs/README.md` with the **project
hook**, asking you for what it cannot guess: ID prefix, plans, decision records,
guardrails, verification and single-test commands, gate places and which of them
you start, commit hooks, CI and the deploying branch, contract regeneration. The
hook points at files; it restates nothing.

## 6. Check

With Obsidian open, in a Bash block of a Claude Code session in the repository:

```bash
FLOW=$(git rev-parse --show-toplevel 2>/dev/null)/.claude/skills/spec-flow/scripts/flow.sh
[ -f "$FLOW" ] || FLOW=~/.claude/skills/spec-flow/scripts/flow.sh; . "$FLOW"
spec_check && echo "vault $VAULT, board ok" && hook | head -3 && board_sync
```

Expected: `vault Manager, board ok`, the hook's first lines, and a count of cards
per column. Then the real thing:

```
/spec "A first change"
```

It opens the spec file under `docs/specs/`, the ticket folder with `summary.md` in
the vault, the card in Backlog, and runs the analyst (the architect, as planner,
for a `light` one). In `session` mode it stops where the spec's level ends a run
— after each actor at `high`, four times at `medium`, not before the close at
`light` — and tells you to `/compact`; `/spec <ID>` continues.
`/spec <ID> subagents` persists that mode: the manager delegates each actor to a
fresh subagent and continues without a compact until a question, required approval
or owner-started gate, unresolved blocker, or close. A bare `light`, `medium` or
`high` sets how much of the flow the spec gets (`/spec "A small panel fix" light`
runs planner to close in one run); without it `/spec` classifies the brief and
says why. The whole process — actors,
modes, the loop, where you decide — is `SKILL.md`; the formats, the critic, the
build cycle and the post-mortem are under `references/`.

## When it does not work

| Symptom | Cause | Fix |
|---|---|---|
| every `obs` call prints nothing, then the block fails after 15 s | Obsidian is not running, or the CLI is off | open Obsidian; enable the CLI in Settings |
| `Obsidian is not running, or vault Manager has no board` | no vault of that name, or `init` not run | create the vault, `/spec-board init`; or `export SPEC_VAULT=<name>` |
| `command not found: obsidian` on Linux | not on `PATH` | the symlink in step 2 |
| `No one spec for 'main': …` | several open specs on the branch | pass the ID |
| `… is a legacy folder: run /spec <ID> …` | `/spec-critic` or `/spec-postmortem` on an unfolded folder | run `/spec <ID>` once |
| `fold of … would touch uncommitted work` | dirty files link to the folder | commit or stash them, then again |
| a note shows a newline where code had `\n` | the CLI's limit | cite `path:line` instead of pasting such code |

## Codex

`npm install -g @openai/codex`, `codex login`. The repository's `.agents/skills/`
holds this directory and one `$spec*` stub per action; nothing else to install.
`$spec <ID> subagents` uses the same continuous manager loop, including after an
owner answers; only `session` mode asks for `/compact` between actors. Direct
`$spec-<actor>` actions remain single-actor commands in either mode.
Delegation must be available for a fresh critic and the post-mortem; without it
the flow stops and asks for an independent session rather than faking a review.
