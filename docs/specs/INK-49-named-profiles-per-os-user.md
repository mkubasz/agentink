---
id: INK-49
title: Named profiles for one OS user, shared by every client
step: analyst
status: todo
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-21
updated: 2026-12-21
tags: [spec/INK-49, area/platform, area/desktop, area/cli]
---
<!-- spec-card -->

# INK-49 — Named profiles for one OS user

> **Terminology update (2026-12-28, [INK-66](INK-66-users-profiles-and-an-offline-local-core.md)).** In this spec "profile" means
> what INK-66 calls an **instance**: named roots, one hub, nothing shared. INK-66 reserves *profile* for a user's workspace with a
> world and the whole domain, inside an instance, and lifts the "multiple users on one hub" exclusion below. Unless the owner
> answers INK-66 Q8 otherwise, read "profile" as "instance" here (`--instance`, `AGENTINK_INSTANCE`, `instances/<name>/`,
> `agentink-cli instance …`); the mechanics are unchanged.

## Summary
One operating-system user can own several AgentInk **profiles** (for example `default`, `work`,
`client-x`). A profile is a self-contained set of data, configuration, state, cache and private IPC.
Desktop (Tauri, Wails, GPUI), Web and `agentink-cli` all use the same active profile of the user instead of
each keeping its own directory, and several profiles can run side by side. Preview stays an
ephemeral profile. Decision: [ADR 0043](../adr/0043-named-profiles-per-os-user.md). Architecture:
[`profiles.md`](../architecture/profiles.md). Builds on the proposal
[personal profiles and server storage](../plans/personal-profiles-and-server-storage.md) (one profile
per account) and adds named profiles on top; credentials follow
[secret storage and IAM](../plans/secret-storage-and-iam.md).

## Why
Today every way of starting AgentInk picks its own data directory, so switching the shell looks like
losing the projects. On the owner's laptop there are already two profile directories with no shared
history (`~/.local/share/agentink` for a bare `agentinkd` and
`~/.local/share/com.aispiritlabs.agentink/hub/data` for Tauri), and Wails and GPUI would add two more.
The owner also wants to keep separate bodies of work (employer, client, private) apart on one account
without creating system users.

## What
1. A profile has a name (`[a-z0-9][a-z0-9-]{0,31}`) and one root per XDG class: data, config, state,
   cache and runtime, resolved in one place (`internal/platform/config`).
2. The active profile is chosen by, in order: `--profile`, `AGENTINK_PROFILE`, the stored choice, `default`.
   An explicit `--data` (existing flag) still wins and means a custom, unnamed profile.
3. One hub (one writer) per profile, each with its own socket, dynamic loopback port and data lock.
   Profiles are isolated: no cross-profile reads, no shared index, no shared credentials.
4. Every client resolves the profile the same way, so Tauri, Wails, GPUI, Web and `agentink-cli` see the same projects.
5. `agentink-cli profile list | new <name> | use <name> | rename <old> <new> | rm <name>` and `agentink-cli profile import <path>`
   (explicit copy into a new profile; never merges or overwrites).
6. Desktop shows the active profile in the header and offers a picker; switching starts or attaches to that
   profile's hub without stopping the others.
7. Preview mode uses a throw-away profile in a temporary directory and never touches a real one.
8. The Server variant is unchanged: one profile per service instance, explicit selection, no implicit accounts.

## Out of scope
Multiple users on one hub, authentication and permissions between profiles (INK-66 designs users and profiles inside an instance), syncing profiles across
machines, moving the DuckDB index to the cache directory (tracked in the personal-profiles plan),
packaging changes, secret migration, macOS and Windows paths (validated separately).

## Clarify
One round, recommended answer first. Not answered yet; the plan proceeds with the recommended answers.

1. **Where do profile roots live?**
   a. (Recommended) `$XDG_DATA_HOME/agentink/profiles/<name>/` and the same `profiles/<name>/` under config,
      state, cache and runtime. One predictable tree per class.
   b. One directory per profile that holds everything (`~/.agentink/<name>/`); simpler to copy, but breaks XDG.
2. **What happens to the two existing directories?**
   a. (Recommended) Offer `agentink-cli profile import` for each; nothing is moved automatically. Both are empty of
      projects today.
   b. Treat `~/.local/share/agentink` as the `default` profile in place and leave the Tauri directory alone.
3. **Where is the active profile stored?**
   a. (Recommended) A small `active-profile` file in the config root, read by every client; `--profile` and
      the environment override it for one run.
   b. Only environment and flag, no stored choice; every launcher must set it.
4. **May two profiles run at the same time?**
   a. (Recommended) Yes, each with its own hub, socket and port.
   b. One at a time; switching stops the current hub.

## Plan
1. Spec, ADR 0043, architecture note (this commit, before code).
2. Tests first for path resolution: names, precedence, isolation, preview, custom `--data`.
3. `internal/platform/config`: `Profile`, resolver, validation, `cfg.Validate()`; keep flags and env precedence.
4. `cmd/agentinkd` and `cmd/agentink-cli`: `--profile`, `agentink-cli profile …`, data lock per resolved root, per-profile socket and port.
5. Desktop shells: pass the resolved profile to the sidecar, drop per-app data directories, header picker.
6. `agentink-cli profile import` with staging copy, checksum comparison and refusal on a populated target.
7. Gate: `just gate`, `just race` (lifecycle), two-profile concurrency proof, live check in each shell.

## Log
- 2026-12-21 — opened from the owner's request: one OS user, many profiles; draft written, Clarify unanswered.
