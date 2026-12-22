# 0021 — The module map lives in the hub and only the panel writes it

- **Status:** accepted (2026-12-19 — accepted on `INK-17`'s green gate, `G1`–`G11`)
- **Date:** 2026-12-19
- **Spec:** [INK-17](../specs/archive/INK-17-module-criticality-map-and-cross-project-context.md) · **Decision point:** D11 (with D6, D8, D9, D10, D13)

## Context
The owner marks paths of a project as modules, each with an importance and a
priority, so that launched agents know which modules matter more and the owner
sees changes to them first. Only the owner may change the map; an agent may
propose a change in the Inbox (D10).

A project's settings live in two places today. Files under `.agentink/` in the
repository, such as the village layout (`internal/projects/village/village.go:25`),
are read only from the registered folder, and an agent working there can edit
them like any other file. The hub's own data, such as the project registry
(`internal/projects/domain/project.go`), is changed through events
(ADR 0001, ADR 0005). Neither place enforces "owner only" by itself.

Projects also know nothing about each other, and the mission block tells the
agent not to guess another project (`internal/agents/domain/skills.go:282`).
ADR 0011 keeps projects separate and lets them meet by contract.

## Decision
- The map is an event in the project's log, `ProjectModulesSet`, which carries
  the whole map and its revision. A write based on an older revision is refused
  with 409.
- A module is a path (a file or a directory, matched by whole segments, the
  longest match wins), a name, an importance `high|low`, a priority `high|low`
  and a note. Importance `high` is what the panel calls "Critical module".
- The map also holds the production ref (default `origin/main`) and, per module,
  dependencies: a registered project, a path in it and a note.
- The only write route is on the panel's HTTP listener behind `LocalLaunchGuard`
  (`internal/platform/httpapi/listen.go:67`). The Unix socket has the
  read alone, which is what `agentink-cli module ls` uses; MCP has no tool for the map.
- The map informs. It never stops, messages or reconfigures an agent. A
  dependency lets the agent read the named path; a change there is asked for in
  the Inbox.
- `internal/app` hands the map to the other contexts; they do not import each
  other.

## Alternatives
- **A file in the repository, `.agentink/modules.json`.** It is versioned and
  travels with the code, but an agent working in the registered folder can change
  it with immediate effect, so D10 would be an agreement and not a safeguard.
- **The same file, used only after the owner approves it in the panel.** It keeps
  both the history and the control, at the price of one more task and an approval
  after each branch switch that changes the file.

## Consequences
- An agent cannot change an importance as a side effect of editing files.
- The guard checks the address and the origin, not who is calling: a process on
  this machine that sends the request on purpose can still write the map. This is
  recorded in `docs/architecture/security.md`.
- The map is not in git. It does not appear in a review and has to be entered
  again on another machine.
- `ProjectModulesSet` stays readable for as long as the log does; a new shape is
  a new event or an added optional field.
- Moving to a file later means exporting a handful of paths and a new ADR.
- The map reaches only missions that the hub launches. A session opened by hand
  gets no block and has to run `agentink-cli module ls`.
- The "Critical module" note in the Changes tab is only as good as the hub's
  knowledge of who wrote a file. Claude Code now writes files by shell command,
  which the hub does not recognise: such a file is marked "author unknown" while
  it is uncommitted and leaves the tab after a commit. The map, the prompt and
  *What shipped* do not depend on it. INK-21 decides how to close this gap.
- Verified at the gate: the socket has no write route, a stale revision gives
  409, a project without a map gets the same mission prompt as before, byte for
  byte, and a live mission had the marked module in its first prompt.
