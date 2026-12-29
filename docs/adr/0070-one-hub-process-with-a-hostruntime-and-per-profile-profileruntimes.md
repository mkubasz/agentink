---
status: proposed
date: 2026-12-28
---

# 0070 — One hub process with a HostRuntime and per-profile ProfileRuntimes, and the migration policy

- **Spec:** [INK-69](../specs/INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md) · **Builds on:** [ADR 0052](0052-context-modules-and-transport-per-context.md), [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md), [ADR 0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md), [ADR 0068](0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md), [ADR 0050](0050-hub-backup-targets-and-restore.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md) · **Works with:** [ADR 0069](0069-guaranteed-delivery-by-a-durable-consumer-cursor-in-the-profile-activation.md)

## Context
ADR 0064 made the profile the tenancy boundary and promised a per-profile runtime registry. `tenancy.Middleware` and `tenancy.Registry[T]` exist (INK-66), but nothing in the hub uses them: `internal/app.App`
is one struct that owns one `eventlog.Store`, one `hub.duckdb`, one `bus.Bus`, the vaults and every worker, so the hub can serve exactly one profile, and devices, hosts and the selected world
share the pseudo project `hub` in that one store. The session hub is the exception: it already keeps one activation per scope. The owner decided (2026-12-28) on **one process** with a multi-profile hub, rolled out in steps,
and on migrating existing data automatically at start with the CLI kept.

## Decision
1. **One hub process, two runtimes.** `HostRuntime` holds what is shared: agent runners (`rex` runtime, `agentRefs`), sandboxes and quotas, listeners and their route tables, the device registry and tokens,
   instance settings, the vaults of credentials, the remote-host registry, the session hub as front door. `ProfileRuntime` holds the profile's event store, bus, DuckDB index, projections, workers, activity log, workflow library (owner's choice, INK-69 Q12 = B; migration copies it),
   SSE broker, inbox, missions, specs, knowledge, orders, scout expeditions, the session activation and its feed. INK-69 tabulates every `App` field.
2. **Opened lazily through `tenancy.Registry[*ProfileRuntime]`** per `tenancy.Scope`, shared between concurrent callers, closed by `CloseIdle` on a ticker owned by a `lifecycleUnit` of `cmd/agentinkd`
   (idle TTL configurable; default 15 minutes). A runtime with an open request, SSE stream, channel socket or running mission is not idle. A request for a profile that does not exist is `404`; only `POST /v1/profiles` creates one.
3. **Request scope comes from the credential and the header.** `tenancy.Middleware` resolves the scope; the header picks a profile of the credential's user and can never reach another user; no header means the default profile. Handlers obtain stores
   from the `ProfileRuntime` of the request, never from a field of `App` and never from a global path.
4. **Layout.** `<data>/instance/` (host files, `layout.json`, the instance event store with devices and hosts, vaults) and `<data>/users/<user>/profiles/<profile>/` (`profile.json`, `projects/`, markdown, attachments, `session/`, the disposable `index.duckdb`).
   One DuckDB file per profile (ADR 0012: it is dropped and rebuilt from `events.jsonl` at every open), so profiles share no SQL state; the host sets a memory limit and thread count per open instance.
5. **Rollout in steps, each shippable:** (a) layout with the default profile only, behaviour unchanged; (b) scope per request; (c) a second profile (`/v1/profiles`, `internal/accounts`) with an isolation suite; (d) `client` tokens bound to user and profile (INK-55 Q10); (e) a feed and channel per profile.
6. **Instance-level events.** The old `hub` project log moves whole to the instance store; devices and hosts keep their events there on a small host bus; the world becomes a profile event (`ProfileWorldAssigned`), the default profile's world derived from the last old selection.
7. **Migration policy.** Automatic at hub start by default and as `agentink-cli instance migrate [--dry-run] [--rollback]`. Detection by `instance/layout.json`. Order: lock (`filelock.Try` on `instance/migrate.lock`, the second process exits at once), backup of the durable files
   (ADR 0050 set format; INK-52 code may not exist yet, then the smallest local writer behind the same `Target` port), journal `instance/migration.json`, idempotent renames (one filesystem; no copy fallback), `profile.json`, and `layout.json` last. Every step
   is safe to repeat; a conflict stops; recovery after a crash resumes forward; rollback restores the backup and runs only on explicit command. `AGENTINK_AUTO_MIGRATE=off` makes the hub refuse the old layout and name the command. A layout newer than the binary is refused.
   **Implementation status (INK-69 slices M2 to M4).** The migrator is `internal/platform/migrate` and `agentink-cli instance migrate`. The hub hook (`AGENTINK_MIGRATE_ON_START`, `--migrate-on-start`) is built
   and, since H4, **defaults to `on`** (the hub reads the instance and profile layout; the G11 and G12 e2e prove a start on the old layout); `AGENTINK_AUTO_MIGRATE=off` makes the hub refuse the old layout. The backup is the
   whole data directory as a gzip tar behind the `Target` port (no INK-52 code existed), written to `<data>.backup/<stamp>` by default or to `--backup-dir` / `AGENTINK_MIGRATE_BACKUP_DIR` (never inside the data
   directory); a rollback after a finished migration needs `--force`.
8. **Isolation is tested from the route table.** A `routes_scope` golden classifies every route (host, profile, instance, public) and fails for an unclassified new route; the isolation suite iterates the classified routes across two profiles and two users.

## Consequences
- `App` shrinks into composition; the refactor is mechanical but large, so it is cut into slices H2a to H2c behind an unchanged default profile, with the route and type goldens as the safety net.
- Modules that mix levels (`ink`, `scout`, `hosts`) split their `Deps`; naming collisions (`profiles` as the agent catalog) are removed.
- Several open DuckDB instances cost memory; idle close and a per-instance limit bound it. A profile with a continuous stream never closes, by design.
- Starting from the old layout is a one-way step guarded by a backup; an older binary refuses the new layout.
- The hub is still one writer per profile (ADR 0058, 0065); the process is the home of many profiles.
- Package-level mutable state in slices would leak across profiles; slice H2a audits and removes it.
- Revisit triggers for the cluster in ADR 0067 are unchanged; this is the in-process form of "identity-addressed activations per profile".

## Alternatives considered
- **A hub process per profile behind a supervisor:** strong isolation, but several processes on a desktop, several sockets and tokens, and the shared agent runners and quotas become cross-process.
- **A profile path prefix on every route (`/v1/profiles/{id}/...`):** explicit, but rewrites about 234 routes (ADR 0064 rejected it); the header stays.
- **One shared event store with a `profile` field in the envelope:** weaker isolation and one writer for all profiles (ADR 0064 rejected it).
- **A shared `hub.duckdb` with a profile column:** one SQL state for every profile makes isolation depend on every query; per-profile files make it a property of the layout.
- **Only the CLI migration:** safer to read, but every upgrade of an existing data directory would fail at start until the owner reads the release notes.
- **Only automatic migration:** no way to preview or to run it on a stopped hub from a script.
- **Splitting the old `hub` log by event type at migration:** rewrites a durable file; moving it whole is a rename.
