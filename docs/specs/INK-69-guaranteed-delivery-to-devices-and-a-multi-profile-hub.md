---
id: INK-69
title: Guaranteed delivery of domain events to devices, and one hub process for many profiles
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-28
updated: 2026-12-28
tags: [spec/INK-69, area/hub, area/transport, area/tenancy]
---
<!-- spec-card -->

# INK-69 — Guaranteed delivery of domain events to devices, and one hub process for many profiles

## Summary

INK-68 shipped the WebSocket session channel and a first domain bridge (a confirmed inbox answer becomes `answer_recorded` on
the channel). The owner named two limits of what was built and decided how to lift them (chat, 2026-12-28):

1. **Delivery is at most once.** The bridge is a `bus.React` reaction with a bounded queue (256) and one worker. A crash, a
   full queue or an already closed hub loses the event, and the device only learns about it by refetching.
   Decision: go back to the **actor model**. The profile's activation is the single consumer of the domain event stream and keeps a
   **durable cursor**; the bus becomes a doorbell. The chain becomes at-least-once into the channel log, effectively exactly-once in
   it (idempotent writes), at-least-once to devices. Decision record: [ADR 0069](../adr/0069-guaranteed-delivery-by-a-durable-consumer-cursor-in-the-profile-activation.md).
2. **The hub serves one profile.** `App` owns one event store, one `hub.duckdb`, one bus and one set of workers, so the default
   profile is the only one that has a bridge, and a second profile (INK-66) cannot exist. Decision: **one process**, with a
   `HostRuntime` (shared) and a `ProfileRuntime` per `tenancy.Scope`, opened lazily through `tenancy.Registry` and closed when idle;
   migration of the old layout runs automatically at start and by CLI. Decision record:
   [ADR 0070](../adr/0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md).

The spec also fixes the scope of the channel feed: a general mechanism with an explicit allow-list per token kind. It takes over
the unbuilt steps 3 to 5 of [INK-66](INK-66-users-profiles-and-an-offline-local-core.md) (layout and migration, scoped API,
per-profile runtime) and the open work of [INK-68](INK-68-client-server-transport-and-virtual-actors-with-proto-actor.md)
(Clarify Q4 C, the idle sweeper, per-profile tokens). The pictures: `domain-event-delivery-chain` and `hostruntime-and-profileruntimes`
in [`diagrams/`](../architecture/diagrams/README.md); the notes: [`client-server-transport`](../architecture/client-server-transport.md)
and [`users-profiles-and-local-core`](../architecture/users-profiles-and-local-core.md).

## Why

- **A lost event is a silent bug.** A tablet that shows an unanswered question the owner already answered on the PC invites a second,
  conflicting answer. Today the only repair is a refetch the device does not know it needs.
- **The pieces for a better design already exist**: the domain logs are append-only and ULID-keyed (ADR 0005), the activation owns
  an ordered mailbox and a durable log (INK-68), the channel log is idempotent to extend, a device resumes from its own cursor. What is
  missing is a durable cursor on the *producer* side.
- **A second profile is impossible while `App` is one profile.** Everything INK-66 designed (users, profiles, bound tokens, per-profile
  channel) waits for this split; doing it once, in steps, with the delivery fix riding on it, is cheaper than twice.

## What

### A. Guaranteed delivery

1. **The profile activation is the single consumer** of the domain event stream of its profile. It keeps a durable cursor and reads
   the projects' `events.jsonl` after it, on every open (start, first device, wake) and on every wake. The bus only rings a doorbell.
2. **Cursor**: per project, the id of the last consumed domain event, stored next to the channel log
   (`<profile>/session/cursor.json`, written atomically, versioned). It is an **anchor, not a threshold**: catch-up finds the anchor
   line and reads what follows it in file order; it never compares ULIDs, so an out-of-order id cannot be skipped.
3. **Idempotent channel writes.** Every allowed channel event has a key derived from its data (`answer_recorded`: question id + revision;
   `question_asked`: question id + revision). The activation refuses a second event with a key it already holds. A crash between the channel
   append and the cursor save therefore re-derives the same event and drops it; nothing is duplicated and nothing is lost.
4. **Ordering across projects**: per-project cursors, projects visited in slug order, file order inside a project. There is no
   cross-project order; an allowed type must be meaningful without one (it is keyed by question, which lives in one project).
5. **A full queue never drops.** The doorbell is a capacity-one coalescing signal; the mailbox may refuse (`ErrMailboxFull`), then the
   pump retries with backoff and does not advance the cursor. The log is the queue.
6. **Not an outbox** (ADR 0053 and 0054): the outbox records an *attempt* before an effect that is not idempotent and cannot be observed
   (an agent was told, a file was delivered), and needs the recovery rule of ADR 0054. Appending to the channel log is idempotent by key and
   observable by reading the log, and the project log already is the durable intent. An outbox would copy every domain event into
   `outbox.*` events in the project logs, which INK-68 Q4 forbids for channel concerns.
7. **Startup cost, truncation, shutdown**: see ADR 0069. In short: catch-up costs one pass over each project log after the anchor
   (an optional byte-offset hint, validated against the anchor, makes a wake a tail read); a missing anchor (log restored, rotated,
   truncated) causes a rescan from the start of that project, which is safe because writes are idempotent; shutdown stops the pump, saves
   a last checkpoint and drains nothing.

### B. The feed: a general mechanism with an allow-list

A pure function maps a domain event envelope to a channel event for a **token kind**: `Project(kind, envelope) (name, data, key, ok)`.
Deny by default: an event type that has no row is never sent. The mapped data holds **ids and revisions only, never words or bodies**
(brief section 7: handwriting and answers are data, and a replay must not carry them). The first rows:

| Domain event (inbox) | Channel event | Data | `client` token | Key |
|---|---|---|---|---|
| `QuestionAsked` | `question_asked` | `question_id`, `question_rev`, `seq` | yes | question id + revision |
| `AnswerConfirmed` | `answer_recorded` | `question_id`, `question_rev`, `seq` | yes | question id + revision |
| every other type (missions, spec flow, knowledge, orders, hosts, `AnswerBatchConfirmed`, ...) | none | none | no | none |

The log stores each event with its audience (the token kinds that may see it); fan-out and replay filter by the subscriber's kind, so a
later second kind cannot read what only another kind may. Today the audience is `client`. **Adding a type** is one decision per type:

| Step | What | Proof |
|---|---|---|
| 1 | Owner decision recorded in this spec's Clarify (who may see it, what it carries) | Clarify answer |
| 2 | Data minimisation: ids and revisions, never text; document the fields | schema example valid and invalid |
| 3 | One row in the registry (`Project`) with its key function | table test |
| 4 | Channel schema entry in `contracts/session/v1/message.schema.json` and an example | contract test |
| 5 | A visibility test for every token kind and a duplicate-delivery test for the key | gate row G8 |
| 6 | One row in the table above and in `client-server-transport.md` | docs check |

### C. A multi-profile hub in one process

1. **Two runtimes.** `HostRuntime` holds what is shared by all profiles; `ProfileRuntime` holds the event store, bus, index, workers,
   vaults of the profile, the session activation and its feed. `tenancy.Registry[*ProfileRuntime]` opens one per scope on first use and
   closes idle ones (`CloseIdle` on a ticker owned by a `lifecycleUnit`). A runtime that has an open request, SSE stream or
   channel socket is never idle.
2. **Rollout in steps**, each shippable alone:
   (a) layout `<data>/instance/` + `<data>/users/<user>/profiles/<profile>/` with the default profile only, behaviour unchanged;
   (b) scope resolved per request (`tenancy.Middleware` exists) and handlers take their stores from the `ProfileRuntime`;
   (c) a second profile can be created (`/v1/profiles`, `internal/accounts`), with isolation tests;
   (d) `client` tokens bound to user and profile (INK-55 Q10 and ADR 0068 were answered "later, after the profile registry": this is that
   step), so a token can only open its own profile's channel;
   (e) a bridge and channel per profile.
3. **Host-level or profile-level**: the table below walks `internal/app/app.go` field by field (HEAD `79ecdeb`).
4. **Index**: one `index.duckdb` per profile (the file is disposable, rebuilt from `events.jsonl` at every open, ADR 0012), so profiles share
   no SQL state. Memory is the risk: each open DuckDB instance defaults to a large share of RAM, so the host sets a `memory_limit` and
   thread count per instance (slice H3).
5. **SSE `/v1/events` per profile**: one `SSEBroker` per `ProfileRuntime`; the request scope picks it; a stream holds its runtime open.
6. **Migration**, automatic by default and by CLI (section D below).

#### App fields: host or profile

Walked from `internal/app/app.go` at HEAD `79ecdeb`. "Host" fields move to `HostRuntime`, "profile" fields to `ProfileRuntime`.
**AMBIGUOUS** rows are decisions this spec makes with a stated reason and lists as risks; the owner may overrule them in Clarify (Q10 to Q13).

