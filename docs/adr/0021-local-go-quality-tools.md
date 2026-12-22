# 0021 — Repository-local Go quality tools

- **Status:** proposed
- **Date:** 2026-12-18

## Context

The existing `just gate` and `.golangci.yml` govern code quality, but developers
had no reproducible entry point for Go benchmarks, profiles, LSP diagnostics,
or stepping through tests. Adding a quality server to the default gate would
make normal offline development depend on another service.

## Decision

Keep `just` and the existing lint policy. Install versioned developer commands
into ignored `.bin/go-tools` using `go install path@version`, leaving the main
module and user-wide toolchain untouched. Use the Go standard library and
toolchain for benchmarks and CPU/heap profiles. Keep SonarQube Community and
SonarScanner CLI in an opt-in Compose project with pinned images and a local
server. No debug, profiling, or quality-analysis service is added to `agentink-service`.

## Consequences

Initial bootstrapping needs release downloads; ordinary Go builds do not.
Compiler upgrades may require updating tool pins. SonarQube needs a configured
local project and token, and its findings supplement rather than replace the
existing gate.
