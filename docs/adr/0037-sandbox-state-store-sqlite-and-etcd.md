# 0037 — Sandbox control-plane state: a `StateStore` port with SQLite (default) and etcd adapters

- **Status:** proposed
- **Date:** 2026-12-23
- **Spec:** [INK-50](../specs/INK-50-universal-sandbox-manager.md)
- **Builds on:** ADR 0035, ADR 0005 (files first), ADR 0012 (disposable DuckDB index), ADR 0043 (named profiles)
- **Architecture:** [`sandboxes.md`](../architecture/sandboxes.md)

## Context

The owner's architecture draft gives the sandbox controller a *local state store* with one contract
(commit intent and operations, claim work, observe changes, recover) and two deployment profiles: a local
**etcd** service, or an **embedded DuckDB** file for a single process (its "profile B"). The owner decided
that everything runs in `agentink-service` (no `sandboxd`), that etcd would be a new service to install,
run and back up, and that an embedded SQLite database is acceptable in its place.

`hub.duckdb` cannot hold this state: it is a disposable index rebuilt on every start and deleted when stale
(ADR 0012), while sandbox state (intent, reservation, external id, ownership proof, epoch, idempotency,
operations, pending events) must survive restarts, because losing it can leak or duplicate a running
sandbox.

## Decision

**Two adapters in release 1, one port.** The control plane gets a `StateStore` port with two adapters:
**SQLite** (default, embedded, no extra service) and **etcd** (the Kubernetes choice, an external local
service the operator runs). The owner chose to ship both. The operator picks exactly one per hub with
`--sandbox-store sqlite|etcd` (and `AGENTINK_SANDBOX_STORE`); it is never a template or request parameter,
and there is no automatic fallback from one to the other, because an empty second store could duplicate
running sandboxes. Changing the store means draining mutations, copying the durable records with their ids,
versions and epochs, invalidating old leases and reconciling inventory with the engines before allocations
resume (the draft's "change of profile" procedure). Items 1 to 7 describe SQLite; the etcd adapter is item 9.

0. **Scope: the sandbox control plane only.** The design follows the Kubernetes control plane: a desired
   state is written to a store, controllers reconcile observed state toward it, and the store is the
   control plane's own (etcd's role). `sandboxes.sqlite` is therefore private to `internal/sandboxes`: no
   other context opens, reads or writes it, and the rest of AgentInk neither moves into it nor depends on its
   schema. Other contexts keep using the event log and files (ADR 0005) and see sandboxes only through the
   `SandboxService` port, the API and the published `sandbox.*` events.

1. **Profile B of the draft, on SQLite.** One database file, `sandboxes.sqlite`, in the profile's data
   directory (ADR 0043), opened for writing only by the `agentink-service` of that profile (the profile
   data lock already guarantees one hub per profile). The API handlers and the controller share the
   process, so coordination is a single transaction, as in the draft.
2. **Driver:** `modernc.org/sqlite`, pure Go, through `database/sql`, so the service keeps cross-compiling
   for the installers without a C toolchain for this dependency. DSN options: `_journal_mode=WAL`,
   `_busy_timeout`, `_foreign_keys=1`, `_txlock=immediate`; times stored as UTC integers. One writer
   connection (`SetMaxOpenConns(1)` on the write handle) and a small read pool. `StrictPragmas` is
   enabled and no DSN part comes from user input. ACKNOWLEDGMENTS.md gets the licence entry when the
   dependency is added.
3. **The `StateStore` port stays in the domain** with the draft's operations and meaning:
   `CommitIntent` (target, idempotency key, reservation, operation and pending event in one transaction),
   `ClaimWork` (returns a `runtimeEpoch`), `CommitObservation` (rejects a stale epoch or generation),
   `ListPending` and `ObserveChanges` (rebuild the queue; in-process notification after commit, plus a
   periodic scan and a scan at start), `ConfirmRemoval` (the reservation is released only after the absence
   of the right resource is confirmed). Row versions give `resourceVersion` and ETags.
4. **Durable versus expiring.** Catalog revisions, sandbox target and state, `expiresAt`, reservation,
   external id, ownership proof, epoch, idempotency keys, operations and pending events are rows. Runner
   presence and controller leases are timestamped rows that are expected to lapse; a lapse never deletes a
   durable row.
5. **Events.** Public `sandbox.*` events are written to an **outbox table in the same transaction** as the
   state change, then published to the hub event log and SSE by a relay; publication can repeat and
   consumers deduplicate by `eventId`. The hub event log therefore still carries the history the UI and
   Activity view read, and the database is the state of record for the controller.
6. **Schema management.** Numbered, forward-only migrations embedded in the binary and applied at start in
   one transaction; a database newer than the binary is refused with a loud error, never opened.
7. **Backup and profiles.** The file belongs to the profile: `agentink-cli profile import` and the profile
   backup copy it with its `-wal` and `-shm` files only through SQLite's backup API or when the hub is
   stopped. It is not the disposable DuckDB index and is never deleted automatically.
8. **DuckDB is not used.** The draft's store scenarios (interrupt after intent write, stale
   epoch, lost notification, unavailable store, offline runner) are kept as conformance tests against the
   SQLite adapter. An unavailable store stops new allocations; there is no automatic fallback store.

9. **The etcd adapter** (`go.etcd.io/etcd/client/v3`, a new dependency with its own licence entry) follows
   the draft: writes are transactions comparing revisions with uniqueness and reservation checks; reads
   take a consistent revision R and watch from R+1, and after compaction the adapter re-reads and resumes;
   runner presence and the controller's ownership use **leases**, and durable records are **never** attached
   to a lease because its expiry deletes the keys. The outbox is a key range written in the same
   transaction. The service is local, with a persistent data directory and a loopback or mTLS endpoint
   taken from configuration (endpoints and credentials by reference, never in events or logs); a single
   member does not survive its own loss, so backup is the operator's job. AgentInk does not install,
   start or upgrade etcd; `agentink-cli sandbox store check` reports reachability and version, and
   `cfg.Validate()` refuses `--sandbox-store etcd` without endpoints.

Alternatives considered: etcd as the only store (an external service to install and back up for every
profile and desktop install; kept as the second adapter instead); SQLite as the only store (no path to the
Kubernetes-style store or to several hubs); a durable DuckDB file (a second,
conflicting role for DuckDB, a single-writer analytics engine, against ADR 0012); the hub event log as the
only store (no row versions, uniqueness or atomic reservation without building them, and an append-only
file is a poor queue of pending work).

## Consequences

- Two new Go dependencies (SQLite driver, etcd client) and one new durable file per profile on the default
  path; no new process, and the etcd service only for operators who choose it.
- Every behaviour of the port is proven twice: the conformance suite runs against both adapters.
- Atomic intent, reservation and pending event come for free from a transaction.
- The sandbox history exists twice (rows and published events); the outbox keeps them consistent.
- Moving between stores is an explicit, drained migration, never an automatic failover.
- A shared store for several hubs would be a third adapter or a different etcd topology, with its own ADR.
