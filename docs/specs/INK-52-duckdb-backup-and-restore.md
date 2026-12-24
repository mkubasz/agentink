---
id: INK-52
title: Back up and restore the hub's data, with DuckDB, from the CLI and the web client
step: analyst
status: todo
mode: session
level: high
branch: docs/duckdb-backup
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-52, area/platform, area/data]
---
<!-- spec-card -->

# INK-52 — Back up and restore the hub's data, with DuckDB, from the CLI and the web client

## Summary
Give the owner a way to **back up** the hub's data, including the DuckDB database, and **restore** it, from
`agentink-cli backup ...` and from a "Backups" view in the web client. A backup can be written to up to
three **targets** at once: **local** (the default), **SFTP** (a NAS or disk array) and **S3** (an
S3-compatible cluster). Each target has its own settings. The settings live in a **YAML file** that is the
source of truth and are mirrored in the database; secrets are never written to either, only **references**
that a password manager resolves. Decisions: [ADR 0050](../adr/0050-hub-backup-targets-and-restore.md)
(what a backup is, targets, the restore procedure, dependencies) and
[ADR 0051](../adr/0051-backup-settings-in-yaml-and-secret-references.md) (settings file, database mirror,
secret references, password-manager port). Architecture: [`backup.md`](../architecture/backup.md). Amends
[ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) (the DuckDB index is rebuilt on
every start; a restore must be able to take its place once) and builds on
[ADR 0019](../adr/0019-knowledge-base-duckpgq-decision-graph-and-session-resume.md) (the durable decision graph
and the DuckPGQ property graph). Section "Constraints from ADR 0012 and ADR 0019" lists what each rule means for this spec.

## Why
The hub keeps its truth in files under `<data>` (`events.jsonl`, `decision-graph.jsonl`,
`business-reports.jsonl`, `steward.json`, the Scout equipment vault, pages) and in the repositories' specs and
plans. `hub.duckdb` is a **disposable index**: `internal/platform/duckindex/duckindex.go:116` drops and recreates it on
every start, and `removeDBFiles` deletes the file. So there is nothing today that protects the owner's data
against a lost disk, and a copied `hub.duckdb` would be thrown away at the next start. The owner wants backup
and restore as a managed feature with a place to put the copies that survives the machine (a NAS or an S3
cluster), chosen and configured by the owner, with the credentials kept in a password manager.

## What
1. **A backup set.** One backup is one directory of files plus a `manifest.json` (id, time, hub version,
   DuckDB version, file list with sha256 and size, which parts it holds). It holds the durable files of
   `<data>`, a copy of the backup settings (secret references only), and an **export of the DuckDB index**
   (the base tables as Parquet, portable across DuckDB versions; the property graph is not exported). Which parts go in is decided by Clarify
   Q1; the recommended answer is all three.
2. **Three targets, any subset, one default.** `local` (a directory, default `<data>/backups`), `sftp`
   (host, port, user, remote directory, key or password, pinned host key) and `s3` (endpoint, region, bucket,
   prefix, path-style flag, access key and secret key). A run writes to every **enabled** target; local is
   enabled by default; the owner may enable one, two or all three. Each target keeps its own **retention**
   (keep the last N sets, optionally for D days) and reports its own result, so one failing target does not
   fail the others.
3. **Settings in a YAML file and in the database.** `<data>/backup.yaml` (mode `0600`, atomic writes) is the
   source of truth, so a restore on an empty machine can start from it. The same settings are mirrored in
   DuckDB tables (`backup_targets`, `backup_runs`) so the panel can query them; the mirror is rebuilt from the
   file and from `<data>/backup-history.jsonl` at start. A copy of the YAML travels inside every backup set.
4. **Secrets are references.** A value such as a password or an access key is written as `secret:<scheme>:<name>`
   (`env:`, `file:` and a reserved `pm:` for the password manager). A `SecretResolver` port resolves it at
   the moment of use; the resolved value is never logged, stored in YAML, the database, events or a backup.
   The password-manager adapter is chosen in Clarify Q2.
