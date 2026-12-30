# Users, profiles and thin clients

> **Amended 2026-12-29 ([ADR 0071](../adr/0071-clients-are-thin-and-keep-no-duckdb-only-a-minimal-sqlite-store.md)).** Clients are thin: no local core, no DuckDB on a client, no device home or handoff. A client keeps at most a minimal SQLite store. The file name is kept so links hold. The diagram `profile-home-hub-or-local-core` still shows the withdrawn local core and awaits regeneration.

The tenancy model (instance, users, profiles with a world) and the thin clients that use it. Decisions:
[ADR 0064](../adr/0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md),
[ADR 0071](../adr/0071-clients-are-thin-and-keep-no-duckdb-only-a-minimal-sqlite-store.md) (supersedes ADR 0065); work:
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
    ├── profile.json              id (ULID), slug, world, schema_version
    ├── projects/<project>/events.jsonl      source of truth (ADR 0005)
    ├── markdown, attachments
    └── index.duckdb              disposable, rebuilt at start (ADR 0012)
```

## Where a profile lives and what a client is

```mermaid
flowchart LR
  ui["Client UI: the shared web UI in Wails, or a native Kotlin UI, with the whole web functionality"]
  proxy["Client proxy and channel: connection = instance, user, profile"]
  hub["Hub instance (desktop private hub or server): full domain, DuckDB, missions"]
  store["Client SQLite store (minimum): connections, cursors, preferences"]
  ui --> proxy
  proxy -->|"credential + X-AgentInk-Profile, /v1 and the session channel"| hub
  proxy -.-> store
