# Users, profiles and the local core

The tenancy model (instance, users, profiles with a world) and the offline local core. Decisions:
[ADR 0064](../adr/0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md),
[ADR 0065](../adr/0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md); work:
[INK-66](../specs/INK-66-users-profiles-and-an-offline-local-core.md).

## Levels

```
OS user ─ instance (INK-49: named roots, one hub, one lock) ─ user ─ profile (INK-66: world + domain)
```

INK-49's "profile" is called an **instance** here; see the terminology notes in INK-49, ADR 0043 and `profiles.md`.

## Domain model

```mermaid
flowchart TB
  inst["Instance: one data directory, one writer process"]
  u1["User: owner (admin)"]
  u2["User: anna (member)"]
  p1["Profile rome-campaign: world rome"]
  p2["Profile herbarium: world forest"]
  p3["Profile edo-notes: world edo"]
  dom["Business domain of a profile: projects, missions, specs, inbox, knowledge, orders, expeditions, campaigns, characters, skills, settings"]
  inst --> u1
  inst --> u2
  u1 --> p1
  u1 --> p2
  u2 --> p3
  p1 --> dom
```

A profile is the tenancy boundary: everything in "business domain" belongs to one profile and is invisible to every other.

## Data layout

```
<data>/
├── instance/                     users, tokens, instance settings, events.jsonl (accounts)
└── users/<user>/profiles/<profile>/
    ├── profile.json              id (ULID), slug, world, home, schema_version
    ├── projects/<project>/events.jsonl      source of truth (ADR 0005)
    ├── markdown, attachments
    └── index.duckdb              disposable, rebuilt at start (ADR 0012)
```

## Where a profile lives

```mermaid
flowchart LR
  ui["Shared web UI (desktop/ui)"]
  proxy["Shell proxy: connection = instance or local core, user, profile"]
  hub["Hub instance (desktop private hub or server): full domain, DuckDB, missions"]
  local["Local core in the app: portable slices, DuckDB built for mobile, no subprocess"]
  bundle["Profile bundle: export, import, handoff"]
  ui --> proxy
  proxy -->|"credential + X-AgentInk-Profile"| hub
  proxy -->|"in-process /v1 subset"| local
  local -. "handoff" .-> bundle
  bundle -. "handoff" .-> hub
```

## Rules

| Rule | Why |
|---|---|
| A profile has exactly one home; only the home writes | keeps ADR 0058's single writer, per profile |
| Scope is the directory plus a `Scope` value, never a global path | isolation by construction, tested from slice one |
| The local core imports no subprocess package; its index is DuckDB built for Android and iOS (experimental; SQLite is the pre-approved fallback) | it must build for Android and iOS and stay disposable (ADR 0012) |
| `capabilities` in `/v1/status` decide what the UI shows | one UI for hub and device (ADR 0061) |
| No profile header means the user's default profile | old clients keep working |
| "Workspace" means a project's working files, not a level; the name is reserved for "several workspaces per profile" later | the owner's reservation; `Scope` can grow a field |

## Open points (from the spec's Clarify)

The owner answered the Clarify questions in chat on 2026-12-28: all as recommended except the device index (DuckDB built for mobile instead of SQLite).