| Field(s) | Level | Reason |
|---|---|---|
| `cfg`, `version`, `logger`, `closeOnce`, `closeErr` | host | process configuration and lifecycle |
| `mux`, `webMux`, `render`, `webdavURL`, `httpURL`, `health` | host | routes and listeners are shared; handlers resolve the profile per request; readiness checks the host and the default profile |
| `bearer`, `bearerMu`, `devices` (device registry, tokens) | host (instance) | tokens belong to the instance (ADR 0064); bound to user and profile in step (d) |
| `sessions` (`session.Hub`), `sessionsMu` | host | the hub already keeps one activation per scope through `tenancy.Registry`; it stays the host's front door and asks the `ProfileRuntime` for the feed |
| `runtime` (agent `rex` runtime), `agentRefs`, `installer`, `launchGuard` | host | agent runners, sandboxes and quotas are shared and accounted per profile (INK-66 What 4). **AMBIGUOUS: `agentRefs`** holds running agent handles keyed by mission; it is shared, but its keys must carry the scope or two profiles could collide |
| `profiles`, `skills` (`agentprofiles` catalogs from `ProfilesFile`, `SkillsFile`) | host | files of agent profiles and skills, not tenancy profiles. **Naming risk:** `profiles` here is the agent-profile catalog; rename it `agentProfiles` in slice H2 so it is not confused with a tenancy profile |
| `scoutVault`, `stewardVault` | host | they hold tool and API tokens and provider configuration; credentials stay per instance (INK-66 Constraints). **AMBIGUOUS**: a profile may later want its own (Clarify Q11) |
| `hosts`, `hostsModule`, `enroll`, `hostAddr` | host | the registry of enrolled remote machines belongs to the instance. **AMBIGUOUS: `hostLink`, `branches`, `resendHostAnswers`** run missions on remote hosts and reach projects of a profile; the registry is host-level, the link handlers become profile-level through a scope argument |
| `workspace` (`workspace.Service`), `resume` | host handlers | stateless handlers over files and missions. **AMBIGUOUS:** they read project paths, so they must take the path from the `ProfileRuntime` registry per call, never from a field |
| `share` (WebDAV handler, `dav/` dir), `ingest`, `deliver`/`deliverOutbox` | `share`: host listener; `ingest`, `deliver`, `deliverOutbox`: profile | the WebDAV port is one listener, its files and ingest belong to a profile once a device is bound to one (step d); the outbox lives in the profile's logs. **AMBIGUOUS: `share`** until step (d) the reader device has no profile, so it serves the default profile |
| `store` (`eventlog.Store`), `bus`, `duck` (`hub.duckdb`) | profile | the core of the world of a profile; `duck` becomes `index.duckdb` |
| `registry`, `modules`, `projectsModule`, `worldsModule` | profile | projects and the world are part of the profile (ADR 0064; ADR 0029's global world setting is replaced by `ProfileWorldAssigned`) |
| `inbox`, `questions`, `inboxModule`, `missions`, `reviews`, `agentsModule`, `dispatch`, `watchMissions`, `reviewChanges` | profile | the domain |
| `specstore`, `specflowModule`, `scanner` | profile | specs and plans of the profile's projects |
| `workflowLib` (reads `<data>/workflows`) | **profile** | **Decided (Clarify Q12 = B, owner)**: each profile has its own workflow library under `users/<user>/profiles/<profile>/workflows/`; migration copies `<data>/workflows` into the default profile, and a new profile starts from the built-in defaults |
| `knowledgeStore`, `knowledgeHandler`, `knowledgeAuto`, `knowledgeModule`, `ordersStore`, `ordersHandler`, `ordersModule`, `scoutExps`, `scoutModule` (expeditions, reports) | profile | their files (`decision-graph.jsonl`, `business-reports.jsonl`, `orders.json`, scout reports) are domain data of the profile (ADR 0050 lists them as durable). **AMBIGUOUS: `scoutModule`** also carries the host vault and runner; split its `Deps` |
| `stewardHandler`, `stewardModule` | profile (handler), host (vault) | chat history and plans are domain data; the provider vault is host-level (see above) |
| `inkModule` | split | **AMBIGUOUS**: it mixes the device registry (host) and `ingest`, rendering and publishing (profile); split `Deps` in slice H2 |
| `activity`, `recordActivity`, `recordChanges`, `deleteActivity`, `activityLive` | profile | activity log per profile; `markHub(...)` hub start and stop entries go to a host activity log |
| `sse`, `runtimeNotify` | profile | the panel stream is per profile |
| `sessionBridge` | profile (per feed) | replaced by the feed of ADR 0069, one per `ProfileRuntime` |

**Events of the `hub` project.** `domain.HubProject = "hub"` is used by `ink` (devices), `hosts` and `worlds`, so today devices, hosts and
the selected world share `projects/hub/events.jsonl` with nothing marking them as instance-level. HostRuntime gets a store of its own at
`<data>/instance/` (log `instance/projects/hub/events.jsonl`) and its own small bus for device and host events; the world selection becomes a profile
event (`ProfileWorldAssigned`, INK-66 plan step 1). Migration moves the old `hub` log whole into the instance store and derives the default
profile's world from its last selection (Clarify Q13).

### D. Migration

1. **Automatic at hub start by default.** The hub detects the old layout (`<data>/projects` exists and `<data>/instance/layout.json` does not,
   or says version 1), takes a **backup first** (Clarify Q7 = B, owner: the **whole data directory**, index and caches included, so the backup is the simplest and
   safest; INK-52 / ADR 0050 set format if that code exists, else the minimal local writer behind the same `Target` port), moves `<data>/projects` and the profile-level files to `users/owner/profiles/default`, the host-level files to `instance/`,
   writes `profile.json` (id, slug, world, home, `schema_version`) and `instance/layout.json` last, then starts normally.
2. **CLI**: `agentink-cli instance migrate [--dry-run] [--rollback]` works offline against `--data`, never against a running hub.
   `--dry-run` prints the plan (items, sizes, backup path, free space) and writes nothing.
3. **Switch**: `AGENTINK_AUTO_MIGRATE=off` (flag `--auto-migrate=off`): on the old layout the hub refuses to start and says to run the command.
4. **Idempotent and resumable**: a journal `instance/migration.json` records the state (`planned`, `backup_done`, each item `moved`,
   `profile_written`, `done`); every step is "source present and destination absent: rename; source absent and destination present: skip; both
   present: conflict, stop". Re-running after a crash resumes; a conflict stops and asks for `--rollback`.
5. **One migrator at a time**: an exclusive `filelock.Try` on `instance/migrate.lock` (the same lock the hub takes before it opens any store);
   the second hub or CLI exits at once with a clear message instead of waiting.
6. **Rollback** restores the files from the backup set and removes the new directories, only on `--rollback`; the hub never rolls back on its own.
7. **Limits**: the moves are renames, so they need one filesystem (a split mount stops with a message; no copy fallback). A newer layout than the
   binary understands is refused, as `CheckVersions` does for events.

#### Path inventory (slice M1, `internal/platform/migrate.Inventory`)

Found by grepping every use of `DataDir` (and `cfg.DataDir` passed on as `dataDir`) across the repository at HEAD `917f821`. Paths are relative to the
data directory. "Profile" paths move to `users/<user>/profiles/<profile>/<path>`, "instance" paths to `instance/<path>`; the rest stay.

| Path | Writer | Class | Destination or rule |
|---|---|---|---|
| `projects/<slug>/` (`events.jsonl`, `pages/`, markdown) | `eventlog.Store`, `renderpage` | profile | `profiles/default/projects/<slug>`, one rename per project; a child whose name is not a slug, or a file, is left in place and reported |
| `projects/hub/` | `eventlog.Store` (devices, hosts, world selections) | instance | `instance/projects/hub`, whole (Q8 = A; splitting the log in two stays a later option, Q8 = B) |
| `projects/` itself | | cleanup | removed once empty, before `layout.json` is written |
| `decision-graph.jsonl`, `business-reports.jsonl` | `app/knowledge.go` | profile | `profiles/default/` |
| `orders.json` | `app/orders.go` | profile | `profiles/default/` |
| `scouts/` (reports, sandbox labs) | `scout/domain`, `scout/manage` | profile | `profiles/default/scouts` |
| `missions/` (default mission workspaces) | `agents/dispatchmission` | profile | `profiles/default/missions` |
| `attachments/` | `app/workspace` | profile | `profiles/default/attachments` |
| `activity/<mission>/` | `platform/activitylog` | profile | `profiles/default/activity` |
| `workflows/` | `app/app.go` `WorkflowDir`, `cli/spec` sync | profile (Q12 = B) | `profiles/default/workflows`; `agentink-cli spec sync` reads `<data>/workflows` today and must follow (slice H) |
| `scout-equipment.json`, `steward.json` | `openAuxiliaryVaults` | instance (Q11 = A) | `instance/` |
| `hosts/` (`links/<host>/link.json`, relay branches) | `app/hosts.go`, `app/branches.go` | instance, **unsure** | `instance/hosts`; the registry is the instance's, per-profile link state is not split in this step |
| `hooks/` (`claude-settings.json`, pi extension, hook transcript state) | `app/hooks.go`, `hookprovider` | instance | `instance/hooks`; the files hold absolute paths that the hub rewrites at every start |
| `dav/` | `app/app.go` WebDAV share | instance (until step d) | `instance/dav` |
| `profiles.json`, `skills.json` | `config` defaults for `ProfilesFile`, `SkillsFile` | instance | `instance/` (agent-profile catalogs, not tenancy profiles); an explicit `--profiles-file` path elsewhere is not touched |
| `hub.duckdb`, `hub.duckdb.wal` | `duckindex` | disposable | left in place, never read again (ADR 0012); the profile builds `index.duckdb` |
| `render/` | Typst render directory | disposable | left in place (cache) |
| `inkd.lock`, `agentink.sock` | `lockData`, `config` socket fallback | runtime | left in place; the socket sits in the data directory only when `XDG_RUNTIME_DIR` is unset |
| `host/` | `internal/daemon` (identity, spool, ledger, missions, questions) | foreign, **unsure** | never moved: state of the remote-host daemon, which runs with a data directory of its own |
| `instance/`, `users/` | `tenancy` | new layout | already in place (the session log is written under `users/` today) |
| anything else | | **unknown** | left in place, reported as a warning, covered by the whole-directory backup |

Unknowns found while grepping, for the owner: (1) `hosts/` mixes the host registry (instance) with relay state that is about a profile's projects; (2) `host/` and
the daemon's own `projects/` root would be mistaken for the hub's old layout if a remote-host daemon shared a data directory with a hub (it should not; Q16);
(3) `workflows/` is read by the CLI from `<data>/workflows`, so the CLI needs the profile path (a `--profile` flag) after the move; (4) the `workDir: cfg.DataDir`
of the steward, orders and knowledge CLI subprocesses is a working directory, not a store, and is not moved; (5) paths given by flags
(`--profiles-file`, `--skills-file`, `--socket`) may point outside the data directory and are never touched.

The detector (`migrate.Build`): `projects/` present and `instance/layout.json` absent or `{"version":1}` is **old**; version 2 and no `projects/` is **new**; neither
`projects/` nor a layout file is **fresh** (nothing to do); version 2 with `projects/` still there is **mixed** and stops (`ErrMixedLayout`), a version above 2 is refused
(`ErrNewerLayout`), a destination that already exists beside its source is a **conflict** and stops (`ErrConflict`), a move across filesystems stops
(`ErrCrossDevice`), `projects/` as a link is refused. Symbolic links are never followed: a linked project or file is sized as the link, moved as a link and warned about.
Per item the state is `pending` (source present, destination absent), `done` (the reverse, so a rerun skips it) or `conflict`. The plan also reports the size of the
whole data directory and the free space for the backup (Q7 = B). `migrate.DeriveWorld` takes the default profile's world from the last `WorldSelected` event of the old
`hub` log, by the same rule as `worlds.Selection` (latest `at` wins, a tie goes to the later line, an invalid event is skipped), else the configured default (Q13).

## Constraints

- ADR 0058: the hub stays the single writer; neither the feed nor a second profile creates a second writer of a log.
- ADR 0005 and 0012: logs and ids do not change; the cursor and the idempotency key live beside the channel log, not in `event.schema.json` or the project logs.
- ADR 0064 and 0065: a profile is the tenancy boundary and has one home; the header can never reach another user; unknown profile is `404`, never created by a request.
- ADR 0003: no dark-factory source; no new dependency is needed (the pieces are `eventlog`, `atomicfile`, `filelock`, `tenancy`).
- Live side effects register through `bus.React` and default off for a zero-value `config.Config{}` (CLAUDE.md); the doorbell follows that rule.
- Goroutines are owned by the activation or a `lifecycleUnit`, with `sync.Once` close and `errors.Join` (CLAUDE.md); `just race` is part of the gate.
- Old clients keep working: no profile header means the default profile; the route golden shows only intended changes.
- Handwriting and answer text never enter the channel.

## Out of scope

- Domain event types beyond `QuestionAsked` and `AnswerConfirmed` (missions, spec flow, knowledge): each needs its own owner decision.
- A hub cluster, moving a profile between hubs automatically, merge of two writers (ADR 0065, ADR 0067 triggers).
- Compaction of the channel log (a log older than the replay window answers `refetch`; compaction is a later item).
- The shell's profile switcher (INK-66 step 6). The local core on a device (INK-66 plan steps 7 and 8) is dropped (ADR 0071).
- A user and role model beyond what `internal/accounts` needs to create a profile (INK-66).

## Clarify

### Q1. Guaranteed delivery: how does the activation consume domain events? *(owner: A, 2026-12-28)*
- **A (recommended, chosen):** a durable cursor and catch-up. The activation reads the projects' `events.jsonl` after its cursor on start and on every wake; the bus is a doorbell.
- B: an outbox for the channel (ADR 0053): every domain event is copied into outbox events first.
- C: keep the bounded queue and add retries.

### Q2. Which domain events flow over the channel in this step? *(owner: A, 2026-12-28)*
- **A (recommended, chosen):** a general mechanism with an explicit allow-list per token kind; for `client` tokens exactly two types, question asked and answer confirmed, ids and revision only. Missions, spec flow and others later, one decision per type.
- B: also missions now.
- C: only the answer, as today.

### Q3. How is the multi-profile hub built? *(owner: A, 2026-12-28)*
- **A (recommended, chosen):** one process; `HostRuntime` plus `ProfileRuntime` through `tenancy.Registry`, opened lazily, closed when idle; rolled out in steps (a) to (e).
- B: one hub process per profile behind a supervisor.
- C: keep one profile per hub.

### Q4. Who runs the migration to `users/<user>/profiles/<profile>`? *(owner: A, 2026-12-28)*
- **A (recommended, chosen):** both: automatic at hub start by default (backup first, rollback by restoring it), and `agentink-cli instance migrate` with `--dry-run` stays available; a config flag turns the automatic one off, and then the hub refuses to start on the old layout.
- B: only the CLI.
- C: only automatic.

### Answers (owner, in chat, 2026-12-28)

Q1 A, Q2 A, Q3 A, Q4 A (both automatic and CLI). The owner's reasons: delivery must be guaranteed, so the actor model comes back where the hub consumes events;
the single-profile hub is a limit to lift, with a multi-profile hub as one process.

### Open questions (recommended answer first; unanswered ones are read as recommended)

### Q5. Gdzie trzymać widoczność zdarzeń per rodzaj tokena? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** jeden dziennik kanału na profil; każde zdarzenie zapisane z `audience` (rodzaje tokenów, które je widzą); fan-out i powtórka filtrują po rodzaju subskrybenta.
- B: osobny dziennik kanału na rodzaj tokena.
- C: na razie bez `audience`, dopóki istnieje tylko `client` (dodać przy drugim rodzaju; wymaga migracji dziennika).

### Q6. Po jakim czasie bezczynności zamykamy `ProfileRuntime`? *(odpowiedź właściciela: A, 2026-12-28; wyjaśnione: SSE jest liczone, bo interfejs webowy zostaje przy SSE do powłoki, ADR 0067; kanał WebSocket służy rdzeniowi klienta)*
- **A (zalecane):** 15 minut bez żądania, strumienia SSE, gniazda kanału i bez działającej misji; zmienna `AGENTINK_PROFILE_IDLE`.
- B: 5 minut.
- C: nigdy w trybie desktopowym, tylko na serwerze Kubernetes.

### Q7. Co ma trafić do kopii zapasowej przed migracją? *(odpowiedź właściciela: **B, cały katalog danych**, 2026-12-28; zmiana względem zalecenia)*
- **A (zalecane):** trwałe pliki (dzienniki zdarzeń, `decision-graph.jsonl`, `business-reports.jsonl`, `orders.json`, `steward.json`, skarbiec Scouta, strony), bez `hub.duckdb` i cache renderu, w formacie zestawu z ADR 0050; jeśli kod INK-52 jeszcze nie istnieje, najmniejszy lokalny zapis za tym samym portem `Target`.
- B: cały katalog danych.
- C: czekać na kod INK-52 i dopiero potem włączyć automatyczną migrację.

### Q8. Gdzie lądują zdarzenia projektu `hub` (urządzenia, hosty, świat)? *(odpowiedź właściciela: A, z adnotacją, by wariant B, rozdzielenie dziennika na dwa, zostawić jako opcję na później; 2026-12-28)*
- **A (zalecane):** cały stary dziennik `projects/hub` do magazynu instancji (`instance/projects/hub`); świat domyślnego profilu wyliczony z ostatniego wyboru i zapisany w `profile.json`.
- B: rozdzielić dziennik na dwa (przepisanie pliku, ryzykowne).
- C: zostawić w profilu domyślnym (łamie izolację profili).

### Q9. Co robi żądanie z nagłówkiem nieistniejącego profilu? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** `404` bez tworzenia katalogu; profil powstaje tylko przez `POST /v1/profiles`.
- B: tworzy profil przy pierwszym użyciu.

### Q10. Czy `agentRefs`, `workspace` i `resume` zostają współdzielone przez host? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** tak, ale każde wywołanie niesie `Scope`, a klucze zawierają użytkownika i profil.
- B: osobne egzemplarze w każdym `ProfileRuntime` (prostsze, ale kwoty i procesy agentów liczone osobno).

### Q11. Skarbce `scoutVault` i `stewardVault`: host czy profil? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** host (instancja): zawierają tokeny i konfigurację dostawców, a poświadczenia zostają per instancja; wybór per profil później.
- B: per profil od razu.

### Q12. Biblioteka workflow (`<data>/workflows`)? *(odpowiedź właściciela: **B, per profil od razu**, 2026-12-28; zmiana względem zalecenia)*
- **A (zalecane):** globalna, tylko do odczytu dla profili; katalog nadpisań per profil później.
- B: per profil od razu (kopiowanie przy migracji).

### Q13. Skąd profil domyślny bierze świat po migracji? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** z ostatniego zdarzenia wyboru świata w starym dzienniku `hub`; brak zdarzenia = świat domyślny z konfiguracji.
- B: pytanie do właściciela przy pierwszym starcie.

### Q14. Co ma zrobić kanał przy pierwszym włączeniu mostka (brak `cursor.json` i pusty dziennik kanału)? *(pytanie dewelopera D1-D6, 2026-12-28; odpowiedź właściciela: A, 2026-12-28)*
Dziś, bez kursora, pompa czyta dzienniki projektów od początku, więc pierwszy start z `AGENTINK_SESSION_BRIDGE=on` ogłasza całą historię (`question_asked` i `answer_recorded` każdego dawnego pytania). Jedno ogłoszenie to jeden zapis z fsync (około 15 ms), a urządzenie i tak pobiera skrzynkę przy pierwszym połączeniu.
- **A (zalecane):** pierwszy start bez kursora i z pustym dziennikiem kanału ustawia kotwice na koniec każdego dziennika projektu i niczego nie ogłasza (historię urządzenie pobiera przez `refetch`); uszkodzony lub zgubiony kursor przy niepustym dzienniku kanału nadal robi pełny rescan (bezpieczny dzięki kluczom).
- B: zawsze pełny rescan (obecne zachowanie): kanał zawiera całą historię, rośnie o jeden zapis na dawne zdarzenie.
- C: limit wstecz (np. ogłaszaj tylko zdarzenia z ostatnich 7 dni przy pierwszym starcie).

### Q15. Czy pompa ma grupować zapisy do dziennika kanału (jeden fsync na paczkę)? *(odpowiedź właściciela: A, 2026-12-28)*
Każde zdarzenie kanału to osobny zapis z fsync, więc zaległość 10 000 zdarzeń trwa minuty (gate G2 uruchomiono z 300 zdarzeniami).
- **A (zalecane):** tak, dopiero gdy pomiar na prawdziwym sprzęcie pokaże problem; `Emit` przyjmie paczkę zdarzeń, jeden `Append` na paczkę (nowa operacja w `eventlog.Log`: wiele linii, jeden fsync).
- B: zostawić jeden zapis na zdarzenie (proste, wolne przy dużej zaległości).

### Q16. Czy demon zdalnego hosta może dzielić katalog danych z hubem? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** nie: `host/` i jego `projects/` należą do demona, który ma własny katalog danych; detektor traktuje `host/` jako obcy i nigdy go nie rusza.
- B: tak, na jednej maszynie; wtedy detektor musi rozpoznać `projects/` demona (po `host/identity.json`) i go nie migrować.

### Q17. `workflows/`: przenieść czy skopiować przy migracji? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** przenieść (zmiana nazwy), bo migracja nie ma zapasowej ścieżki kopiowania, a nowy profil i tak startuje z domyślnymi; `agentink-cli spec sync` dostaje ścieżkę profilu.
- B: skopiować, stary katalog zostaje (więcej miejsca, dwa źródła prawdy).

### Q18. Co z `hosts/` (rejestr maszyn i stan przekaźnika gałęzi)? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** całość do `instance/hosts` w tym kroku; podział stanu przekaźnika per profil dopiero przy kroku (d).
- B: rozdzielić teraz: `hosts/links` do instancji, stan gałęzi do profilu.

### Q19. Czy po tej wydzielonej paczce dalej dzielić `internal/app` w H3 i H4? *(odpowiedź właściciela: A, 2026-12-28)*
- **A (zalecane):** tak, ale tylko gdy paczka znów zbliży się do 2800 linii; kolejny kandydat to obsługa maszyn (`hosts.go`, `branches.go`, `host_missions.go`, `host_questions.go`) po tym, jak H3 zamieni pola `App` na `ProfileRuntime`.
- B: od razu wydzielić też maszyny (wymaga interfejsu na każde pole `App`, które czytają).
- C: zostawić jedną paczkę i podnieść próg wyjątku.

### Q20. Gdzie ma leżeć kopia zapasowa całego katalogu danych (Q7 = B)? *(odpowiedź właściciela: **C**, 2026-12-29: flaga `--backup-dir`, domyślnie A = `<data>.backup/<stamp>`)*
- **A (zalecane):** obok katalogu danych, `<data>.backup/<znacznik czasu>`: kopia nigdy nie leży wewnątrz tego, co kopiuje, więc nie rośnie rekurencyjnie, a przeniesienie w obrębie jednego systemu plików pozostaje tanie.
- **B:** wewnątrz katalogu danych (`<data>/instance/backups/<znacznik>`): jedno miejsce do archiwizacji, ale kopia zawiera samą siebie przy następnej kopii i zawyża rozmiar.
- **C:** ścieżka z flagi `--backup-dir`, domyślnie A.

### Q21. Co zrobić z plikami w `projects/`, które nie są projektami (np. `NOTES.txt`)? *(pytanie dewelopera M3, 2026-12-29; bez odpowiedzi)*
- **A (zalecane):** migracja zatrzymuje się po przeniesieniu projektów z komunikatem (`ErrProjectsNotEmpty`) i prosi o ręczne przeniesienie lub usunięcie plików; ponowne uruchomienie kończy pracę. Tak jest zbudowane: `layout.json` nie powstaje, dopóki `projects/` nie jest pusty, bo to byłby układ „mieszany".
- B: przenieść takie pliki do `instance/projects-leftover/` i ostrzec (migracja zawsze się kończy, ale pliki lądują tam, gdzie nikt ich nie czyta).
- C: zostawić `projects/` i zapisać `layout.json` mimo to (wymaga zmiany detektora).

### Q22. Czy `--rollback` po zakończonej migracji wymaga dodatkowego `--force`? *(pytanie dewelopera M3, 2026-12-29; bez odpowiedzi)*
- **A (zalecane):** tak. Cofnięcie przywraca stan z chwili kopii, więc gubi wszystko, co hub zapisał od migracji; po stanie `done` trzeba jawnie `--force`. Przed `done` wystarcza `--rollback`. Tak jest zbudowane.
- B: `--rollback` zawsze wystarcza (łatwo stracić dane przez pomyłkę).

### Q23. Kiedy włączyć `AGENTINK_MIGRATE_ON_START` domyślnie? *(pytanie dewelopera M4, 2026-12-29; bez odpowiedzi, czytane jako zalecane; wykonane w H4)*
- **A (zalecane):** w tym samym commicie, w którym H3 i H4 uczą `internal/app` czytać nowy układ, razem z testem e2e G11 i G12 na kopii prawdziwego katalogu.
- B: wcześniej, tylko dla instalacji testowych (ryzyko: hub czyta stary układ i widzi pusty katalog).

### Q24. Czy zmienić nazwę zdarzenia `WorldSelected` na `ProfileWorldAssigned`? *(pytanie dewelopera H2c, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
- **A (zalecane):** nie: `WorldSelected` zostaje nazwą zdarzenia, a jego znaczenie to wybór świata profilu (publikowane na magistrali profilu, zapisane w jego dzienniku). Zmiana nazwy zmienia kontrakt zdarzenia i wymaga upcastera, a nic w zachowaniu na tym nie zyskuje.
- B: nowy typ `ProfileWorldAssigned` z upcasterem ze starego (czystsza nazwa, koszt w kontrakcie i testach powtórki).

### Q25. `workspace`, `installer` i `resume`: jedna instancja hosta czy po jednej na profil? *(pytanie dewelopera H5, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
Q10 = A mówiło: współdzielone przez host, z `Scope` w każdym wywołaniu. W kodzie te trzy usługi po `Attach` trzymają magazyny profilu (rejestr projektów, misje, activity), więc nie są bezstanowe; współdzielenie przeciekałoby między profilami.
- **A (zalecane):** po jednej instancji na `ProfileRuntime` (przeniesione z `HostRuntime`); `agentRefs` zostaje współdzielone (klucze to ULID misji, unikalne między profilami).
- B: jedna instancja hosta i `Scope` w każdym wywołaniu (większa zmiana w trzech pakietach, wszystkie ich metody dostają scope).

### Q26. Zdarzenia instancji (urządzenia, maszyny) w strumieniu SSE profili? *(pytanie dewelopera H5, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
Dziś strumień panelu profilu domyślnego niesie też zdarzenia instancji (jak wtedy, gdy dzieliły dziennik z profilem).
- **A (zalecane):** tylko profil domyślny dostaje je dalej; strumień innego profilu nigdy ich nie niesie (brak przecieku); strumień świadomy instancji później.
- B: każdy profil tego użytkownika dostaje zdarzenia instancji (panel innego profilu widzi, że urządzenie dodano, ale to dane instancji, nie profilu).

### Q27. Co dostaje profil inny niż domyślny w H5? *(pytanie dewelopera H5, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
- **A (zalecane):** pełny zestaw modułów profilu, bez łącza maszyn, relay branches, udziału WebDAV, obserwatora folderów synchronizacji i kopii Obsidian (zostają przy profilu domyślnym do osobnej decyzji).
- B: także łącze maszyn i WebDAV per profil (wymaga osobnych portów lub routingu po tokenie, krok (d)).

### Q28. Flaga `agentink-cli device add --profile` jest już zajęta: jak nazwać profil tenancy? *(pytanie dewelopera H6, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
W planie H6 stoi `device add --profile <p>`, ale `--profile` oznacza dziś profil *urządzenia* (etykieta, np. `shell`, `supernote-manta`; to samo pole `profile` w `api.Device` i w zdarzeniu `DeviceAdded`). Zmiana jej znaczenia zepsułaby skrypty.
- **A (zalecane):** zostawić `--profile` jak jest; profil tenancy to `--tenant-profile <p>` (i `--user <u>`); w API pole `scope: {user, profile}`.
- B: `--profile` zmienia znaczenie na profil tenancy, a etykieta urządzenia dostaje nową nazwę (zmiana łamiąca).

### Q29. Do czego przywiązać stary token bez zakresu? *(pytanie dewelopera H6, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
- **A (zalecane):** do profilu domyślnego (`owner/default`), z tą samą regułą co każdy: nagłówek nie może go poszerzyć. Stare tokeny działają dokładnie tak, jak działały (jedyny profil to domyślny).
- B: token bez zakresu może wybierać dowolny profil użytkownika `owner` nagłówkiem (wygodne, ale to właśnie „poszerzanie", któremu H6 ma zapobiec).

### Q30. Kanał (`GET /v1/session`) dla profilu, który nie istnieje albo jest zarchiwizowany? *(pytanie dewelopera H7, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
- **A (zalecane):** `404` przed upgrade'em, nic nie powstaje na dysku (żaden katalog `session/` profilu, który nie istnieje). Tak samo jak każda trasa profilu (Q9).
- B: upgrade się udaje, a pierwsza ramka to `bye` z kodem błędu (urządzenie widzi powód w protokole, ale hub musiał otworzyć gniazdo i ma ślad w logach).

### Q31. Czy martwy kanał blokuje wyłączenie nieużywanego profilu? *(pytanie dewelopera H7, 2026-12-29; bez odpowiedzi, czytane jako zalecane)*
- **A (zalecane):** blokuje tylko otwarte gniazdo (i trwający przebieg zasilania kanału). Runtime kanału bez gniazd zamyka ten sam zegar co profile, tuż przed nimi (`Hub.CloseIdle`), zapisując kursor, i dopiero wtedy profil może przejść w stan bezczynny. Zamknięty profil nadrabia zaległości z trwałego kursora przy ponownym otwarciu.
- B: kanał trzyma profil otwarty tak długo, jak działa hub (prostsze, ale profil nigdy nie zamknie się z bezczynności).

## Plan

Three tracks that can run in parallel; each slice is TDD-sized (test first, one commit, `just gate`; `just race` for D4 to D6 and H3 to H8).
**Independent from the start (no dependency on any other slice):** D1, D2, D3, H1, M1. Dependent slices list their prerequisites. The numbering
does not mean order inside a track beyond the stated prerequisites.

### Track D: guaranteed delivery (rollout steps: independent of (a) to (e), wired per profile at (e))

| # | Slice | Depends on | Proof |
|---|---|---|---|
| D1 | `eventlog` read after an anchor: `Store.ReadAfter(project, anchorID, hint)` and `Store.ReadAllAfter(cursors)` (upcasters applied, file order, torn last line skipped, missing anchor returns `ErrAnchorNotFound`); a benchmark on a 100k-event log | none | table tests: anchor in the middle, at the end, missing, torn tail, out-of-order ULIDs after the anchor are returned |
| D2 | Cursor store `session/cursor.json` (per project anchors, `channel_head`, schema version) via `atomicfile.Write`; corrupt or missing means "rescan" | none | crash simulations: leftover temp file, truncated file, wrong version |
| D3 | Feed registry `Project(kind, envelope)` with keys and audience; schema `question_asked` plus valid and invalid examples; exhaustive test over the inbox event constants (every constant is mapped or in an explicit deny list) | none | golden table; the test fails when a new inbox event type is neither mapped nor denied |
| D4 | Idempotent emit in the activation: key dedupe set built from the channel-log tail after the checkpoint; `Emit` skips a known key | D2, D3 | duplicate emit makes one event; version does not move; `-race` |
| D5 | The pump inside the activation: catch-up on open before the first `Subscribe`, coalescing doorbell, retry on `ErrMailboxFull`, checkpoint per pass and at close; removes the actor-prefix skip | D1, D2, D3, D4 | kill and restart at each crash point C1 to C8 (diagram); full-queue test with 10,000 events and a stalled consumer: none lost |
| D6 | Wire in `internal/app`: the bus reaction only rings the doorbell; the `sessionBridge` queue and worker are deleted; `AGENTINK_SESSION_BRIDGE` keeps its meaning | D5 | the INK-68 bridge tests still pass; a restart on the same data holds one event not two; a close with a full backlog loses nothing |
| D7 | `QuestionAsked` live end to end for `client` tokens; docs table row | D5 | two simulated devices: asked then answered, both seen, no text in any event |

### Track H: the multi-profile hub (rollout steps (a) to (e))

| # | Slice | Step | Depends on | Proof |
|---|---|---|---|---|
| H1 (**built**, 2026-12-29: see Log; wiring is H3/H4) | `internal/platform/layout`: one resolver from `Scope` and the instance to every path (profile dir, instance dir, per-store files); replaces scattered `filepath.Join(cfg.DataDir, ...)` | (a) | none | table test of every path; a lint-style test that no `internal/app` file joins `DataDir` by hand |
| H2a (done in part, 2026-12-28: see Log) | `ProfileRuntime` extracted from `App`: store, bus, index, modules and workers of the profile table above, constructed eagerly for the default profile; `agentProfiles` rename; no package-level mutable state audit | (a) | H1 | all existing tests unchanged; route and type goldens unchanged |
| H2b (done in part, 2026-12-28: see Log) | `HostRuntime` extracted: devices, hosts, runtime, vaults, listeners, session hub; `inkmodule`, `scoutmodule`, `hostsmodule` `Deps` split | (a) | H2a | same; `just gate` and `just race` |
| H2c (**built**, 2026-12-29: see Log) | Instance store for the `hub` project events and a small host bus; world selection as a profile event | (a) | H2b, M3 | device add and revoke survive restart; world of the default profile unchanged |
| H3 (**built**, 2026-12-29: see Log) | `tenancy.Registry[*ProfileRuntime]` with the real opener; `CloseIdle` on a ticker owned by a `lifecycleUnit` in `cmd/agentinkd`; per-instance DuckDB `memory_limit` and threads | (b) | H2b | race test: acquire during idle close; a profile with an open stream is never closed; close order test; goroutine-leak test |
| H4 (**built**, 2026-12-29: see Log) | Per-request scope: handlers take stores from the `ProfileRuntime` of the request; one `SSEBroker` per runtime; `/v1/events` per profile; `routes_scope` golden (each route is host, profile, instance or public) | (b) | H3 | route golden unchanged; a new route fails until it is classified |
| H5 (**built**, 2026-12-29: see Log) | `internal/accounts` (users, profiles, `profile.json`), `GET/POST /v1/profiles`; `404` for an unknown profile; isolation suite across two profiles | (c) | H4, M3 | suite G9; route golden shows only `/v1/profiles` |
| H6 (**built**, 2026-12-29: see Log) | `client` tokens bound to user and profile: device record, `agentink-cli device add --profile`, `Bearer` stores the scope before `tenancy.Middleware`, the header can never widen it, the session `hello.profile` must match | (d) | H5 | a token of A cannot open B's channel or routes, revoke closes sockets |
| H7 (**built**, 2026-12-29: see Log) | Per-profile feed and channel: the session hub asks the `ProfileRuntime` for its activation and feed; revocation stays host-level | (e) | H6, D5 | two profiles, two devices each: events never cross; both survive a restart |

### Track M: migration (rollout step (a))

| # | Slice | Depends on | Proof |
|---|---|---|---|
| M1 | Layout version, detector and planner (pure): path inventory, plan, world derivation; `agentink-cli instance migrate --dry-run` wires the plan to the CLI in M3 | none | **Built** in `internal/platform/migrate` (plans for the old layout, the new one, an empty one, conflicts, symlinks; newer version refused); the CLI flag follows with M3 |
| M2 | Lock, journal and backup: `filelock.Try` on `migrate.lock`, `migration.json`, the pre-migration backup of the whole data directory (Q7 = B), free-space check for it | M1 | **Built** (`migrate.Lock`, `Journal`, `WriteBackup` behind the `Target` port, `DirTarget`): two processes, one wins and the other exits at once; the backup checksum is verified by reading the archive back |
| M3 | Execute: idempotent renames with the journal, `profile.json`, `layout.json` last, `--rollback` | M2, H1 | **Built** (`migrate.Run`, `Rollback`, `Preview`); paths come from `tenancy`, so H1 is not needed in this form: the run is killed after every durable step and rerun to the same disk; a conflict stops before anything moves; rollback restores byte for byte |
| M4 | Automatic at hub start (`AGENTINK_AUTO_MIGRATE`, default on; off refuses); e2e on a copy of a real data directory | M3, H2a | G11 and G12. **Built, not enabled**: `agentink-cli instance migrate [--dry-run] [--rollback [--force]] [--backup-dir D]` and the hub hook `migrateLayout` behind `AGENTINK_MIGRATE_ON_START` (`--migrate-on-start`), default **off** until H3 and H4; **flipped to `on` in H4 (Q23 = A)**, with the G11 and G12 e2e in `cmd/agentinkd/migrate_e2e_test.go` on a fixture built in a temp directory (not on a copy of a real data directory: none was touched) |

Docs for each slice ride with it: this spec's table, `client-server-transport.md`, `users-profiles-and-local-core.md`, and the two diagrams.
Slice H2a to H2c replaces INK-66 plan steps 3 to 5 (layout and migration are M1 to M4 and H1; the scoped API is H4 and H5; the per-profile runtime is
H2 and H3); INK-66 keeps steps 6 to 9. INK-68's idle sweeper and per-user token are H3 and H6.

## Gate rows

| Row | Check |
|---|---|
| G1 | Kill and restart at each crash point C1 to C8 of the delivery chain: after recovery the channel log holds exactly one event per key and every device that reconnects sees it |
| G2 | A confirmation published while the mailbox is full or the hub is closing is delivered after the next open; no event is dropped (10,000 events, a stalled consumer, `-race`) |
| G3 | The same domain event fed twice, and a channel command followed by the bridge for the same answer, make one channel event |
| G4 | Cursor file missing, corrupt, or pointing at a line that no longer exists: the pump rescans that project and the result is unchanged |
| G5 | A truncated last line of a project log is skipped, and the event is delivered once the line is complete; a cursor anchor inside a repaired tail is found or rescanned |
| G6 | Startup catch-up on a 100k-event log is measured and recorded in the Log; a wake reads only the tail when the hint is valid |
| G7 | Shutdown: `Close` saves a checkpoint, stops the pump and loses nothing; a second close is a no-op |
| G8 | Visibility: every inbox event type is mapped or denied; `client` events carry ids and revisions only (no words, no body) in channel log, replay and wire; a type not in the registry never reaches a device |
| G9 | Isolation across two profiles of one user and of two users, generated from the route golden: no route, SSE stream, channel socket, file path or search returns the other profile's data; a header with `../x` or another user's name is `400` or `404` |
| G10 | `client` token of profile A gets `403` on B's routes and `bye` on `hello.profile` B; revoke closes its sockets |
| G11 | Migration of a copy of a real data directory keeps every event (count and ULIDs equal), the default profile opens as before, a second run is a no-op, and `--rollback` restores byte for byte |
| G12 | Two hubs started on the old layout at once: one migrates, the other exits with a message; with `AGENTINK_AUTO_MIGRATE=off` the hub refuses and names the command |
| G13 | `routes_golden` and `types_golden` change only as intended in each slice; the `routes_scope` golden classifies every route |
| G14 | Idle close: a profile with no request, stream or socket closes after the TTL and reopens with its state; with an open stream it stays; open DuckDB instances stay within the memory budget |
| G15 | `just gate`, `just race`, `just e2e`, `just provenance` green; `just diagrams-merge` output committed |

## Log

- 2026-12-28 — opened at the analyst step, docs only (no code). Grounding: INK-68 (the bridge is `bus.React`, queue 256, one worker, default profile only, at-most-once;
  `session_bridge.go` at HEAD `79ecdeb`), `internal/platform/activation` and `session` (one activation per scope through `tenancy.Registry`; its log is
  `users/<user>/profiles/<profile>/session/events.jsonl`, already in the new layout while the project logs are not), `internal/platform/eventlog`
  (per-project `events.jsonl`, fsynced append, `repairTail`, `Read` loads a whole file), `internal/platform/tenancy` (`Middleware`, `Registry` with `CloseIdle` not wired),
  `internal/app/app.go` (one store, one `hub.duckdb`, one bus, vaults and workers in one struct), ADR 0053 and 0054 (outbox), ADR 0064, 0065, 0067, 0068.
  `domain.HubProject = "hub"` is shared by devices, hosts and worlds (found while walking `App`).
- 2026-12-28 — the owner decided in chat (Q1 to Q4 above): guaranteed delivery with the actor model (durable cursor in the activation, bus as doorbell), a general feed with a
  per-kind allow-list starting with `QuestionAsked` and `AnswerConfirmed`, a multi-profile hub in one process (`HostRuntime` and `ProfileRuntime` through `Registry`),
  migration automatic at start and by CLI. ADR 0069 and ADR 0070 written (proposed), two diagrams added, INK-66 plan steps 3 to 5 marked as taken over, a pointer added to INK-68.
- 2026-12-28 — the owner answered Clarify Q5 to Q13 in chat: Q5, Q9, Q10, Q11, Q13 as recommended; Q6 A (15 minutes; the owner asked why SSE is counted and not WebSockets: the web UI stays on SSE to the shell per ADR 0067, the WebSocket channel is the client core's, and the idle rule counts every live consumer); **Q7 = B** (backup of the whole data directory); Q8 A, with the note to keep B (split the `hub` log in two) as a later option; **Q12 = B** (workflow library per profile from the start, copied at migration). Classification of `workflowLib` and slice M2 updated; ADR 0070 and the architecture note follow.
- 2026-12-28 — **D1 done** (branch `feat/ink-69-delivery`, tests first). `eventlog.Store.ReadAfter(project, anchorID, hint, fn)` streams the envelopes after an anchor in file order with the byte offset after each line (the hint to save with the new anchor); it never loads the file whole and never compares ids (a test returns out-of-order ids after the anchor). The hint is used only when the line that ends at it holds the anchor, else the read scans from the start; a log without the anchor returns `ErrAnchorNotFound` and calls `fn` for nothing. A last line without a newline is skipped and reported (`Truncated`), even if it happens to parse, because `Open` would cut it later. `ReadAllAfter(cursors, fn)` visits the projects in slug order and rescans a project whose anchor is missing (`Rescanned`). Measured on a 100k-event log (i5-10310U, `BenchmarkReadAfter_100kLog`): **0.27 ms** with a valid hint, **88 ms** scanning to the anchor without one (the lines before the anchor are matched by their leading id, not parsed). Note for the plan: the spec's D3 to D6 are built together as "replace the bridge" (see the next Log lines), so the numbering below follows what shipped.
- 2026-12-28 — **D2 to D6 done together** (the code is one mechanism; commits split below). D2: `session/cursor.json` (`{version, channel_head, projects{slug:{id,offset}}}`, `atomicfile.Write`, anchor id and not an id threshold); missing, corrupt, wrong version, invalid slug or negative offset all mean "rescan every project", and so does a `channel_head` the channel log does not hold. D3: `session.Project(kind, envelope)` / `FeedTypes()` allow-list (deny by default; the projection reads the envelope's `subject` and `rev`, never `data`), the audience stored on each channel event (envelope subject `session/client`; `activation.Event.Audience`, `SubscribeAs(kind)` filtering live events and the replay), `question_asked` added with a contract example; an exhaustive test in `internal/app` reads the inbox domain's `Event*` constants from source and fails when one is neither mapped nor in the deny list. D4: keys (`<name>/<question>/<rev>`) kept by the channel log and checked inside the mailbox, registered only when a line is appended, so a command and the feed for the same answer make one event, and a rejected command cannot hide a later confirmation. D5: the pump (one pass: read after the anchors, append to the channel, then save the cursor; retry with backoff on `ErrMailboxFull`; catch-up on runtime open before the first subscriber; a failed pass is retried after `RetryAfter`). D6: `internal/app/session_bridge.go` deleted (the 256-slot queue, its worker, the drain and the `channel:` actor skip are gone); the bus reaction `session.feed.doorbell` calls `Hub.Wake`, a capacity-one coalescing doorbell owned by the hub, and the app rings it once at start; `AGENTINK_SESSION_BRIDGE` keeps its meaning (off: no feed goroutine, no cursor file). Tests: crash between the channel append and the cursor save (cursor file restored to the old one), cursor missing or corrupt or wrong schema or pointing nowhere, rotated project log, torn tail delivered once when complete, full mailbox with a stalled command (300 events, none lost), concurrent rings and publishes, duplicate fact twice, command then feed, close saves a checkpoint and is idempotent, a wake of a profile without a feed opens nothing. G2 was run with 300 events, not 10,000: every channel append is fsynced and takes about 15 ms on the test host under `-race` (an all-in fsync cost of 150 s for 10,000); the logic does not depend on the count. Still open: the per-profile feed (H7), D7 (the device-side test of `question_asked` end to end), the `question_asked` row in the contract (the schema is generic: only the example was added).
- 2026-12-28 — slice M1 built on `feat/ink-69-migration-m1` (`internal/platform/migrate`, no wiring): path inventory from a grep of every `DataDir` use (table in section D), a pure `Build(Snapshot, Scope)` planner and a thin `Scan`, layout detection (old, new, fresh; mixed, newer, conflict, cross-device and linked `projects/` stop), size and free space for the whole-directory backup, and `DeriveWorld` / `WorldFromLog` for Q13. Nothing moves yet (M3). Open points added as Q16 to Q18 (numbered Q14 to Q16 on the branch, renumbered at the merge).
- 2026-12-28 — H2a and H2b landed together on `feat/ink-69-runtimes`, behaviour unchanged, without H1 (the layout resolver; the on-disk layout does not change in this step). `App`
  now embeds `*HostRuntime` (`host.go`) and `*ProfileRuntime` (`profile.go`), so every field stays reachable as `a.<field>` and no slice file changed. The profile is opened
  through `tenancy.Registry[*ProfileRuntime]` with `profileOpener`; the hub holds the default scope's use for its whole life (never closed as idle) and `App.Close` releases it
  and closes the registry. `profileOpener` refuses any other scope (`errScopeNotServed`) until H3. The agent-profile catalog field `profiles` is now `agentProfiles`.
  Host fields: cfg, version, logger, close state, mux, webMux, health, render, webdavURL, httpURL, share, bearer, sessions, devices, runtime, agentRefs, installer, workspace,
  resume, agentProfiles, skills, scoutVault, stewardVault, hosts, hostsModule, enroll, hostAddr. Profile fields: store, duck, bus, sse, every module, handler and worker
  built on the bus, specstore, workflowLib, scanner, activity, knowledge, orders, steward handler, the outbox, `hostLink`, `branches`, `runtimeNotify`, `sessionBridge`.
  Known gaps, left on purpose: (1) `devices`, `hosts` and `hostsModule` are host fields but are still projected by modules built on the profile bus (they move with the
  instance store, H2c); (2) the `inkModule`, `scoutModule` and `hostsModule` `Deps` are not split yet (same reason); (3) `ProfileRuntime.Close` releases index and store only,
  workers and modules are still stopped by `App.Close` because they reach host parts (moves in H3 with idle close); (4) `Registry.CloseIdle` is not wired (H3, `AGENTINK_PROFILE_IDLE`);
  (5) `workflowLib` still reads `<data>/workflows` (per profile once the layout moves, M3). Package-level mutable state audit: no profile data or cache lives in package
  variables; what exists is read-only tables and process-wide seams (`Now` in `ink/domain`, `inbox/domain`, `agents/domain/mission`; `LookTimeout` in `recordchanges`;
  `ReadTimeout` in `githost`; `AgyHooksPath`), none of which holds a profile's data. Nothing fixed, nothing needed. The two internal test helpers in `export_test.go` build
  `App` through the embedded runtimes; no other test changed.
- 2026-12-28 — Clarify Q14 answered A by the owner and built on `feat/ink-69-followups`: the first start of the feed (no `cursor.json` and an empty channel log) moves every project anchor to the end of its log and announces nothing; devices get the history through `refetch`. The baseline pass saves the cursor even when no project exists yet, so a restart is never a first start again and skips nothing that comes later. A missing file next to a non-empty channel log, a corrupt or wrong-version file and an unknown `channel_head` still rescan (the keys make it safe). Q15 (batch fsync) stays A, later and only if measured; nothing built. The feed tests were made deterministic (progress-based waits, a `settled` wait on the cursor naming the channel head, an `entered` signal on the stalled answerer) after the parent session saw them fail under load with `-race`.
- 2026-12-28 — `internal/app` split, instead of the size exception H1 had added (owner: "extract a subpackage now", chat). The non-test size of `internal/app` was 2999 lines at `8e9603f` (3093 before the `sessionBridge` field went), so the 3150 entry in `sizeExceptions` was removed and the package needed headroom for H3 and H4, which add wiring. Dependency analysis of the candidates: the host and profile runtime types (`host.go`, `profile.go`, 267 lines) are reached by every `App` method, so moving them would need a large exported API or an import cycle; `hosts.go`, `branches.go`, `host_missions.go` and `host_questions.go` are methods on `*App` that read `a.hosts`, `a.dispatch`, `a.missions`, `a.specstore`, so they would need an interface per field and H3 still rewrites them; `knowledge.go` holds two pieces that read nothing from `App`: the auto-enrichment worker (bounded queue, one goroutine, `Close`) and the Steward completer (provider choice, cheapest model). Those moved to `internal/app/knowledgebridge` (`auto.go` 211 lines, `completer.go` 167, tests added first), with a small exported surface: `AutoWorker` (`NewAutoWorker`, `Handle`, `Close`) and `StewardCompleter{Vault, WorkDir}` (also used by the orders completer in `orders.go`). `internal/app` is 2651 non-test lines after the move (from 2999); `knowledge.go` keeps `initKnowledge` and `knowledgeAutoMode`. The `internal/app` entry is gone from `internal/arch/size_test.go`; the new package is far under the ceiling, so it has none. Behaviour unchanged: routes and types goldens untouched, no on-disk change. `profile.go` and `orders.go` changed by one import and one identifier each.
- 2026-12-28 — the owner answered Clarify Q14 (kotwice na końcu, nic nie ogłaszaj), Q15 (batch fsync only if measured), Q16 (a remote-host daemon does not share the hub's data dir), Q17 (`workflows/` moved, not copied), Q18 (whole `hosts/` to `instance/hosts`) and Q19 (split `internal/app` again when it nears 2800 lines): all A, as recommended; the INK-68 Q8 to Q10 answers are in INK-68. H1 differed from the recommendation: the owner chose to extract a subpackage now (done: `internal/app/knowledgebridge`).
- 2026-12-29 — slice H1 built on `feat/ink-69-layout`: `internal/platform/layout`, a pure path and model package (no wiring into `internal/app`; that is H3/H4). `NewInstance(dataDir)`
  gives every instance path (`Dir`, `LayoutFile`, `Journal`, `MigrateLock`, `Hosts`, `Hooks`, `DAV`, `ScoutEquipment`, `Steward`, `Profiles`, `Skills`, `ProjectsDir`, `HubProject`);
  `NewProfile(dataDir, scope)` validates the scope (`tenancy.ErrInvalidScope`) and gives every profile path (`ProfileFile`, `ProjectsDir`, `ProjectDir(slug)` with `ErrInvalidProject`, `DecisionGraph`,
  `BusinessReports`, `Orders`, `Scouts`, `Missions`, `Attachments`, `Activity`, `Workflows`, `SessionDir`, `SessionLog`, `IndexDB`); `Entries()` on both maps each old top-level name to its new
  path. `File{Version}` with `ReadFile` (absent = v1, above 2 = `ErrNewer`, garbage or below 1 = `ErrBadFile`) and `WriteFile` (atomic, through `atomicfile`) model `instance/layout.json`; `BackupDir(dataDir, stamp)`
  is `<data>.backup/<stamp>`, outside the directory it copies. A table test proves every move destination of `migrate.Inventory()` is produced by the resolver and that the resolver
  has no extra entry; file names and `CurrentVersion` are asserted equal to `migrate`'s. `migrate` is untouched (M2 to M4 are in flight elsewhere), so the two share constants by test, not by import;
  M3 may switch to the resolver once it lands. The lint-style proof "no `internal/app` file joins `DataDir` by hand" is deferred to H3, where the call sites move; adding it now would fail on every
  current site. Open point: Q20 (backup location).
- 2026-12-29 — slices M2, M3 and M4 built on `feat/ink-69-migration-m2m4` (`internal/platform/migrate`, `internal/cli/instance`, `cmd/agentinkd/migrate.go`). **M2**: `Lock` (`filelock.Try` on
  `instance/migrate.lock`, `ErrBusy` at once; a two-process test re-executes the test binary), `Journal` (`instance/migration.json`: state `planned`, `backup_done`, `profile_written`, `done`, the moved items, the
  profile ULID, the derived world, the backup with its SHA-256), `WriteBackup` (the **whole** data directory as one gzip tar behind the `Target` port of ADR 0050; no INK-52 backup code exists, so `DirTarget` is the
  minimal local writer: write `.partial`, sync, rename; reads the archive back and checks the SHA-256; the lock, the journal, `inkd.lock` and the socket are left out, and so is an `instance/` directory that holds
  only those, so a rollback can remove what the migration created). **M3**: `Run` takes the lock only when there is work, plans under it, reads the world from the old hub log before anything moves, checks the free
  space at the backup target (unknown counts as no), backs up, renames item by item (source and destination are checked again right before each rename; links move as links; a destination behind a link is
  refused), removes the emptied `projects/` (it stops with `ErrProjectsNotEmpty` if foreign files remain, Q21), writes `profile.json` (`id` ULID, `slug`, `user`, `world`, `home: instance`, `schema_version: 1`) and
  `instance/layout.json` last, then marks the journal `done`. The disk is the truth: a rerun re-plans from it, so a crash between a rename and its journal line costs nothing. Kill-point proof:
  `TestRunKillAtEveryStep` stops the run after every durable step (planned, backup written, backup done, each rename and its journal line, cleanup, profile, layout, done), reruns, compares the whole tree and
  `profile.json` with an uninterrupted run, then runs a third time to see a no-op; `TestRollbackRestoresByteForByte` does the same for rollback at five points. `Rollback` verifies the checksum first (a tampered
  backup leaves the data alone), removes the top-level paths the archive holds plus `users/` and `instance/`, unpacks, and runs only on `--rollback`; after `done` it needs `--force` (Q22). **M4**:
  `agentink-cli instance migrate [--dry-run] [--rollback [--force]] [--backup-dir D]` works offline: it also takes the hub's `inkd.lock`, so a live hub makes it exit 1 ("stop it"); `--dry-run` prints layout, items
  with sizes and states, warnings, the resolved backup path and the free space, writes nothing (not even the backup directory) and exits 1 with "blocked:" on a conflict. The hub hook `migrateLayout` runs under the
  data lock before `app.New`: **built and tested, but `AGENTINK_MIGRATE_ON_START` defaults to `off`**, because `internal/app` still reads the old layout and a migrated directory would look empty to it; H3 and H4
  flip the default (Q23). With it `on` the old layout is migrated (backup first); with `AGENTINK_AUTO_MIGRATE=off` (`--auto-migrate off`) the hub exits 1 naming `agentink-cli instance migrate`; a newer layout,
  a conflict or a failed run also exit 1 and the hub never rolls back. `agentink-cli spec sync --preset` read `<data>/workflows`: it now reads `instance/layout.json` itself (`migrate.LayoutVersion`) and on layout 2
  uses the default profile's `workflows/`; the resolver of H1 replaces this seam and a `--profile` flag follows with the H track.
- 2026-12-29 — owner decision on the backup location (Q20 on the layout branch `feat/ink-69-layout`, not merged here, so its text is not in this file yet): **C**, a `--backup-dir` flag and matching config
  (`AGENTINK_MIGRATE_BACKUP_DIR`, hub flag `--migrate-backup-dir`) whose default is A, beside the data directory: `<data>.backup/<stamp>` (`migrate.BackupDir(dataDir, stamp)`, `BackupParent`; the stamp is
  `20060102T150405Z` UTC, one safe path element; the archive is `premigration.tar.gz` inside it). The flag names the parent, and the backup goes to `<dir>/<stamp>`. A backup dir equal to or inside the data directory
  is refused loudly (`ErrBackupInsideData`) by `Run`, `Preview` (so `--dry-run` too) and `Config.Validate`. `TestBackupDirFormatIsPinned` pins the path format so it can be reconciled with the layout package's
  `BackupDir` at merge (this branch does not import it). The parent should mark Q20 answered C when the layout branch merges. No diagram changes; the caption "default on" in `hostruntime-and-profileruntimes`
  holds only after H3 and H4.
- 2026-12-29 — the owner answered Clarify Q20: **C** (backup location: `--backup-dir` / `AGENTINK_MIGRATE_BACKUP_DIR`, default beside the data directory as `<data>.backup/<stamp>`); built in M2 (`TestBackupDirFormatIsPinned` pins the format shared with `layout.BackupDir`; the two packages are reconciled by that test, not by import). Branches `feat/ink-69-layout` (H1) and `feat/ink-69-migration-m2m4` (M2 to M4) merged; Q21 to Q23 are open.
- 2026-12-29 — slice H2c built on `feat/ink-69-h2c-h3-h4` (`internal/app`, `internal/ink/module`). `HostRuntime` opens the instance's event log (`eventlog.OpenStore(layout.NewInstance(dataDir).Dir())`, the hub project at `instance/projects/hub/events.jsonl`) and a small bus `hostBus`; `App.Close` closes it last. Device events (`adddevice`, `revokedevice` through the new `inkmodule.Deps.DeviceBus`), the `Host*` events (`hostsmodule` bus, the relay-branch reaction, the hostlink reaction) are published on and projected from `hostBus`, so `devices`, `hosts` and `hostsModule` no longer read the profile's bus (the gap of H2a and H2b). `inkmodule` gets `RegisterDeviceProjection` and `RegisterPageProjection`; `RegisterProjections` keeps calling both for its own tests. A restart replays the instance log before the profile log. World selection stays `WorldSelected` on the profile's bus (Q24). The panel's SSE broker still gets instance events (a `hostBus` reaction), so the default profile's stream is unchanged. Test: `TestApp_DevicesLiveInTheInstanceLogAndSurviveRestart` (add and revoke survive a restart, the events are in `instance/projects/hub`, none in the profile's `projects/hub`); the whole of `internal/app` passes unchanged. Not done in this slice: moving the profile log to `users/.../profiles/default` (H3); until H3 an old data directory shows no devices to a hub started without the migration, and the hub refuses an old layout from H3 on.
- 2026-12-29 — slice H3 built on `feat/ink-69-h2c-h3-h4`. **Layout wired**: `HostRuntime.instancePaths` (`layout.Instance`) and `ProfileRuntime.profilePaths` (`layout.Profile`) replace every `filepath.Join(cfg.DataDir, ...)` for a store of the instance or of a profile: the profile's event store and `index.duckdb`, the activity log, knowledge and orders files, scout reports, the workflow library, the render handler's project pages and the mission workspaces (a new `dispatchmission.Options.MissionsDir`, while `DataDir` stays the hub folder that no mission folder may be reported inside); the instance's event log, vaults (`scout-equipment.json`, `steward.json`), `dav/`, `hooks/` and `hosts/`. `TestNoHandJoinedDataDir` parses every non-test file of `internal/app` and fails for a `filepath.Join` that names `DataDir`, with one allow-list entry (`renderCacheDir`, the typst cache). `config` defaults `ProfilesFile` and `SkillsFile` to `instance/profiles.json` and `instance/skills.json`; the CLI's hook state reads `instance/hooks` (`internal/cli/hook`). **The hub never reads the old layout**: `app.New` returns `ErrOldLayout` (naming `agentink-cli instance migrate`) for a directory that has `projects/` and no `instance/layout.json`, refuses a newer layout, and marks a fresh directory as layout 2. **Real opener**: `profileOpener` resolves the scope with `layout.NewProfile`; the default profile gets a `profile.json` on first use (the world it records seeds the selection until the first `WorldSelected` event, Q13: `Selection.Seed`), any other profile must already have a `profile.json` (else `ErrProfileNotFound`, and nothing is created) and, if it has, answers `errProfileNotComposed` because composing a second profile's modules is H5. `layout.ProfileRecord` (read, write, new) is the shared shape of `profile.json`. **Idle close**: `tenancy.Registry.SetBusy` and a closing tombstone (an `Acquire` for a scope that `CloseIdle` is closing waits for the close, then opens a fresh runtime: two DuckDB handles never meet; `Close` also waits for a close in flight); `ProfileRuntime.busy` is "a mission is active or in flight"; `App.SweepIdle` is a ticker (a third of the idle time, 10 ms to 1 minute) run by the `profile-idle` `lifecycleUnit` in `cmd/agentinkd`; `AGENTINK_PROFILE_IDLE` / `--profile-idle` (default 15 minutes, `0` or `off` never; Q6 = A). **DuckDB budget**: `duckindex.OpenWith(..., Limits{MemoryLimit, Threads})` (`SET memory_limit`, `SET threads`; the size is validated as a number and a unit because a SET takes no parameters), `AGENTINK_DUCKDB_MEMORY_LIMIT` (default `512MB`) and `AGENTINK_DUCKDB_THREADS` (default 2); `Index.Setting` proves them in a test. **Fixed on the way**: the instance log (H2c) was opened but `App.Close` did not close it; it now closes last. Tests: the registry's race test (8 goroutines acquire while `CloseIdle(0)` runs 200 times; a stand-in runtime fails if a second is opened before the first is closed), busy never closed, `Close` waits for an idle close, close order (`quiesce`, `workers`, `modules`, `index`, `store`, `instance`), no goroutine left after three more hubs, the sweeper leaves the held default profile alone, a real `ProfileRuntime` through the registry (an active mission keeps it, an idle one closes and reopens with its event), the opener (path, `profile.json`, not found creates nothing, invalid scope, second profile not composed), flags and config. Existing tests moved to the new paths through `profilePath` and `instancePath` helpers (`internal/app`, `internal/cli`, `e2e`). Still not done: the migration default stays `off` until H4 and the G11 and G12 e2e (Q23); `internal/app` is 2877 non-test lines (Q19 asks for a split above 2800), so H4 puts the route classification and the scope gate in a subpackage.
- 2026-12-29 — slice H4 built on `feat/ink-69-h2c-h3-h4`, and the migration default flipped (Q23 = A, read as recommended). **Scope gate**: new package `internal/app/scopegate` holds the route class table (`public`, `host`, `instance`, `profile`: 128 routes, `GET /v1/session` included though it is served before any mux) and `Gate(match, acquire, next)`, which wraps `tenancy.Middleware` (a bad `X-AgentInk-Profile` is `400`), looks up the matched pattern's class and, for a `profile` route, acquires the scope's `ProfileRuntime` for the whole request, so an SSE stream or a long request keeps it out of `CloseIdle`. A missing profile is `404` with no directory created (Q9 = A), a profile that exists but is not composed is `501` (H5), another opener error `503`; a route with no class is served as a profile route (fail closed). `internal/app/scope.go` wires it around `Handler`, `WebHandler` and `ShellHandler` (the remote handler goes through `webRoutes`, so it is gated too); the session hub scopes its own sockets. **Per runtime**: `GET /v1/events` serves the request's runtime's own `SSEBroker` (`serveEvents`) and `/v1/status` counts the request's profile; the literal route patterns are unchanged, so `routes.golden` is byte-identical. **`routes_scope.golden`** lists every route with its class; `TestRoutesScope_Golden` fails for a route with no class and for a class with no route (the route scan skips `scopegate`, which registers nothing). **Limit, stated plainly**: module routes still use the default profile's module instances, because only that profile is composed; H5 composes the second one and mounts a mux per runtime behind this same gate. **Migration fix found by the e2e**: the migrator moves the old hub log to the instance, so the profile had no hub log and `GET /v1/world` lost `selected_at` after a migration; `seedProfileHub` now copies the log to `<profile>/projects/hub` (each side reads only its own event types), and `migrate.Options.AfterStep` (was the unexported `step`) is the exported crash seam the hub e2e uses. **Flip**: `AGENTINK_MIGRATE_ON_START` defaults to `on` (`config.Resolve`; a zero-value `config.Config{}` stays off, so tests never migrate), `AGENTINK_AUTO_MIGRATE=off` still refuses and names `agentink-cli instance migrate`. **G11 and G12 e2e** (`cmd/agentinkd`, temp dirs only): a hub fills a directory through its API (project, question and page, world `edo`, device, orders), the directory is turned into the old layout (profile and instance files moved back to the top, the two hub logs joined, `hub.duckdb`, `render/` and a workflow file added), and the real `run()` is started on it with defaults. Asserted: the same GET responses as a replayed hub on the new layout, every old event id present, `layout.json` and `profile.json` (world from the log), data under `users/owner/profiles/default` and `instance/`, a backup that verifies against its journal checksum, a second start that changes nothing and makes no second backup, a migration interrupted after `moved:orders.json` that converges on restart, and `--auto-migrate off` refusing without changing the directory. No real data directory was read, copied or migrated, and no dry run against one was made. `internal/app` is 2932 non-test lines (ceiling 3000); the next change to it should extract a subpackage (Q19). The `hostruntime-and-profileruntimes` diagram needs regenerating (not touched here).
- 2026-12-29 — slice H5 built on `feat/ink-69-h5-h6-h7` (ADR 0072). **`internal/accounts`**: `Create(user, slug, world)` (slug rule of `tenancy`, so `../x`, `a/b`, `.`, upper case and 65 characters are refused; duplicates, archived ones included, are `ErrExists`; an unknown world is `ErrUnknownWorld`; one creator at a time; the record is written atomically, so a crash leaves a directory with no `profile.json`, which is not a profile), `List(user)` (sorted, skips non-profiles) and `Archive` (`archived_at` in `profile.json`, an additive field; the default profile cannot be archived; an archived profile opens as `404`). No user records and no user routes: the user is the scope's. **Routes**: `GET` and `POST /v1/profiles` (package `internal/app/profilesapi`, class `instance`, on the socket and the web handler, the body can never name a user); new types `Profile`, `ProfileList`, `CreateProfileRequest`; `routes.golden` and `routes_scope.golden` changed only by those two routes, `types.golden.json` only by the three types. **Composer**: `profileOpener` takes a composer for any scope but the default; `HostRuntime.composeProfile` builds `&App{HostRuntime: host, ProfileRuntime: p}` and runs the same `composeModules` and `wire` as the default profile with the instance's parts skipped for it (`isDefault()`: the WebDAV share, the machine link and relay branches, the device projection, the instance replay, the instance-to-SSE reaction, the session doorbell, the Obsidian backup, the rendering verdict, the rex runner), then registers the module routes on `ProfileRuntime.pmux` and `pwebMux`; `muxOf` picks them after the gate acquired the runtime, so the removed H4 limit ("module routes are bound to the default profile") is gone. A composed profile starts the specs watcher and `dispatch.Restore()` itself and tears itself down (streams, workers, modules, then index and store) on an idle close or hub close (`composed.teardown`, once). `workspace`, `installer` and `resume` moved from `HostRuntime` to `ProfileRuntime` (Q25). **Instance events**: only the default profile's SSE broker has the `hostBus` reaction, so devices and machines never appear on another profile's stream (Q26). **Tests**: the isolation suite (G9: two profiles, every parameterless profile GET of the scope golden requested as each profile and as the default one, on the socket and the web handler, no foreign mark in any body, with a check that the sweep saw its own data on projects, inbox, orders and specs; worlds per profile; SSE streams that do not cross; each profile's logs hold only its own events; a header with `../`, `/`, `.`, upper case or 65 characters is `400`, a valid name of no profile is `404` and creates nothing; restart keeps both), `TestComposedProfile_*` (every profile route is in the runtime's own mux, no module instance or store is shared with the default profile, an idle close stops it and a reopen shows its data, an archived profile is `404`), `accounts` unit tests (duplicates, traversal, concurrent creates, archive). **Size**: `internal/app` reached 3175 non-test lines with the composer, so cohesive parts left it (no exception): `decisionsapi` (the two analytics routes), `knowledgebridge.OrdersCompleter`, `specbridge.Questions`, `hookfiles` (the AGENTINK_BIN lookup and the hook-file writer), `layout.Ensure`; it is 2923 lines now. Not built, stated: a composed profile has no machine link, relay branches, WebDAV share, sync-folder watcher or Obsidian backup (Q27); `agentRefs` stays shared (mission ULIDs are unique). The `hostruntime-and-profileruntimes` diagram should show the composed shell and the mux per runtime (not touched here).
- 2026-12-29 — slice H6 built on `feat/ink-69-h5-h6-h7`. **Scope on the token**: `DeviceAdded` gains the additive field `scope {user, profile}` (`api.DeviceScope`, also on `api.Device` and `AddDeviceRequest`); an event without it replays as the default scope for a `client` and no scope for a reader (a reader with a scope is `400`, `ErrBadScope`), a scope is made of slugs and a client is bound only to a profile that exists and is not archived (`404`, `ErrNoSuchProfile`, checked through `accounts.Exists`). **Binding**: `httpapi.Bearer` takes `WithBinder`; the app's binder puts `tenancy.WithBoundScope` in the context right after the token is read, so `tenancy.Middleware` (inside the gate, after the bearer) sees a *bound* scope: no header is the token's profile, the same header is accepted, any other valid profile is `403` (`tenancy.ErrScopeBound`), a non-slug is `400`. `X-AgentInk-Profile` can therefore never widen a token; the user cannot be named at all. Legacy tokens are bound to `owner/default` (Q29 = A, read as recommended) and so refuse another profile. **Channel**: `hello.profile` that differs from a bound token's profile ends with `bye unauthorized` (a local, unbound socket keeps `protocol_error`); an upgrade request with another profile header is `403` before the upgrade; the session hub's command effect is per scope (`session.Answer.Scope`, `Hub.effectFor`) and the app's `channelAnswerer` confirms in the inbox of the profile whose socket sent the command, acquired through the registry, so an answer from a token of alpha can never land in the default profile (a hole this slice would otherwise have opened between H6 and H7). **Revocation** stays host-level: the device registry is the instance's and `OnRevoked` closes the device's sockets whatever their profile. **Remote listener**: `GET /v1/profiles` shows a bound token its own profile only, `POST /v1/profiles` is behind the launch guard (refused for remote requests). **CLI**: `agentink-cli device add <name> --kind client --tenant-profile <p> [--user <u>]` (`--profile` is the older *device* profile and keeps its meaning, Q28); `device list` shows the scope. **Bug found while testing** (fixed in this slice, was introduced by H5): composing a second profile assigned `HostRuntime.devices` from its own empty ink module, replacing the instance's device registry; now only the default shell assigns it (`TestTokens_OpeningAProfileKeepsTheDeviceRegistry`). **Tests**: `tenancy` (bound scope table), `ink/domain` (replay of a legacy event, scope validation), `adddevice` (profile must exist), `internal/app/profile_token_test.go` (token of A on every parameterless profile GET with B's header is `403`; routes of its own profile; the other direction; legacy token; profile list and creation; channel: `bye unauthorized` for B's hello, an answer lands in A's inbox, an upgrade with B's header is `403`, revoke ends the socket with `bye revoked`), and the CLI. `routes.golden` and `routes_scope.golden` are unchanged; `types.golden.json` changed only by the `scope` fields of `Device` and `AddDeviceRequest`. Open: Q28 (flag name), Q29 (legacy binding).
- 2026-12-29 — slice H7 built on `feat/ink-69-h5-h6-h7`. **Hold per scope**: `session.Config.Hold(ctx, scope)` acquires the app's `ProfileRuntime` for the scope (through the registry, so an unknown or archived profile is `session.ErrNoProfile` and the channel's upgrade is `404` before any session directory exists, Q30 = A) and keeps it for the whole life of the profile's session runtime and for each socket. `Hub.CloseIdle(maxIdle)` closes the session runtimes that no socket and no pass use (saving the cursor, then releasing the hold); `App.SweepIdle` calls it right before the profile registry's own `CloseIdle`, so a profile with no open channel goes idle and a profile with an open socket never does (the H3 invariant for sockets, Q31 = A). **Feed per profile**: `HostRuntime.feeds` maps the scope of every open profile to its event store (filled by `trackFeed` when the profile is built, cleared first thing in `ProfileRuntime.Close`); `Config.Feed(scope)` is a lookup in it, never an acquire, because `Wake` runs inside the profile's own open where an acquire would wait for itself. `wireReactors` lost its `isDefault()` guard: every shell registers its own `session.feed.doorbell` reaction on its own bus, calls `hub.Wake(its scope)`, and rings once at open, so a profile that was closed catches up from its durable `session/cursor.json` as soon as it is back. `AGENTINK_SESSION_BRIDGE=on` therefore works per profile (off, the default for a zero-value config: no feed goroutine, no cursor file in any profile). `SessionHub` and the revoke hook moved from `App` to `HostRuntime` (`session_host.go`), so a composed shell shares the one hub instead of building another. **Extractions to stay under the 3000-line ceiling (no size exception)**: `internal/app/sessionanswer` (the channel's answerer, formerly `channelAnswerer`), `internal/app/health` (the `/healthz` dependency checks), `session.WithRoute` (the `/v1/session` splitter). **Tests**: `profile_feed_test.go` (two profiles, two bound devices each: alpha's question and answer reach `a1` and `a2` and never `b1` or `b2`, and the other way round, the two channel logs share no question id, and after a restart each profile continues from its own cursor: `answer_recorded` counts 2 and 1, nothing announced twice; a channel for a profile that does not exist is `404` and makes no directory), `session_idle_test.go` (a profile with an open channel socket survives `closeIdleSessions(0)` plus `CloseIdle(0)` twice while a profile without one is closed; the closed profile announces a question asked after its reopening from the durable cursor, without a socket). `routes.golden`, `routes_scope.golden` and `types.golden.json` are unchanged by H7. Not done here: the diagram `hostruntime-and-profileruntimes` should show the composed shell, the mux per runtime (H5) and the feed table and hold (H7); diagrams were not touched, as instructed. Open: Q30, Q31.
