# Specs

One change is one spec, carried by the spec flow (analyst → researcher →
architect → developer → qa → close) at the level it needs (`light`, `medium` or
`high`; `.agents/skills/spec-flow/references/levels.md`). The spec file here is
the repository's record: a line of summary, the plan with its gate while open,
the log, and the final record after close. Closed specs (`status: done`) move to
`archive/` (`flow.sh` searches both `docs/specs/` and `docs/specs/archive/`);
any undone work moves to an open spec whose plan will build it (never to a spec
already at `qa`, and never left only in the closed record). The long form (the
actors' notes, the owner's summary) lives in the owner's vault, not here.

AgentInk is also a *consumer* of this folder: the `specflow` context reads
`## Clarify` sections and writes answers back (docs/adr/0001). The format is
the spec flow's (`.agents/skills/spec-flow/references/formats.md`, also linked
at `.claude/skills/spec-flow/references/formats.md`);
docs/architecture/inventory.md §7 records how dark-factory's differed, as a
lesson only (ADR 0003).

The flow ships with the repository: the canonical skill, its references,
diagrams, commands and `flow.sh` live under `.agents/skills/spec-flow/`, with
symlinks at `.claude/skills/spec-flow` and `.claude/commands/spec*.md` for
Claude Code and `$spec*` stubs under `.agents/skills/spec*/` for Codex and other
agents. A clone needs only an agent CLI and the Obsidian `Manager` vault
(`.agents/skills/spec-flow/INSTALL.md`). `flow.sh` checks itself in both bash
and zsh: `bash .agents/skills/spec-flow/scripts/flow.test.sh && zsh
.agents/skills/spec-flow/scripts/flow.test.sh`.

## Project hook

- **ID prefix:** `INK`
- **Plans:** `docs/plans/dogfooding-hub.md`; the owner's brief and its phases in
  `docs/specs/archive/INK-1-agentink-foundation.md`; the verdict per code area in
  `docs/architecture/inventory.md`.
- **Decision record:** `docs/adr/NNNN-<slug>.md`, template in
  `docs/adr/README.md`. Status *proposed* until the spec closes.
- **Guardrails:** `docs/adr/0001` (import boundaries), `docs/adr/0003`
  (provenance: nothing from dark-factory enters this repository), `CLAUDE.md`
  (the repository's rules for agents), `docs/architecture/security.md` (the
  threat model, a Phase 3 deliverable). Go style: the `samber/cc-skills-golang` skills (MIT), chosen by the owner on
  2026-11-01 — `golang-project-layout` (`main` packages only in `cmd/`, logic
  in `internal/`, `pkg/` only for code external consumers import, the module
  path must match the repository URL), `golang-lint` (one `.golangci.yml` as
  the source of truth, golangci-lint v2, `//nolint:<linter> // reason` only),
  `golang-testing`, `golang-error-handling`, `golang-naming`. Install on the
  machine with `/plugin marketplace add samber/cc` then
  `/plugin install cc-skills-golang@samber`; the repository lists them in its
  `CLAUDE.md` once Phase 1 starts.
- **Verification:** `just gate` (`just test`, `just lint`, `just provenance`)
  runs before every commit; `just e2e` (the whole loop with fakes) runs at the
  end of every phase / close (and as a checkpoint every three committed tasks
  when a spec touches the pipeline). Individual commands: `just test` (Go
  packages and `worker/`), `just lint` (golangci-lint, `ruff` + `mypy`),
  `just provenance` (no upstream name in the tree). One Go test: `just
  test-one ./internal/<ctx>/<slice> TestName`. One worker test:
  `uv run --project worker pytest worker/tests -k <name>`.
  A single-test run passes only on an explicit named `PASS` / executed test:
  exit 0 with zero matched tests or a `SKIP` never turns a row green. A failing
  test outside the spec's paths blocks only after one check on a clean `HEAD`
  worktree; if it fails or flakes there too, log it in `## Open` rather than
  blocking the spec.
  On macOS use a short, physical temporary directory (for example one created
  below `/private/tmp`) in `TMPDIR` for local verification: Unix socket paths
  have an OS length limit and symlinked temporary roots differ from CLI cwd.
  Expose an existing user-installed linter through per-command `PATH` if needed;
  this does not change shell profiles or install software.
