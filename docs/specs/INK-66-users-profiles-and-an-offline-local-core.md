---
id: INK-66
title: Users, profiles with their own world and domain, and thin clients for mobile and desktop
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-28
updated: 2026-12-28
tags: [spec/INK-66, area/hub, area/mobile, area/desktop, area/domain]
---
<!-- spec-card -->

# INK-66 — Users, profiles with their own world and domain, and thin clients for mobile and desktop

> **Amended 2026-12-29 ([ADR 0071](../adr/0071-clients-are-thin-and-keep-no-duckdb-only-a-minimal-sqlite-store.md)).** The owner made every
> client, mobile and desktop, a **thin client** of `agentinkd` and its API, with the whole functionality of the web UI (a Wails page, or a
> native UI in Kotlin). A client has **no local core and no DuckDB**; if it keeps anything about connections, profiles or sessions it is the
> bare minimum, in **SQLite**. Consequences in this spec: the offline local core, the device home and the handoff are dropped; Q4, Q5 and
> Q6 are superseded (see Clarify); plan steps 7 and 8 and gate rows G5, G5b, G6 and G7 are dropped. The file name is kept so links hold.
> The tenancy model, layout, scoped API and per-profile runtime (steps 1 to 6) are unchanged and built in INK-69.

## Summary

Today one `agentinkd` instance is one owner with one active world and one set of projects. The owner wants this model:
an **instance** has many **users**; each user has several **profiles** (for example `rome-campaign`); each profile has
**one assigned world and the whole business domain** (projects, missions, specs, inbox, knowledge, orders, expeditions and
campaigns, characters and skills, settings). The apps (desktop and mobile) are **thin clients** of `agentinkd` and its API (amended
2026-12-29; first drafted as an offline local core, dropped by ADR 0071). This spec designs that architecture: the tenancy model, the data
layout and its migration, the API scoping, a per-profile runtime, and the rule that a profile always lives on its hub. Decisions:
[ADR 0064](../adr/0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md) and
[ADR 0065](../adr/0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md); the picture is in
[`users-profiles-and-local-core`](../architecture/users-profiles-and-local-core.md).

## Why

- **Several people and several campaigns on one instance** (a family, a team, a Kubernetes hub) must not see each other's data.
- **A world is a property of a campaign, not of the whole hub.** ADR 0029 made "exactly one world active" a hub setting; the
  Rome campaign and a forest-herbarium profile of the same user need different worlds at once.
- **Thin clients (2026-12-29, replaces the offline-use goal).** A tablet or a phone is a thin client: it needs a reachable hub and holds
  no profile data and no DuckDB. The hub cannot run on a tablet (subprocesses, daemon: INK-64 findings and the 2026-12-28 survey), and
  with this model it does not have to. A client keeps at most a minimal SQLite store (connections, cursors, preferences).
- **One UI** (ADR 0061) needs one API shape, whether the profile lives on a hub or on the device.

## Terminology

| Term | Meaning |
|---|---|
| **Instance** | One data directory with one writer process: a hub or a desktop shell's private hub. This is what [INK-49](INK-49-named-profiles-per-os-user.md) calls a "profile" (named roots, one hub, shares nothing); see *Relation to INK-49*. |
| **User** | A person with credentials on an instance. Owns profiles. Roles: `admin` (manages users) and `member`. |
| **Profile** | A named, isolated workspace of one user: one world plus the full business domain. Id is a ULID; the slug (`rome-campaign`) is unique per user. |
| **World** | A world pack (`forest`, `edo`, `rome`; ADR 0029) assigned to a profile. |
| **Connection** | How a shell reaches an instance (address, credential). Replaces "connection profile" in INK-55/INK-61, to free the word *profile*. |
| **Workspace** | Not a domain level. It stays what it is in the code today: the working files of a project (`workspace_files.go`, `/v1/workspace`). The name is *reserved* for a possible later level, "several workspaces per profile" (owner, 2026-12-28); `Scope` is built so a workspace can be added without changing signatures. |
| **Home** | The one place that may write a profile: always its instance (a hub). A device is never a home (ADR 0071). |

## Relation to INK-49

[INK-49](INK-49-named-profiles-per-os-user.md) (ADR 0043, not built yet) defines a **named profile per OS user**: its own data,
config, state, cache and runtime roots, one hub, one socket, nothing shared, several side by side. That is exactly an
**instance** in this spec, one level *above* the profile defined here. The two stack:

```
OS user ─ instance (INK-49's "profile": roots, one hub, one lock) ─ user ─ profile (INK-66: world + domain)
```

INK-49's "Out of scope: multiple users on one hub" is what INK-66 adds, **inside** an instance. The user-facing word *profile*
is the owner's (`rome-campaign`), so INK-49's concept is renamed to **instance** (Q8): `--instance`, `AGENTINK_INSTANCE`,
`…/agentink/instances/<name>/`, `agentink-cli instance …`, with a `default` instance. INK-49's mechanics (XDG roots, lock,
active choice, preview as a throw-away instance, explicit import) stay as designed.

