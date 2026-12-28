---
status: proposed
date: 2026-12-21
---

# 0043 — Named profiles per OS user

> **Terminology note (2026-12-28):** [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md) uses
> *profile* for a user's workspace (world plus domain) inside an instance. What this ADR calls a *profile* is that ADR's **instance**
> (named roots, one hub, one lock). The decision stands; only the word changes, to `instance`, when INK-49 is built.

## Context
Each way of launching AgentInk keeps its own data directory (bare `agentinkd`, Tauri, Wails, GPUI, the Web
service), so the same user sees different projects depending on the shell. The owner also wants several
separate bodies of work on one account. The personal-profiles plan fixes the first problem with one
profile per account but leaves the second open.

## Decision
A **profile** is a named, self-contained set of roots (data, config, state, cache, runtime) under the
user's XDG directories, `…/agentink/profiles/<name>/`, with a `default` profile. The name matches
`[a-z0-9][a-z0-9-]{0,31}`. One hub (one writer, one lock, one socket, one dynamic loopback port) runs
per profile; several may run at once. All clients resolve the profile through one function in
`internal/platform/config`: `--profile`, then `AGENTINK_PROFILE`, then the stored `active-profile`, then
`default`; an explicit `--data` stays a custom unnamed profile. Profiles share nothing: no index, no
credentials, no endpoint. Migration is an explicit copy (`agentink-cli profile import`), never a merge. Preview
uses a throw-away profile. The Server variant is out of scope and unchanged.

Alternatives considered: system users per profile (heavy, breaks desktop sessions); one directory per
profile outside XDG (breaks backup and cleanup conventions); one hub serving many profiles (one failure
domain, needs in-process isolation and authorisation that do not exist yet).

## Consequences
- Shell choice no longer changes which projects appear; old per-app directories become import sources.
- More processes when several profiles are active; each needs its own lock and port handling.
- Profile names and roots become a stable on-disk contract; renaming a root later needs a migration.
- Must be verified: two profiles on one data root refused, two profiles side by side isolated,
  preview leaves real profiles untouched, import refuses a populated target.
