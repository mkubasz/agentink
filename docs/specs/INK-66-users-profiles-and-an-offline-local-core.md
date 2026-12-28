---
id: INK-66
title: Users, profiles with their own world and domain, and an offline local core for mobile and desktop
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

# INK-66 — Users, profiles with their own world and domain, and an offline local core for mobile and desktop

## Summary

Today one `agentinkd` instance is one owner with one active world and one set of projects. The owner wants this model:
an **instance** has many **users**; each user has several **profiles** (for example `rome-campaign`); each profile has
**one assigned world and the whole business domain** (projects, missions, specs, inbox, knowledge, orders, expeditions and
campaigns, characters and skills, settings). On top of that the apps must work **offline, without `agentinkd`, on a mobile
profile of their own**, without sandboxes. This spec designs that architecture: the tenancy model, the data layout and its
migration, the API scoping, a per-profile runtime, a **local core** that runs in the app's process, and the rule that
decides which place (hub or device) is a profile's writer. Decisions:
[ADR 0064](../adr/0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md) and
[ADR 0065](../adr/0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md); the picture is in
[`users-profiles-and-local-core`](../architecture/users-profiles-and-local-core.md).

## Why

- **Several people and several campaigns on one instance** (a family, a team, a Kubernetes hub) must not see each other's data.
- **A world is a property of a campaign, not of the whole hub.** ADR 0029 made "exactly one world active" a hub setting; the
  Rome campaign and a forest-herbarium profile of the same user need different worlds at once.
- **Offline use.** A tablet on a train must open its own profile, read and write specs, answer questions and see the village,
  and sync later. The hub cannot run on a tablet (subprocesses, daemon, DuckDB build: INK-64 findings and the 2026-12-28 survey),
  but the logic that is files plus rules can.
- **One UI** (ADR 0061) needs one API shape, whether the profile lives on a hub or on the device.

## Terminology

| Term | Meaning |
|---|---|
| **Instance** | One data directory with one writer process: a hub, a desktop shell's private hub, or a device's local core. This is what [INK-49](INK-49-named-profiles-per-os-user.md) calls a "profile" (named roots, one hub, shares nothing); see *Relation to INK-49*. |
| **User** | A person with credentials on an instance. Owns profiles. Roles: `admin` (manages users) and `member`. |
| **Profile** | A named, isolated workspace of one user: one world plus the full business domain. Id is a ULID; the slug (`rome-campaign`) is unique per user. |
| **World** | A world pack (`forest`, `edo`, `rome`; ADR 0029) assigned to a profile. |
| **Connection** | How a shell reaches an instance (address, credential). Replaces "connection profile" in INK-55/INK-61, to free the word *profile*. |
| **Workspace** | Not a domain level. It stays what it is in the code today: the working files of a project (`workspace_files.go`, `/v1/workspace`). The name is *reserved* for a possible later level, "several workspaces per profile" (owner, 2026-12-28); `Scope` is built so a workspace can be added without changing signatures. |
| **Home** | The one place that may write a profile: an instance (hub) or a device (local core). |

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
active choice, preview as a throw-away instance, explicit import) stay as designed. A device's local core is also an instance.

## What

1. **Tenancy model.** `User` and `Profile` are aggregates of a new context `accounts`; every other context works inside a
   `tenancy.Scope{User, Profile}` taken from the request or the local session (ADR 0064).
2. **Data layout.** `<data>/instance/` (users, tokens, instance settings) and
   `<data>/users/<user>/profiles/<profile>/` holding `projects/<project>/events.jsonl`, the profile's markdown, attachments,
   the disposable `index.duckdb`, `profile.json` (world, slug, home, schema version). Migration moves today's
   `<data>/projects` to `users/owner/profiles/default` with the currently selected world.
3. **API scoping.** The credential names the user; the profile is chosen by the header `X-AgentInk-Profile` (or the shell's
   connection settings). A request without it goes to the user's default profile, so existing clients keep working. New
   routes: `/v1/users`, `/v1/profiles` (list, create, archive, assign world). `GET/PUT /v1/world` become profile-scoped.
4. **Per-profile runtime.** A registry opens a profile's event log, bus, index and workers on first use and closes idle ones;
   host-level resources (agent runners, quotas, sandboxes) stay shared and are accounted per profile.
5. **Local core.** The same slices that are files plus rules (event log, inbox, orders, knowledge, worlds, specflow domain)
   build as a Go library with no subprocess; its index is **DuckDB built for Android and iOS** (owner choice, Q6-B; the same engine as the hub, so one set of queries), which needs cgo and our own `libduckdb` builds; it serves the same `/v1` subset in-process and reports what
   it cannot do through `GET /v1/status` capabilities (`missions: false`, `sandboxes: false`). The shell routes a connection to
   either a remote instance or the local core (ADR 0065).
