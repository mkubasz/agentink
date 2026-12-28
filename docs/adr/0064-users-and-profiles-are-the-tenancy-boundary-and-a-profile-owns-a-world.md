---
status: proposed
date: 2026-12-28
---

# 0064 — Users and profiles are the tenancy boundary, and a profile owns a world

- **Spec:** [INK-66](../specs/INK-66-users-profiles-and-an-offline-local-core.md) · **Amends:** [ADR 0043](0043-named-profiles-per-os-user.md) (terminology only), [ADR 0029](0029-world-packs-and-core-capabilities.md) (decision 6: the active world is per profile, not per hub) · **Builds on:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0005](0005-event-log-format-and-identifiers.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md), [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md)

## Context
An instance is a single owner today: one `<data>/projects` tree, one active world (`WorldSelected` on the pseudo project `hub`),
device tokens without a person behind them. The owner wants many users per instance and, for each user, several profiles such as
`rome-campaign`, each with its own world and the whole business domain. A Kubernetes hub or a shared family machine needs isolation;
a person who plays Rome and keeps a forest herbarium needs two worlds at once.

## Decision
1. **A user is a person with credentials on an instance; a profile belongs to exactly one user.** Roles are `admin` and `member`.
   The profile is the **tenancy boundary**: everything the business domain stores belongs to one profile and is invisible to every other.
2. **A profile is `{id (ULID), slug (unique per user), world, home, schema_version}`.** The world is one of the packs of ADR 0029 and
   can be reassigned by the event `ProfileWorldAssigned`; domain data stays, vocabulary and theme change.
3. **Scope is the directory.** `<data>/instance/` holds users, tokens and instance settings;
   `<data>/users/<user>/profiles/<profile>/` holds `profile.json`, `projects/<project>/events.jsonl`, markdown, attachments and the
   disposable `index.duckdb`. The event envelope (ADR 0005) does not change. A new platform package `tenancy` carries
   `Scope{User, Profile}` in the context; stores are built from a scope, never from a global path.
4. **A new context `accounts`** owns users, profiles and tokens (instance-scope events `UserCreated`, `ProfileCreated`,
   `ProfileWorldAssigned`, `ProfileArchived`, in `<data>/instance/events.jsonl`). Other contexts import `tenancy` only.
5. **API scoping:** the credential identifies the user; the profile comes from `X-AgentInk-Profile`; a missing header selects the
   user's default profile, so existing routes and clients keep working. `GET/PUT /v1/world` and `/v1/events` are profile-scoped.
   Routes `/v1/users` and `/v1/profiles` manage accounts (`admin` for users).
6. **A per-profile runtime registry** opens a profile's log, bus, index and workers on first use and closes idle ones. Host
   resources (agent runners, sandboxes, quotas) are shared and accounted per profile.
7. **Migration** moves `<data>/projects` into `users/owner/profiles/default` with the world selected today (default `rome`),
   after a backup (INK-52), keeping every event untouched; restore of the backup is the rollback.
8. **An instance is what INK-49 and ADR 0043 call a profile** (named roots per OS user, one hub, one lock); it sits one level above users and profiles. Their mechanics stay; the word changes to `instance` when INK-49 is built.
9. **Workspace is not a level.** It stays the working files of a project (`workspace_files.go`, `/v1/workspace`). The name is reserved for a possible later level "several workspaces per profile" (owner, 2026-12-28); `tenancy.Scope` is a struct so a `Workspace` field can be added later, and `profiles/<profile>/` can then double as the default workspace root, without breaking paths or signatures.
10. **Terminology:** the shell's endpoint-and-credential setting is a **connection**; "profile" is reserved for the domain.

## Consequences
- Isolation is a property of the layout and of the scope type, and is tested by a cross-profile suite from the first slice.
- Per-profile `index.duckdb` files multiply open databases; the registry bounds them with idle close.
- Every slice needs a scope instead of a global path: one mechanical change per context, done behind the default profile.
- The hub-wide `WorldSelected` event on pseudo project `hub` is replaced by `ProfileWorldAssigned`; old selections migrate.
- A backup becomes per profile (a bundle) as well as per instance.
- Existing clients work for one release without the header; after that the header is required for non-default profiles.

## Alternatives considered
- **A profile path prefix on every route** (`/v1/profiles/{id}/…`): explicit, but it rewrites about 234 routes and every caller at once.
- **One token per profile:** moves scoping into credential management and makes a profile switcher in the UI awkward.
- **A `profile` field in the event envelope with one shared log:** weaker isolation, one writer for all profiles, harder per-profile export and handoff.
- **Separate processes per user:** strong isolation, but heavy on a desktop and impossible on a device.
- **Profiles shared by several users now:** needs permissions inside a profile; deferred until a second owner asks for it.