- **Gate places:** *local* (`just test`, `just lint`, `just provenance`,
  `just e2e`: the fake agent → WebDAV → stub worker → spec → fake herdr / fake Rex round
  trip, no devices — proved first by native CLI/test commands);
  *live Rex* (`just smoke-rex-rehearsal` free rehearsal against local macOS Rex Server, followed by owner-approved `just smoke-rex-agy`);
  *devices* (a real Boox and a real Supernote on the owner's Tailscale —
  the owner starts these, Phase 3 latency and Phase 4 OCR samples);
  *orb* (an isolated OrbStack Linux machine with real Rex and Claude Code, standing
  in for a VPS; it uses the owner's Claude login, so the owner starts it:
  `just qa-host-probe` is the free rehearsal, then `create`, `login`, `run`, `delete`; it
  does not show the Mac's sleep or a real network); *paid*
  (an OCR model or live agent CLI behind an API — the owner starts it). A row on a device or a
  paid model is never green from a stand-in. Hand a paid or device row to the
  owner as one `just` recipe (with a free rehearsal that spends nothing before
  any paid call) whenever feasible, never a multi-step manual procedure.
  Before the owner gets such a recipe, run it whole with stand-ins, once green and once red: it
  checks every clause of the row's Behaviour and compares the state before and after. The row turns
  green only from the recipe's evidence file; the question offers to open a tab with the command,
  never the result as an option (INK-27: `smoke-worktree-claude` blamed the mission for `.serena/`
  from the owner's own session, and the owner picked the recommended "I ran it, it passed" when no
  run existed). Store
  bounded, redacted QA evidence that needs to survive a reboot under
  `.data/qa/<spec>/` (gitignored), never only in `/tmp`.
- **Guards (INK-2):** `.agentink/workflow.json` asks for an accepted plan before Developer and for
  current results before QA and Done. Run gate rows with `agentink-cli check run <ID> <row>…`, never beside it,
  so that the hub has the result; `docs/` does not make a result stale.
  When a row waits for the owner's word, the question gives the exact browser panel URL
  (`http://127.0.0.1:8090/#board` or the active `--http-listen` port rather than assuming
  the daemon API port `:11975`) and both Polish and English labels: Board (`#board`) →
  double-click the spec's card → the row → `"Podaj własny wynik"` / `"Give my own result"` →
  `"Działa"` / `"It works"` or `"Nie działa"` / `"It does not work"`, with a reason; and it
  says to reload a panel tab opened before `agentinkd` was last restarted (INK-2:
  the owner asked where, and an old tab showed the old Orders; INK-73: wrong port/hash and
  untranslated button labels caused extra QA rounds).
- **Commit:** Conventional Commits (`feat(inbox): …`, `docs(adr): …`,
  `test(platform): …`), one slice per commit series. No hooks are installed
  yet; `git log` is the audit log. The close fast-forwards local `main` to the
  spec branch at once (owner, INK-8); a push waits for the owner.
- **CI:** none yet; a GitHub Actions workflow running `just test lint
  provenance` is a Phase 1 deliverable once the repository exists. No branch
  deploys.
- **Contract validation:** `just contracts` validates all shared
  `contracts/*.schema.json` schemas (`event`, `question`, `page`, `zones`, `ocr`,
  `answer`, `decision-pack`, `workflow`, `profiles`, `skills`) against their
  positive and negative fixtures on both Go (`jsonschema/v6`) and Python (`jsonschema`).
- **Skills:** authored skills live in `.agents/skills/<name>/SKILL.md` with a
  symlink at `.claude/skills/<name>`.
- **Vault:** `Manager` (the default). In a cloud session without Obsidian the
  actor notes are written to the session's scratchpad and the summary is
  posted in the reply; the spec file in this folder is the only record.

## Conventions

- The spec is committed with the code it describes, at the developer's commit
  and at close.
- `## Log` is appended to, never rewritten, and it stays the last section.
- A gate row records what a command actually printed and where it ran. A row
  that cannot pass is a question for the owner, never deleted or softened.
- The plan is read by `agentink-cli` as it is written: the table is `| # | Behaviour |
  Where | Command | Result |`, *Where* starts with the place (the text before the
  first comma), and *Command* is one command in backticks or starts with `by
  hand`. The rules are in the spec flow's `references/formats.md`.
- A spec on an unmerged branch is kept as an untaken proposal.
- Verify external CLI flags locally (`<cli> --help`) before proposing commands
  in `## Clarify` options or spec plans; never offer unverified flags for tools
  absent from the environment. Run isolated local QA hubs with
  `./bin/agentinkd --data "$DATA" --socket "$DATA/agentinkd.sock" --http-listen 127.0.0.1:<port> --render off --rex-bin off --webdav-listen off --obsidian-backup off`,
  and verify `cmd/agentinkd/main.go` flags and `internal/steward/domain/vault_catalog.go`
  provider IDs before writing gate rows (INK-20).
- When a plan rests on how an agent CLI behaves at run time (a hook firing, a
  settings key accepted), the researcher settles it with a minimal live probe
  before the architect, run by the owner if it spends quota (INK-8 RQ2 B).
  The same holds for what the hub recognises in a CLI's events: compare the
  newest missions of each CLI with what git says changed, never only the events
  the code already matches (INK-17 read "claude 45/45" over `Write` and `Edit`
  while new Claude missions wrote through `Bash`).
- In `mode: subagents`, keep `flow.sh`, Obsidian vault updates, `agentink-cli check run` /
  `spec move`, and `mise`-shimmed host tool invocations in the orchestrating session (or
  pass explicit per-command `PATH`), because sandboxed subagents cannot access the vault
  or host shims outside the workspace (INK-72).