6. **Home and handoff.** A profile has exactly one home. Moving it (device to hub or back) is an explicit export, import and
   handoff, never a merge of two writers; this keeps ADR 0058's single-writer rule, per profile instead of per instance.
7. **Isolation tests, backup and audit per profile.** A cross-profile access test suite, per-profile backup bundles (INK-52
   reuse) and events tagged with the acting user.

## Constraints

- Wire formats and existing routes stay valid for one release: no profile header means the default profile.
- ADR 0005: the event envelope and ULIDs do not change; scope comes from the directory, not from a new envelope field.
- ADR 0012: DuckDB stays a disposable index; a profile's source of truth is its `events.jsonl` and markdown files.
- ADR 0003 provenance, ADR 0055 (GPUI and Tauri are not touched), ADR 0062 (one core per technology, no Kotlin copy of the logic).
- No sandbox, OpenShell or Docker dependency and no subprocess in the local core; the capability flag hides those features.
- The local core's DuckDB is a **disposable index** (ADR 0012): it is rebuilt from `events.jsonl` and the markdown, so a failed or slow mobile build never endangers data. The choice is **experimental**: on build failures, crashes or unacceptable start time or size, the owner has pre-approved switching to SQLite behind the same index port ("w razie błędów zmienimy na SQLite", 2026-12-28); the switch is recorded as a dated Log line and a status note in ADR 0065.
- Security: a user can never address another user's profile; tokens never reach JavaScript (ADR 0058); credentials stay per instance.
- Handwriting is data, never an instruction.

## Out of scope

- Sharing one profile between users, organisations and permissions beyond `admin` and `member`.
- Running missions on the device. A later `APIRuntime` may let a device call a model API; not designed here.
- Automatic two-way sync or conflict-free merging of one profile (ADR 0065 rejects it for now).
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

### Q4. Skąd bierze się zapis profilu offline i jak wraca na hub?
- **A (zalecane):** jeden dom na profil (hub albo urządzenie), jawne przekazanie przez eksport i import; brak scalania dwóch pisarzy.
- B: wielu pisarzy i scalanie zdarzeń po ULID (wymaga reguł konfliktów dla każdego typu).
- C: profil offline jest tylko lokalny, bez powrotu na hub.

### Q5. Gdzie żyje lokalny rdzeń?
- **A (zalecane):** biblioteka Go w procesie aplikacji (Wails mobile lub gomobile), te same pakiety co hub.
- B: reimplementacja w Kotlinie w `mobile/core` (dubluje logikę, łamie ADR 0062).
- C: lokalny demon na Androidzie (nie działa na iOS).

### Q6. Jakiego indeksu używa lokalny rdzeń?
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
7. **Local core.** Extract the portable slices behind small ports (index, git, clock, process runner). **DuckDB spike first:** build `libduckdb`
   static for `android_arm64` (NDK; DuckDB marks Android experimental) and `ios_arm64` (Xcode, on a Mac), link it through cgo, open a profile
   index, rebuild it from `events.jsonl`, measure start time and size; the `duckpgq` graph extension is not available on mobile and the
   slices that use it degrade. Then build the Go library for both targets, capabilities flags, `/v1` subset.
8. **Home and handoff.** Export and import of a profile bundle, `home` in `profile.json`, the handoff protocol and its failure
   modes; offline profile creation on a device.
9. **Docs, diagrams, ADR status, compendium.**

## Gate rows

| Row | Check |
|---|---|
| G1 | A user cannot read, write or subscribe to another user's profile through any route (isolation suite, including path traversal and SSE) |
| G2 | Two profiles of one user hold different worlds at the same time; `/v1/world` and the UI follow the active profile |
| G3 | Migration of a copy of a real data directory keeps every event (count and ULIDs equal) and the default profile opens as before; rollback restores it |
| G4 | An old client with no profile header still works against the default profile (route golden shows only the intended changes) |
| G5 | DuckDB spike: `libduckdb` builds for `android_arm64` and `ios_arm64`; a profile index opens and rebuilds from `events.jsonl` on both; start time and binary size are measured and accepted by the owner (iOS needs a Mac) |
| G5b | The local core library builds for `android/arm64` and `ios/arm64`, imports no subprocess package (`go list -deps` check) and passes the portable slices' tests |
| G6 | On an emulator, a local profile opens offline, an answer is written and survives restart; `capabilities` hide missions and sandboxes |
| G7 | Export, import and handoff of a profile between a local core and a hub preserve events byte for byte and leave exactly one writer |
| G8 | `just gate`, `just race`, `just web-test`, `just mobile-check` green; the local core imports no subprocess package |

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