```

## Rules

| Rule | Why |
|---|---|
| A profile lives on its hub, the only writer | keeps ADR 0058's single writer, per profile; no device home, no handoff |
| Scope is the directory plus a `Scope` value, never a global path | isolation by construction, tested from slice one |
| No client imports the DuckDB index or a subprocess package; a client store, if any, is a minimal SQLite file | clients are thin (ADR 0071); DuckDB stays the hub's disposable index (ADR 0012) |
| `capabilities` in `/v1/status` come from the hub and decide what the UI shows | one UI functionality for every client (ADR 0061, ADR 0071) |
| No profile header means the user's default profile | old clients keep working |
| "Workspace" means a project's working files, not a level; the name is reserved for "several workspaces per profile" later | the owner's reservation; `Scope` can grow a field |

## Request scope and the runtime registry

Both live in `internal/platform/tenancy` (INK-66 plan steps 4 and 5, first parts):

- `tenancy.Middleware` puts a `Scope` in the request context. The user is the one an earlier authenticator
  stored there (the credential names the user), else the default user. The header `X-AgentInk-Profile` only picks a
  profile **of that user**; it can never reach another user. No header (or an empty one) means the default profile, so old
  clients keep working. A name that is not a slug is answered with 400 and never reaches the handler.
- `tenancy.Registry[T]` opens a profile's runtime (event log, bus, index, workers) on first use through an `Opener`,
  shares it between concurrent callers (one open per scope), and closes idle ones with `CloseIdle(maxIdle)`. `Acquire`
  returns a release function; a runtime that is acquired and not released is never closed as idle. A failed open is not
  cached. The open does not inherit the cancellation of the request that triggered it. `Close` is idempotent and joins
  the close errors; after it `Acquire` returns `ErrRegistryClosed`.
- Not wired yet: nothing in the hub reads the scope until the layout migration moves the stores under
  `users/<user>/profiles/<profile>`. Wiring the middleware before that would change no behaviour. INK-69 takes over this work
  (see "Host runtime and profile runtimes" below).

## Host runtime and profile runtimes (INK-69, [ADR 0070](../adr/0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md))

Diagram: `hostruntime-and-profileruntimes`. One hub process; today's `App` is split in two.

| Runtime | Holds | Lifetime |
|---|---|---|
| `HostRuntime` | agent runners (`rex` runtime, `agentRefs`), sandboxes, quotas, listeners and route tables, device registry and tokens, instance settings, credential vaults (`scoutVault`, `stewardVault`), the remote-host registry, the session hub, the instance event store (`hub` project: devices, hosts) and its small bus | the process |
| `ProfileRuntime` | event store, bus, `index.duckdb`, projections, workers, activity log, SSE broker, inbox, missions, specs, knowledge, orders, scout expeditions, the workflow library (Q12 = B), the session activation and its feed | opened on first use per `tenancy.Scope`, closed after the idle TTL (`CloseIdle` on a ticker owned by a lifecycle unit) |

```
request --Bearer--> credential names user --X-AgentInk-Profile--> tenancy.Middleware --> Scope --> Registry.Acquire --> ProfileRuntime --> handler
```

Status (2026-12-28, INK-69 H2a and H2b): `internal/app` has `HostRuntime` (`host.go`) and `ProfileRuntime` (`profile.go`); `App` embeds both and the default
profile is opened through `tenancy.Registry` and held for the life of the hub. Only the default scope opens, and the on-disk layout is unchanged. Devices, hosts and
their modules are still built on the profile bus until the instance store (H2c).

Status (2026-12-29, INK-69 H2c): the instance has its own event log, `instance/projects/hub/events.jsonl` (`eventlog.Store` opened by `HostRuntime.openInstance`), and a small bus, `hostBus`.
Device and machine events (`DeviceAdded`, `DeviceRevoked`, the `Host*` events) are published on it; the `ink` devices projection, the `hosts` module and the relay-branch reaction
subscribe to it, so `devices`, `hosts` and `hostsModule` no longer depend on any profile's bus. The pages projection, ingest and the publish-page reaction stay on the profile bus
(`inkmodule.Deps.DeviceBus` and `RegisterDeviceProjection` / `RegisterPageProjection` are the split). A restart replays the instance log before the profile log. World selection is a profile
event: `WorldSelected` is published on the profile's bus and stays in the profile's log (the spec's `ProfileWorldAssigned` is this event's meaning, not a second type: a rename would change the
event contract for no behaviour; Clarify Q24). Panel streams still show instance events: `hostBus` also feeds the default profile's SSE broker until profiles have streams of their own (H4).

Size note (2026-12-28): `internal/app` stays under the 3000-line package ceiling without an exception. The knowledge auto-enrichment worker and the Steward completer, which read nothing
from `App`, moved to `internal/app/knowledgebridge` (`AutoWorker`, `StewardCompleter`); the composition root builds them and orders reuses the completer. The runtime types stay in
`internal/app` because every `App` method reaches them. No diagram changes: both pieces were already boxes inside the composition root.

Design (2026-12-29, INK-69 H3, before the code):

- **Layout is wired.** `app.New` builds one `layout.Instance` (`HostRuntime`) and one `layout.Profile` per `ProfileRuntime`; every store of the instance or of a profile gets its path from them. A lint-style test
  (`TestNoHandJoinedDataDir`) parses the non-test files of `internal/app` and fails for any `filepath.Join` whose first argument names `DataDir`, except a small explicit allow-list of host-level runtime
  directories (`render/`, the typst cache). The hub never reads the old layout: `app.New` refuses a data directory that has `projects/` and no `instance/layout.json` (naming `agentink-cli instance migrate`),
  and writes `instance/layout.json` (version 2) and the default profile's `profile.json` on a fresh directory.
- **The opener is the real one.** `profileOpener` resolves the scope with `layout.NewProfile`. The default profile is created on first use; any other profile must already exist on disk (`profile.json`), else
  `ErrProfileNotFound`, and no directory is ever created by an open (Q9 = A). A profile that exists but whose modules this build cannot compose yet answers `errProfileNotComposed`: composing a second profile is
  slice H5, together with `POST /v1/profiles` and the isolation suite, so until then only the default scope can be reached.
- **Idle close.** `tenancy.Registry` gets `SetBusy(func(T) bool)` and a closing tombstone: while `CloseIdle` closes a runtime, an `Acquire` for the same scope waits for the close to finish and then opens a fresh one
  (two DuckDB handles on one file would fail). A runtime is busy when it has a use (a request, an SSE stream, a channel socket: every profile route holds one for its whole duration in H4) or a mission that is
  active or in flight. `agentinkd` runs the sweeper as a managed `lifecycleUnit` (`profile-idle`): a ticker, `AGENTINK_PROFILE_IDLE` (default 15 minutes, Q6 = A; `0` or `off` turns it off), joined into the one
  bounded shutdown. The hub holds the default profile's use for its whole life, so today the sweeper closes nothing in a running hub; the machinery is proven with a stand-in runtime and a real `ProfileRuntime` in tests.
- **DuckDB budget.** `duckindex.OpenWith` applies `SET memory_limit` and `SET threads` after the file opens; `AGENTINK_DUCKDB_MEMORY_LIMIT` (default `512MB`, validated as a number and a unit so it can be put in a statement)
  and `AGENTINK_DUCKDB_THREADS` (default 2) feed it.
- **Close order.** Workers and modules stop first (they reach host parts), then the profile (index, then store), then the instance log, which every profile's writers may still use until they stop.

Status (H4 built, 2026-12-29). Design as built:

- **Every route has a class.** `internal/app/scopegate` holds the table `route -> class` (it lives outside `internal/app` to keep that package under its size ceiling, Q19): `public` (liveness and readiness: no
  scope, no runtime), `host` (process-level, no profile data: the folder picker, village styles, prompt transform, the DuckPGQ installer), `instance` (the device and machine registries, the credential
  vaults of Steward and Scout: shared by every profile, no runtime) and `profile` (everything that reads or writes a profile's world, including `/v1/events` and the session channel `GET /v1/session`).
  `TestRoutesScope_Golden` reads every pattern registered in the hub's source (the same scan as the route golden) and fails for a route with no class and for a class without a route, so a new
  route cannot ship unclassified; `testdata/routes_scope.golden` lists them.
- **The gate.** `scopegate.Gate(match, acquire, next)` wraps the four handlers of the hub (socket, loopback web, shell socket, remote). `tenancy.Middleware` puts the `Scope` in the context (a bad
  `X-AgentInk-Profile` is `400`); the gate asks the mux which pattern the request matches, looks up its class, and for a `profile` route acquires the scope's `ProfileRuntime` from the registry and
  holds it until the handler returns, so a request, an SSE stream and a channel socket each keep the runtime out of `CloseIdle`. A profile that does not exist is `404` with no directory created
  (Q9 = A). A request with no header is the default profile, so existing clients are unchanged.
- **What takes its store from the request's runtime.** The gate puts the runtime in the context (`profileFrom(ctx)`): `GET /v1/events` serves the request's runtime's own `SSEBroker`, and `/v1/status` counts
  the request's profile. Module routes are still bound at construction to the default profile's module instances, because only that profile is composed; H5 builds the second composition and moves their
  registration into a mux per runtime, behind the same gate and class table. This is stated, not hidden: until H5 no request can name another profile that exists.

Design (2026-12-29, INK-69 H5, before the code; [ADR 0072](../adr/0072-a-profile-is-composed-by-its-own-app-shell-and-served-by-a-mux-per-runtime.md)):

- **Accounts.** `internal/accounts` is the only writer of `users/<user>/profiles/<profile>/profile.json`. `Create(user, slug, name, world)` validates the slug (the `tenancy` rule: no separator, no dot, so a name cannot traverse), refuses a
  duplicate (`ErrExists`, `409`), refuses an unknown world, and writes the record (ULID id, `home: instance`, `schema_version`) atomically; a directory without `profile.json` is not a profile, so a crash in the middle leaves nothing to clean.
  `List(user)` reads the user's profile directories; `Archive(user, slug)` sets `archived_at` in `profile.json` (an archived profile opens as not found; the default profile cannot be archived). A user is the directory `users/<user>/`;
  H5 has no user records and no user routes (INK-66 owns roles). `GET /v1/profiles` lists the profiles of the request's user, `POST /v1/profiles` creates one for that user; the body can never name another user (the user comes from the scope).
  Both are `instance` routes: they use no profile runtime.
- **The composer.** Opening a second profile builds a second `App` shell: `&App{HostRuntime: host, ProfileRuntime: p}` with the same composition code the default profile runs (modules, projections, workers, activity, knowledge, orders, replay, workflow
  directory), minus what is the instance's: the WebDAV share, the machine registry, the machines' link and the relay branches stay with the default profile. Every service that attaches to a profile's registry and missions (`workspace`, `installer`, `resume`)
  moved from `HostRuntime` to `ProfileRuntime`: it was documented as stateless, but `Attach` gives it the profile's stores, so sharing it would leak between profiles. `agentRefs` stays shared: its keys are mission ULIDs, unique across profiles,
  and a profile resolves a mission only through its own store first.
- **A mux per runtime.** Each composed profile registers the module routes on its own `mux` and `webMux`. The host muxes keep the full route set; the scope gate still classifies by the host mux's pattern, and for a `profile` route whose runtime is not the
  default's the request is served by that runtime's mux, so a handler can only ever reach its own profile's module instances. A test walks the `profile` class of `routes_scope.golden` and requires every pattern in the runtime's mux.
- **Teardown.** A composed profile closes itself: stop streams, workers (agents module), the watcher, modules, then index and store, so an idle close releases everything and a reopen starts from the logs.
- **Instance events and SSE.** The panel stream of the default profile still carries the instance's device and machine events (as it did when they shared the log). A composed profile's stream never does: its broker is fed by its own bus only.
  Other profiles do not see devices or machines come and go; a profile-aware instance stream is a later item (Clarify Q26).
- **World per profile.** The profile's world is in `profile.json` (set at creation) and seeds the worlds module until the first `WorldSelected` event of that profile (Q24 = A: the event name stays).
- **Limits, stated.** A composed profile has no machine link (missions on registered machines), no WebDAV share, no sync-folder watcher and no Obsidian backup: those serve the default profile (Q10, `share` row of the INK-69 table).

Status (H5 built, 2026-12-29): as designed above. `internal/accounts` and `GET/POST /v1/profiles` exist; a second profile opens through the registry with its own modules, mux, SSE broker, event store, index and workflow directory;
the H4 limit is gone. Tests: the isolation suite (`profiles_isolation_test.go`, gate G9) and the composer tests (`compose_test.go`). `internal/app` stays under its ceiling by moving the decision analytics routes (`decisionsapi`), the Orders completer
(`knowledgebridge`), the spec-flow question adapter (`specbridge`), the hook-file helpers (`hookfiles`) and the layout check (`layout.Ensure`) out.

Design (2026-12-29, INK-69 H7): the session hub's front door stays host-level (`HostRuntime.SessionHub`, built from the host, never from a profile's shell); each profile contributes its feed and its inbox through the registry. Details in
[`client-server-transport.md`](client-server-transport.md) ("Per profile"): `Hold` per scope, a feed table filled at open and cleared at close, one doorbell reaction per profile bus, `Hub.CloseIdle` before the profile sweep, and the
rule that a profile with an open channel socket is never idle-closed.

Rules: a profile that does not exist is `404` (only `POST /v1/profiles` creates one); a runtime with an open request, SSE stream, channel socket or running mission is not idle; the header never reaches
another user; `client` tokens are bound to user and profile in rollout step (d); every route is classified host, profile, instance or public in the `routes_scope` golden.
The field-by-field table (with the ambiguous ones, such as `inkmodule`, `hostLink`, `share`, `agentRefs`) is in INK-69.

Rollout: (a) layout with the default profile only; (b) scope per request; (c) second profile and isolation suite; (d) tokens bound to user and profile; (e) a feed and channel per profile.

### Migration of the old layout

Detection by `instance/layout.json`. Automatic at hub start by default (`AGENTINK_AUTO_MIGRATE`, `off` makes the hub refuse the old layout) and `agentink-cli instance migrate [--dry-run] [--rollback]`.

| Step | Rule |
|---|---|
| Lock | `filelock.Try` on `instance/migrate.lock`; a second hub or CLI exits at once |
| Backup | the whole data directory, index and caches included (owner's choice, INK-69 Q7 = B); ADR 0050 set format if INK-52 exists, else a minimal local writer |
| Journal | `instance/migration.json`: planned, backup done, each item moved, profile written, done |
| Moves | `projects/` and profile files to `users/owner/profiles/default`; host files and the `hub` project log to `instance/`; renames within one filesystem, no copy fallback |
| Finish | `profile.json` (with `schema_version`), then `instance/layout.json` last |
| Repeat | each step is safe to repeat; a conflict stops; recovery resumes forward; rollback restores the backup, only on explicit command |

#### Executor, CLI and hub hook (INK-69 slices M2 to M4)

`migrate.Run` and `migrate.Rollback` execute the table above; `migrate.Preview` backs `--dry-run`.

| Piece | Where | Rule |
|---|---|---|
| Lock | `migrate.Lock` | `instance/migrate.lock`, `filelock.Try`, `ErrBusy` at once; the CLI also takes `inkd.lock`, so a live hub blocks it |
| Journal | `instance/migration.json` | state (`planned`, `backup_done`, `profile_written`, `done`), moved items, profile ULID, derived world, backup name, location and SHA-256; the disk, not the journal, decides what is left to move |
| Backup | `WriteBackup`, `Target`, `DirTarget` | whole data directory, gzip tar, `<data>.backup/<stamp>/premigration.tar.gz` by default or `--backup-dir` / `AGENTINK_MIGRATE_BACKUP_DIR` (parent of the stamp directory); never inside the data directory; checksum verified by reading it back; free space checked at the target (unknown counts as no) |
| Resume | `Run` | re-plans from the disk under the lock; crash tests stop after every durable step and compare with an uninterrupted run |
| Rollback | `Rollback`, `--rollback` | verifies the checksum, removes the archive's top-level paths plus `users/` and `instance/`, unpacks; after `done` it needs `--force` (it drops what was written since) |
| CLI | `agentink-cli instance migrate [--dry-run] [--rollback [--force]] [--backup-dir D]` | offline; `--dry-run` writes nothing; a conflict exits 1 with the reason |
| Hub hook | `cmd/agentinkd` `migrateLayout` | before `app.New`, under the data lock; `AGENTINK_MIGRATE_ON_START` (**default on since H4**); `AGENTINK_AUTO_MIGRATE=off` refuses and names the command |
| Readers | `agentink-cli spec sync --preset` | follows `instance/layout.json` to the default profile's `workflows/` until the layout resolver (H1) replaces the seam |

#### Path inventory and the planner (INK-69 slice M1)

`internal/platform/migrate` classifies every path the hub writes under `DataDir` (`Inventory()`), detects the layout and plans the moves without touching the disk
(`Scan` reads, `Build` is pure, `PlanFor` joins them; `--dry-run` will print a `Plan`).

| Class | Paths | Destination |
|---|---|---|
| profile | `projects/<slug>`, `decision-graph.jsonl`, `business-reports.jsonl`, `orders.json`, `scouts/`, `missions/`, `attachments/`, `activity/`, `workflows/` | `users/<user>/profiles/<profile>/<path>` |
| instance | `projects/hub` (whole, Q8 = A), `scout-equipment.json`, `steward.json`, `hosts/`, `hooks/`, `dav/`, `profiles.json`, `skills.json` | `instance/<path>` |
| disposable | `hub.duckdb` (+ `.wal`), `render/` | left in place; the profile builds its own `index.duckdb` |
| runtime | `inkd.lock`, `agentink.sock` | left in place |
| foreign | `host/` (remote-host daemon state) | never moved |
| unknown | anything else | left in place, warned, backed up with the whole directory |

Layouts: **old** (`projects/` present, `instance/layout.json` absent or version 1), **new** (version 2, no `projects/`), **fresh** (neither). Stops with a clear error:
version 2 with `projects/` present (mixed), a version above 2, a source and destination that both exist, a move across filesystems, `projects/` as a symbolic link.
Item states follow the rule of section D: `pending`, `done` (rerun skips it), `conflict`. Links are never followed. The plan carries the size of the whole data directory and
the free space, so `--dry-run` can say whether the backup of Q7 = B fits. `DeriveWorld` takes the default profile's world from the last `WorldSelected` event of the old
`hub` log with the rule `worlds.Selection` uses, else the configured default (Q13). The package imports no context: the caller passes the event type and the normalizer.
Open points: Q16 to Q18 in INK-69 (`hosts/`, `host/`, `workflows/` move or copy).

#### The path resolver (INK-69 slice H1)

`internal/platform/layout` is the only place that spells a path under the data directory. `layout.NewInstance(dataDir)` returns the instance paths (`instance/layout.json`, `migration.json`,
`migrate.lock`, `hosts/`, `hooks/`, `dav/`, `scout-equipment.json`, `steward.json`, `profiles.json`, `skills.json`, `tunnels/` (INK-75, one file per tunnel the owner defines), `projects/hub`); `layout.NewProfile(dataDir, scope)` validates the scope and
returns the profile paths (`profile.json`, `projects/<slug>`, `decision-graph.jsonl`, `business-reports.jsonl`, `orders.json`, `scouts/`, `missions/`, `attachments/`, `activity/`, `workflows/`,
`session/events.jsonl`, `index.duckdb`). Project names must be slugs, so no argument can leave its directory. `layout.ReadFile` and `WriteFile` model `instance/layout.json`
(`{"version":2}`; absent means version 1, the old layout; a higher version is `ErrNewer`; the write is atomic). `layout.BackupDir` places the whole-directory backup beside the data directory.
A test asserts that every destination in `migrate.Inventory()` is produced by the resolver, so the two cannot drift.

How it is wired (H3, built 2026-12-29): `app.New` builds one `layout.Instance` and, per `ProfileRuntime`, one `layout.Profile`, and passes the paths to the stores in place of
`filepath.Join(cfg.DataDir, ...)` (`knowledge.go`, `orders.go`, `workspace.go`, the activity log, `hosts.go`, `hooks.go`, `openAuxiliaryVaults`, the workflow directory). The CLI's `spec sync` takes
`Profile.Workflows()` for its `--profile`. The hub reads only the new layout: `app.New` refuses the old one (`ErrOldLayout`). `TestNoHandJoinedDataDir` keeps the call sites on the resolver.

## Open points (from the spec's Clarify)

The owner answered the Clarify questions in chat on 2026-12-28: all as recommended except the device index (DuckDB built for mobile instead of SQLite). **Withdrawn 2026-12-29:** clients are thin and have no DuckDB (ADR 0071).
