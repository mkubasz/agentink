---
status: proposed
date: 2026-12-22
---

# 0034 — Rename the `ink` and `inkd` binaries to `agentink-cli` and `agentink-service`

## Context
The two executables are called `ink` and `inkd`. The names are short but not self-explanatory, collide
with the common word "ink" (the e-ink theme, handwriting strokes, the `internal/ink` context) and do not
say which one is the client and which one is the long-running hub. The owner wants names that carry the
product name and the role.

## Decision
- The CLI client `ink` becomes **`agentink-cli`**; the hub daemon `inkd` becomes **`agentink-service`**.
- The `main` packages move to `cmd/agentink-cli` and `cmd/agentink-service` (ADR 0002 keeps `main`
  packages in `cmd/` only). Build output is `.bin/agentink-cli` and `.bin/agentink-service`.
- It is a clean cut: no `ink`/`inkd` symlinks, no compatibility wrapper. Hooks already written into agent
  configuration (Claude Code, Pi, Codex) must be rewritten with `agentink-cli hook install`.
- Documentation, specs and ADRs are rewritten to the new names, including the historical ones.
- **Unchanged:** the Go module path, the `internal/ink` bounded context, the `AGENTINK_*` variables, the
  `ink` agent skill name, and persisted actor identifiers inside existing events (`"ink"`, `"inkd"`),
  because they are data that old logs already contain.

Alternatives considered: rename only the build output (leaves every doc and hook wrong); keep `ink` and
`inkd` as symlinks (hides stale hooks, and the owner chose a clean cut).

## Consequences
- Every installed hook, MCP registration, systemd unit and package that names the old binaries breaks until
  reinstalled or rebuilt. A running `inkd` keeps working until it is restarted.
- Commands get longer; shell completion or an alias in the user's own shell is the owner's choice.
- The sidecar names in the Tauri, Wails and GPUI shells and in the installers change with the binaries.