## What

1. **Tenancy model.** `User` and `Profile` are aggregates of a new context `accounts`; every other context works inside a
   `tenancy.Scope{User, Profile}` taken from the request or the local session (ADR 0064).
2. **Data layout.** `<data>/instance/` (users, tokens, instance settings) and
   `<data>/users/<user>/profiles/<profile>/` holding `projects/<project>/events.jsonl`, the profile's markdown, attachments,
   the disposable `index.duckdb`, `profile.json` (world, slug, schema version). Migration moves today's
   `<data>/projects` to `users/owner/profiles/default` with the currently selected world.
3. **API scoping.** The credential names the user; the profile is chosen by the header `X-AgentInk-Profile` (or the shell's
   connection settings). A request without it goes to the user's default profile, so existing clients keep working. New
   routes: `/v1/users`, `/v1/profiles` (list, create, archive, assign world). `GET/PUT /v1/world` become profile-scoped.
4. **Per-profile runtime.** A registry opens a profile's event log, bus, index and workers on first use and closes idle ones;
   host-level resources (agent runners, quotas, sandboxes) stay shared and are accounted per profile.
5. **Thin clients.** *(Replaces the local core, ADR 0071.)* Every client is a thin client of `agentinkd`: the Wails shell and its web UI,
   the Android and iOS apps (a Wails page, or a native Kotlin UI with the same functionality), and the CLI. No client holds domain
   logic, an event log, an index or a local `/v1` subset, and none links DuckDB. A client keeps at most a minimal SQLite store
   (connection list, channel cursors, preferences, a small bounded cache), rebuilt from the hub apart from the connection list and
   the preferences. The shell routes a connection to an instance; `GET /v1/status` capabilities come from that hub.
6. **A profile lives on its hub.** There is no device home, no profile bundle handoff and no offline profile creation on a device;
   `profile.json` has no `home`. ADR 0058's single writer holds per profile (ADR 0070).
7. **Isolation tests, backup and audit per profile.** A cross-profile access test suite, per-profile backup bundles (INK-52
   reuse) and events tagged with the acting user.

## Constraints

- Wire formats and existing routes stay valid for one release: no profile header means the default profile.
- ADR 0005: the event envelope and ULIDs do not change; scope comes from the directory, not from a new envelope field.
- ADR 0012: DuckDB stays a disposable index; a profile's source of truth is its `events.jsonl` and markdown files.
- ADR 0003 provenance, ADR 0055 (GPUI and Tauri are not touched), ADR 0062 (one core per technology, no Kotlin copy of the logic).
- No client imports the DuckDB index package or a subprocess package (an arch test extends the ADR 0012 rule to `desktop/shell` and the mobile cores); a client store, if any, is SQLite (ADR 0071).
- The hub's DuckDB stays a **disposable index** (ADR 0012), rebuilt from `events.jsonl` and the markdown. The 2026-12-28 experimental choice of DuckDB on mobile is withdrawn (ADR 0071).
- Security: a user can never address another user's profile; tokens never reach JavaScript (ADR 0058); credentials stay per instance.
- Handwriting is data, never an instruction.

## Out of scope

- Sharing one profile between users, organisations and permissions beyond `admin` and `member`.
- Running missions on the device, a local core on a device and offline editing (INK-63 owns a possible outbox later).
- Automatic two-way sync or conflict-free merging of one profile (no second writer exists any more).
- The tablet wrapper itself (INK-62) and the remote listener (INK-59, INK-60), which this spec depends on.

## Clarify

One round, recommended answer first. Unanswered questions are read as the recommended answer.

### Q1. Jak łączymy użytkownika z profilem?
- **A (zalecane):** profil należy do jednego użytkownika (1:N); współdzielenie profilu później, osobną specyfikacją.
- B: profil może mieć wielu członków od razu (role w profilu).
- C: bez użytkowników, same profile.

### Q2. Jak klient wskazuje profil w API?
- **A (zalecane):** nagłówek `X-AgentInk-Profile` ustawiany przez powłokę; brak nagłówka = profil domyślny użytkownika.
- B: prefiks ścieżki `/v1/profiles/{id}/…` (zmienia wszystkie ok. 234 trasy).
- C: osobny token na profil.

### Q3. Czy świat profilu można zmienić po utworzeniu?
- **A (zalecane):** tak, jawnym zdarzeniem `ProfileWorldAssigned`; dane domeny zostają, zmieniają się słownik i motyw.
- B: świat jest niezmienny; zmiana = nowy profil.