5. **Restore, safely.** `restore` takes a backup id and a target, verifies the manifest and every checksum,
   takes a **safety backup of the current state** to the local target, then **stages** the restore. The hub
   applies a staged restore **before the index opens at the next start** (files replaced, index imported from
   the export or rebuilt), so the single-writer DuckDB is never swapped under a running hub. The panel and
   the CLI offer "restore and restart". A restore never starts without an explicit confirmation naming the
   backup.
6. **CLI.** `agentink-cli backup run [--target T ...]`, `backup list [--target T]`, `backup verify <id>`,
   `backup restore <id> [--target T] [--yes]`, `backup config show|set|validate`, `backup status`. The CLI
   never links DuckDB (ADR 0012's arch test); it calls the hub's HTTP API.
7. **Web client.** A "Backups" view in the panel: one card per target (enabled, last result, size, next run,
   test connection), the settings form (secret fields take a reference, not a value), "Back up now", the
   history list with verify, and a restore dialog with a typed confirmation. No `innerHTML`, strict CSP kept
   as it is; new SSE event types are registered in `sse-worker.js` and `realtime.js`.
8. **Where it runs.** Inside `agentinkd` (the only process that links DuckDB), as a new bounded context
   `internal/backups` with one slice per use case, a `Target` port and three adapters
   (`internal/backups/target/{local,sftp,s3}`), reusing `internal/platform`. Live external side-effects
   register through `bus.React` on a bounded worker, default off on a zero-value config (CLAUDE.md).
9. **Kubernetes.** In the `agentink-web` cluster mode ([ADR 0046](../adr/0046-agentink-web-is-the-kubernetes-web-application.md)) the
   `local` target is a path on the pod's volume and S3 is the normal target; the settings file lives on the
   same volume. Nothing else changes.
10. **A clean schema, always recoverable.** Today the schema is code: 16 tables in `indexTables` (`internal/platform/duckindex/schema.go`), built by
    `buildSchemaSQL()`, with no version number and no migrations, because the index is disposable. This spec keeps that
    and adds what a restore needs: a **schema fingerprint** (sha256 of the DDL) and a **schema description** (tables,
    columns, types) that `duckindex` can report; both go in the manifest of every set together with a `schema.sql`
    snapshot and per-table row counts. A **clean database** is the DDL applied to an empty file, never something
    read back from a backup. The CLI and the panel can show the schema (`agentink-cli db schema show`), check the live
    database against the DDL for drift (`db schema verify`) and **reset the index to a clean schema**
    (`db reset --yes`, staged and applied before the index opens, like a restore). Details: ADR 0050 decision 7.

## Constraints from ADR 0012 and ADR 0019
Both ADRs govern the DuckDB index, so each of their rules either shapes this feature or is kept as it is.

| Rule (source) | What it means here |
|---|---|
| `hub.duckdb` is a **disposable, single-writer index** inside `agentinkd`, mode `0600`; files (`events.jsonl`, the repos' specs and plans) are the sole durable truth (ADR 0012 decision 2) | The backup set is built from the files; the index travels only as an export, and a restore can always fall back to a rebuild. The index is never the only copy of anything. |
| The index is **dropped and recreated on every start**, and recreated on corruption (ADR 0012; `duckindex.go:116`, `removeDBFiles`) | A copied file is useless; a restore must be applied **before** the index opens (ADR 0050). A corrupt index needs no restore, only the existing rebuild. |
| **Single writer**, closed synchronously in `App.Close()`; on a query error the hub falls back to in-memory projections (ADR 0012) | The snapshot takes the index mutex for `CHECKPOINT` and the export only. If the export fails the run records the part as missing, keeps the other parts and the hub keeps serving; a backup never takes the hub down. |
| `agentink-cli` and `internal/platform/{api,client,config}` must **not import `duckindex`** (arch test, ADR 0012; ADR 0019) | The CLI calls the hub API; the request and response types live in `internal/platform/api/types.go` with no DuckDB import. The arch test stays and gets a case for the new context. |
| **Durable decision graph** `<data>/decision-graph.jsonl` (`0600`) is materialised into `decision_enrichments`, `decision_group_tags`, `group_tag_nodes`, `decision_components`, `component_nodes` and `decision_edges` (ADR 0019); `business-reports.jsonl` (`0600`) is durable too | These two files are in every set. They are the costly ones: the enrichments come from a cheap-model batch classifier (a provider call), so they are not reproducible for free or identically. The tables built from them are derived and are rebuilt after a restore. |
| The **property graph** `decision_graph` is created with DuckPGQ when the extension is already installed, with `LOAD duckpgq;` and a separate `SET active_grammar_extensions = ['duckpgq'];` (ADR 0019); otherwise queries fall back to SQL CTEs | The export covers **tables only**; the property graph is never exported and is **recreated after import** by the existing open path. A restore on a host without DuckPGQ works and uses the CTE fallback. Whether `EXPORT DATABASE` copes with a property graph is unproven, so phase 4 starts with a spike: drop the graph before exporting, or `COPY` each base table to Parquet. The spec prefers the per-table `COPY`. |
| Tests **never need the network**; DuckPGQ install is opt-in and behind `httpapi.LocalLaunchGuard` on TCP (ADR 0019) | SFTP and S3 adapters are tested against local servers started by the test, and are **off on a zero-value `config.Config{}`**. Remote targets are off until the owner enables them. |
| The loopback listener enforces **Host validation, `Sec-Fetch-Site`/`Origin` checks and `Content-Type: application/json` on mutations**; some routes are Unix-socket only (ADR 0012 decision 4) | `PUT /v1/backup/config`, `POST /v1/backup/runs` and `POST /v1/backup/restore` sit behind `LocalLaunchGuard` on TCP, like the DuckPGQ install; read routes use the normal guards. The restore route is the most sensitive and requires the typed confirmation in the body. |
| Strict CSP and **no `innerHTML`** in the panel (ADR 0012, ADR 0019) | The Backups view is pure DOM; the CSP is not relaxed for it. |
| **Replay on start and `bus.React` for live side-effects** (ADR 0012 decision 5; CLAUDE.md) | A restore replaces `events.jsonl` before the bus starts, so the replay re-projects the restored state and no live reactor (Obsidian backup, `deliveranswer`) fires for it. Backup runs themselves register via `bus.React`, bounded and default off in tests. |
| `internal/specflow/obsidianbackup` already backs up **specs to the Obsidian vault**, best-effort and non-blocking (ADR 0012 decision 5) | A different feature with a similar name: it is not replaced and not part of a set. Docs and the CLI say "backup" for this feature and "Obsidian mirror" for the old one. |
| Repositories' specs and plans are truth **in git**, and the index reads them from the registered repos (ADR 0012) | They are not in a set. After a restore the hub re-reads them from the working trees, so the specs table reflects the repos as they are, not as they were. |

Consequence for the decisions: ADR 0050 keeps the index export optional (the set is complete without it), and
ADR 0012 is amended in one place only: the start path imports a staged export or rebuilds, instead of always
deleting. ADR 0019 is not amended; its tables and the property graph are recreated by the code it describes.

## Out of scope
- Backing up the repositories themselves (git is their backup) or the sandbox state store (INK-50 keeps its
  own SQLite or etcd; a later spec can add it as another part of a set).
- Incremental or deduplicated backups; the first version writes whole sets.
- Point-in-time recovery, and live replication.
- Choosing a DuckDB major upgrade; the Parquet export only keeps a backup readable across versions.
- A graphical editor for the YAML beyond the settings form.

## Clarify
One round. The recommended answer is first. The owner answers in the panel Inbox; unanswered questions use
the recommended answer and the assumption is recorded in the Log.

### Q1. What does a backup contain?
- **A. The durable files, the settings copy and a Parquet export of the DuckDB index (recommended).** Truthful
  about ADR 0012 (the index can be rebuilt, the files cannot), small, and a restore can skip the rebuild.
- B. Only a copy of `hub.duckdb`. Simple, but the file is thrown away at the next start and is tied to one
  DuckDB version, so it would not protect anything.
- C. Make DuckDB a durable store and back that up. Amends ADR 0012 deeply and moves the truth out of the
  files; not recommended.

### Q2. Which password manager does the `pm:` reference use?
- **A. Ship `env:` and `file:` now, reserve `pm:`, and choose the manager when the owner decides
  (recommended).** The port and the YAML shape are final; only an adapter is added later.
- B. Bitwarden CLI (`bw`).
- C. 1Password CLI (`op`).
- D. `pass` (GPG) or KeePassXC.

### Q3. Encrypt the backup sets?
- **A. Optional client-side encryption (age, a passphrase or key from the password manager), on by default for
  `sftp` and `s3`, off by default for `local` (recommended).**
- B. Never; rely on the target's own protection and the transport.
- C. Always, for every target, including local.

### Q4. When do backups run?
- **A. On demand, plus an optional schedule (off by default); retention defaults to the last 7 sets
  (recommended).**
- B. On demand only.
- C. A schedule that is on by default for the local target (daily).

### Q5. How is a restore applied?
- **A. Staged, applied before the index opens at the next start, with "restore and restart" in the panel and
  the CLI (recommended).**
- B. Live swap while the hub runs (needs the index to stop and reopen; riskier with a single-writer DuckDB).

### Q6. Which libraries?
- **A. `pkg/sftp` with `golang.org/x/crypto/ssh` for SFTP, `minio-go` for S3, `gopkg.in/yaml.v3` for the file
  (recommended).** Each needs the licence entry in `ACKNOWLEDGMENTS.md` at implementation.
- B. `aws-sdk-go-v2` for S3 instead of `minio-go` (bigger, official).

### Q7. How is the schema versioned?
- **A. A fingerprint (sha256 of the DDL) plus the column description, no version number and no migrations
  (recommended).** The index is disposable, so a set from another schema imports the tables whose columns match and
  the rest are rebuilt from the files.
- B. An explicit integer `schema_version` in a table, bumped by hand, with migrations. More to maintain, and it
  contradicts ADR 0012's "drop and recreate".

## Plan
Test first, one slice at a time; every phase ends with `just gate`, and `just e2e` at the end of the last one.
- [ ] **0. Documents.** This spec, ADR 0050 and 0051, `docs/architecture/backup.md`, rows in `docs/adr/README.md`.
- [ ] **1. Contracts.** `contracts/backups/{http,config,manifest,events}/v1` JSON schemas with valid and
  invalid examples; the YAML shape validated against the config schema (ADR 0008 style).
- [ ] **2. Domain.** `internal/backups/domain`: pure `Decide*`/`Apply` for run and restore states, retention
  planning, manifest building and verification; the ports `Target`, `SecretResolver`, `Snapshotter`,
  `Clock`; an in-memory `Target` and a fake `Snapshotter`.
- [ ] **2b. Schema.** In `duckindex`: `SchemaInfo()` (fingerprint, tables, columns, types, row counts) and a check of
  the live database against `buildSchemaSQL()`; the API types in `internal/platform/api/types.go`. Tests: a clean file
  gets exactly the DDL; a dropped column or table is reported as drift; the fingerprint changes when a `ddl` changes.
- [ ] **3. Settings and secrets.** The YAML store (atomic, `0600`, validation with loud boot errors), the
  database mirror, `env:` and `file:` resolvers; a test that no resolved secret reaches a log, an event, the
  YAML or the mirror.
- [ ] **4. Local target and the backup run.** First a spike: does `EXPORT DATABASE` work with the DuckPGQ property
  graph, or is a per-table `COPY ... TO` Parquet needed (preferred); the answer is recorded in ADR 0050. Then the
  snapshotter (`CHECKPOINT` and the export under the
  index mutex, the durable files copied with their checksums), the local adapter, the run slice, retention.
- [ ] **5. Restore.** Verify, create the clean schema from the DDL, import the compatible tables, rebuild the rest,
  recreate the property graph, check row counts against the manifest, safety backup, staging, apply-before-index-open at start (amends the start
  path in `duckindex`), rollback on a failed apply; a crash test between staging and apply.
- [ ] **6. SFTP and S3 adapters.** Conformance suite shared with the local adapter; SFTP against a test
  server, S3 against a local S3-compatible server in the test; host key pinning and TLS verification tests.
- [ ] **7. API, CLI and SSE.** The `/v1/backup/...` routes, `agentink-cli backup ...` and `agentink-cli db schema show|verify`, `db reset --yes`, hub events, the
  scheduler as a managed `lifecycleUnit`.
- [ ] **8. Web client.** The Backups view, the settings form, the restore dialog; JS mocks derived from
  `internal/platform/api/types.go`; SSE events registered in both files.
- [ ] **9. Close.** `just gate`, `just race`, `just e2e`, a live backup to each target and a restore on an
  empty data directory, the ADRs to accepted.

## Gate rows
| Case | Expected |
|---|---|
| Back up with only `local` enabled | One set under the configured directory; `manifest.json` lists every file with a sha256; `verify` passes |
| Enable two or three targets | Every enabled target gets the set; a failing target is reported alone and the others succeed |
| Retention | After N+1 runs a target holds N sets; the others are unaffected |
| Restore on an empty data directory from each target | The hub starts with the same events, decision graph, reports and settings; the index equals a fresh rebuild |
| Restore of a tampered set (one byte changed) | Refused at verification; nothing staged; the current data is untouched |
| Restore while the hub runs | Staged only; applied at the next start; a safety backup of the previous state exists |
| Crash between staging and applying | The next start applies it once, or leaves the old data intact; never half of each |
| Clean schema | A new data directory gets an index whose schema equals `buildSchemaSQL()` (fingerprint equal); `db schema verify` reports no drift; `db reset --yes` returns a populated index to that schema and the hub rebuilds the data from the files |
| Schema drift | A live index with a dropped column or table is reported by `db schema verify` with the table and column named |
| Restore from an older schema | A set whose manifest fingerprint differs imports the tables with matching columns, rebuilds the others from the files, and ends with the current schema; nothing is created from the Parquet's own types |
| Row counts | After an import every table's row count equals the manifest's, or the table is rebuilt and the run says so |
| Index parts | After a restore the property graph is recreated; on a host without DuckPGQ the CTE fallback answers the same queries; a failed export leaves the other parts in the set and the hub running |
| Decision graph | `decision-graph.jsonl` and `business-reports.jsonl` are in every set with mode `0600` and the same content after a restore |
| Corrupt `hub.duckdb` | Still rebuilt at start without a restore; a restore is not needed for it |
| Offline tests | No test of this feature touches the network; the SFTP and S3 adapters are off on a zero-value config |
| Secrets | No password, key or token appears in `backup.yaml`, the database mirror, events, logs, API responses or a set |
| SFTP host key changes | The run fails with a clear error; no silent trust |
| `agentink-cli` binary | Still links no DuckDB (the arch test passes, with a case for the new context) |
| TCP guards | The config, run and restore routes refuse a request without the local-launch guard on the TCP listener |
| Web client | Strict CSP unchanged; no `innerHTML`; the restore needs the typed confirmation; the new SSE events arrive |

## Log
- 2026-12-24 — opened from the owner's request: manage the DuckDB database from the CLI and the web client,
  with backup and restore; a default local target and up to three targets (local, SFTP on a disk array, S3 on a
  cluster) each with its own settings; the settings in the database and in a file (YAML for now) so a restore
  works; the file to be integrated with a password manager. Found that `hub.duckdb` is a disposable index
  (ADR 0012, `duckindex.go:116`), so the spec backs up the durable files and an export of the index (Q1).
- 2026-12-24 — the owner added that recreating the schema of a clean database is important. Found that the schema is
  code (16 tables, `buildSchemaSQL()`), with no version and no migrations; added item 10, Q7, the plan item 2b,
  four Gate rows and ADR 0050 decision 7: fingerprint and description in the manifest, a `schema.sql` snapshot,
  tables created from the DDL and never from the Parquet's types, `db schema show|verify` and `db reset`.
- 2026-12-24 — at the owner's request, read ADR 0012 and ADR 0019 against the design and added the section
  "Constraints from ADR 0012 and ADR 0019": the enrichments in `decision-graph.jsonl` are the costly durable data;
  the DuckPGQ property graph is recreated, not exported (phase 4 spike); the new routes sit behind
  `LocalLaunchGuard`; tests stay offline; `obsidianbackup` is a different feature and is kept.