### Q4. Skąd bierze się zapis profilu offline i jak wraca na hub? *(zastąpione 2026-12-29: ADR 0071, profil żyje zawsze na hubie)*
- **A (zalecane):** jeden dom na profil (hub albo urządzenie), jawne przekazanie przez eksport i import; brak scalania dwóch pisarzy.
- B: wielu pisarzy i scalanie zdarzeń po ULID (wymaga reguł konfliktów dla każdego typu).
- C: profil offline jest tylko lokalny, bez powrotu na hub.

### Q5. Gdzie żyje lokalny rdzeń? *(zastąpione 2026-12-29: brak lokalnego rdzenia, klienci są cienkimi, ADR 0071)*
- **A (zalecane):** biblioteka Go w procesie aplikacji (Wails mobile lub gomobile), te same pakiety co hub.
- B: reimplementacja w Kotlinie w `mobile/core` (dubluje logikę, łamie ADR 0062).
- C: lokalny demon na Androidzie (nie działa na iOS).

### Q6. Jakiego indeksu używa lokalny rdzeń? *(zastąpione 2026-12-29: klient nie ma DuckDB; jeśli trzyma cokolwiek, to minimum w SQLite, ADR 0071)*
- **A (zalecane):** SQLite (albo projekcje w pamięci) za interfejsem; DuckDB zostaje tylko w hubie i na desktopie.
- B: zbudować DuckDB dla iOS i Androida (Android w DuckDB jest eksperymentalny).
- C: tylko projekcje w pamięci, bez bazy.

### Q7. Nazewnictwo: „profil połączenia” z INK-55/INK-61.
- **A (zalecane):** zmieniamy na „połączenie” (connection); słowo „profil” zostaje dla domeny użytkownika.
- B: zostawiamy oba znaczenia.

### Q9. Jak godzimy „profil” z „workspace”?
- **A (zalecane):** bez nowego poziomu; „workspace” zostaje plikami roboczymi projektu. *(Odpowiedź właściciela: A, z zastrzeżeniem, że w przyszłości profil może mieć kilka workspace'ów.)*
- B: workspace jako grupa projektów w profilu, od razu.
- C: workspace jako synonim profilu w UI.

### Q8. Jak godzimy nazwę „profil” z INK-49?
- **A (zalecane):** pojęcie z INK-49 (nazwane korzenie danych, jeden hub) staje się **instancją**; „profil” oznacza profil użytkownika ze światem i domeną (INK-66). Mechanika INK-49 bez zmian.
- B: zostają dwa znaczenia: „profil” (INK-49) i „workspace” dla profilu z INK-66.
- C: INK-66 zastępuje INK-49 (jedna instancja na katalog danych, bez nazwanych korzeni per użytkownik systemu).

### Answers (owner, in chat, 2026-12-28)

Q1 A, Q2 A, Q3 A, Q4 A, Q5 A, **Q6 B** (DuckDB built for mobile, not the recommended SQLite), Q7 A, Q8 A, Q9 A with the reservation that a
profile may later have several workspaces. Consequences of Q6-B are written into What 5 and 7, the constraints and gate rows G5 and G5b.

## Plan

1. **Contracts and docs first.** JSON schemas `user`, `profile`; events `UserCreated`, `ProfileCreated`, `ProfileWorldAssigned`,
   `ProfileArchived` (instance scope); `capabilities` in `/v1/status`; terminology change in INK-55 and `desktop-shell-and-hub`.
2. **Tenancy platform.** `internal/platform/tenancy` (`Scope`, path resolver, context keys) and `internal/accounts` (users,
   profiles, tokens bound to a user), TDD, with the isolation test suite from the first slice.
3. **Layout and migration.** *(Taken over by [INK-69](INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md), slices H1, M1 to M4; keep one source of truth there.)* New directory layout, one-time migration of `<data>/projects` with a backup first (INK-52), schema
   version in `profile.json`, rollback by restoring the backup.
4. **Scoped API.** *(Taken over by INK-69, slices H4 and H5.)* Header resolution, default profile fallback, `/v1/users`, `/v1/profiles`, profile-scoped `/v1/world` and SSE
   `/v1/events`; the route golden test records the change.
5. **Per-profile runtime.** *(Taken over by INK-69, slices H2a to H3 and H7; ADR 0070.)* Registry with lazy open and idle close; per-profile bus, index and workers; shared runner pool
   accounted per profile; `just race` on the registry.
6. **UI and shell.** Profile switcher and world per profile in `desktop/ui`; the shell's connection becomes (instance, user,
   profile); the shell proxy sets the header and the credential.
7. **Thin clients.** *(Replaces the local core, ADR 0071.)* Nothing to build for a local core and no DuckDB spike. What remains: the arch rule
   that keeps the DuckDB index and subprocess packages out of every client package; the minimal SQLite client store when the first slice
   needs it (connections, channel cursors, preferences; driver chosen with a dependency ADR and an `ACKNOWLEDGMENTS.md` entry); the
   full web UI functionality in the Wails client and the same functionality in a native Kotlin UI, tracked per spec.
8. ~~**Home and handoff.**~~ Dropped (ADR 0071): a profile always lives on its hub.
9. **Docs, diagrams, ADR status, compendium.**

## Gate rows

| Row | Check |
|---|---|
| G1 | A user cannot read, write or subscribe to another user's profile through any route (isolation suite, including path traversal and SSE) |
| G2 | Two profiles of one user hold different worlds at the same time; `/v1/world` and the UI follow the active profile |
| G3 | Migration of a copy of a real data directory keeps every event (count and ULIDs equal) and the default profile opens as before; rollback restores it |
| G4 | An old client with no profile header still works against the default profile (route golden shows only the intended changes) |
| G5 | ~~DuckDB spike on Android and iOS~~ Dropped (ADR 0071): no DuckDB on a client |
| G5b | ~~Local core library for `android/arm64` and `ios/arm64`~~ Dropped (ADR 0071) |
| G6 | ~~Offline local profile on an emulator~~ Dropped (ADR 0071). Replaced by G6b |
| G6b | A client with no reachable hub shows its connection state and writes no domain data; a client package that imports the DuckDB index or a subprocess package fails the arch test |
| G7 | ~~Export, import and handoff between a local core and a hub~~ Dropped (ADR 0071) |
| G8 | `just gate`, `just race`, `just web-test`, `just mobile-check` green |

## Log

- 2026-12-28 — opened at the analyst step with ADR 0064, ADR 0065 and the architecture note (docs only, no code). Grounding:
  the 2026-12-28 survey (hub subprocesses and DuckDB bindings, DuckDB as a disposable index per ADR 0012), ADR 0029 and 0030
  (worlds and campaigns), ADR 0005 (event log), ADR 0058 (single writer). The owner chose the in-process local core as the
  recommended option and described the model: instance, users, profiles with a world and the whole domain.
- 2026-12-28 — compared with INK-49 (named profiles per OS user, ADR 0043, not built): its profile is an *instance* here; added *Relation to INK-49*, Q8 (rename INK-49's concept to "instance", recommended) and a terminology note in INK-49, ADR 0043 and `profiles.md`.
- 2026-12-28 — the owner answered Clarify in chat: Q1–Q5, Q7, Q8 as recommended; Q6 = DuckDB built for mobile (not SQLite); Q9 (workspace) = no new level, name reserved for "several workspaces per profile" later. The no-cgo, no-DuckDB wording of the local core was replaced (spec, ADR 0065, diagrams); a DuckDB spike gate was added (G5).
- 2026-12-28 — the owner marked DuckDB on mobile as **experimental** and pre-approved the fallback: on errors the local core moves to SQLite behind the same index port. Triggers: build failure, crash, start time or binary size over the accepted limit, a needed feature missing. The switch needs only a Log line here and a status note in ADR 0065.
- 2026-12-28 — implementation started on branch `feat/ink-66-tenancy-scope` (worktree `agentink-ink66`). Plan step 2 first part done: `internal/platform/tenancy` (`Scope`, `Dir`, `InstanceDir`, context keys, default scope, isolation test), `25dda19`. Still open: `internal/accounts`, layout migration, scoped API, per-profile runtime.
- 2026-12-28 — plan steps 4 and 5, first parts, on `feat/ink-66-tenancy-scope`: `tenancy.Middleware` (header `X-AgentInk-Profile`, default profile when absent or empty, user never taken from the header, 400 on a bad slug) and the generic `tenancy.Registry[T]` (lazy open, one open per scope, release counting, `CloseIdle`, idempotent `Close`). Race tests pass. Not wired into the hub yet: that waits for the layout migration (step 3) and `internal/accounts`.
- 2026-12-28 — plan steps 3 to 5 (layout and migration, scoped API, per-profile runtime) are taken over by [INK-69](INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md) and ADR 0070 (the owner decided one process with a `HostRuntime` and `ProfileRuntime`s, automatic and CLI migration). Their text above stays as the original intent; INK-69's slices are the plan. Steps 1, 2 and 6 to 9 stay here.
- 2026-12-29 — **amended by ADR 0071** at the owner's direction: every client, mobile and desktop, is a thin client of `agentinkd` and its API with the whole functionality of the web UI (a Wails page, or a native Kotlin UI); clients need no DuckDB and keep at most a minimal SQLite store (connections, cursors, preferences). Dropped: the local core, the device home and handoff, plan steps 7 and 8, gate rows G5, G5b, G6, G7; Q4 to Q6 are superseded. The 2026-12-28 "experimental DuckDB, SQLite fallback" entries above are withdrawn. Added G6b. ADR 0065 is superseded by ADR 0071.
