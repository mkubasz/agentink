---
id: INK-52
title: Back up and restore the hub's data, with DuckDB, from the CLI and the web client
step: analyst
status: todo
mode: session
level: high
branch: feat/ink-52-backup
repo: agentink
created: 2026-12-24
updated: 2026-12-29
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
1. **A backup set per instance, with a part per profile (Q1 = A, Q8 = A).** One backup is one directory of
   objects plus a `manifest.json` (id, time, hub version, DuckDB version, cipher and key id, the part list with
   sha256 and size, and for every profile the schema fingerprint and row counts). It has an **instance part**
   (`instance/...`: users, devices, machines, tokens as hashes, the instance events, the vaults and settings) and
   one **profile part** per profile (`users/<user>/profiles/<profile>/...`: the durable files of the profile, its
   `schema.sql` and an **export of its index** as Parquet, portable across DuckDB versions; the property graph is
   not exported), and a copy of the backup settings (secret references only). The manifest is the last object
   written: a set without one is incomplete and is ignored and cleaned up. Profile isolation holds inside the set
   (a profile's objects sit under its own prefix) and on restore: a restore of profile A never reads or writes B.
   Paths are built only through `internal/platform/layout`.
   **Every part is encrypted** client-side with `age` (item 11), local target included.
2. **Three targets, any subset, one default.** `local` (a directory, default `<data>/backups`), `sftp`
   (host, port, user, remote directory, key or password, pinned host key) and `s3` (endpoint, region, bucket,
   prefix, path-style flag, access key and secret key). A run writes to every **enabled** target; local is
   enabled by default; the owner may enable one, two or all three. Each target keeps its own **retention**
   (keep the last N sets, optionally for D days) and reports its own result, so one failing target does not
   fail the others.
3. **Settings in a YAML file and in the database.** `<data>/instance/backup.yaml` (mode `0600`, atomic writes; the layout owns the path) is the
   source of truth, so a restore on an empty machine can start from it. The same settings are mirrored in
   DuckDB tables (`backup_targets`, `backup_runs`) so the panel can query them; the mirror is rebuilt from the
   file and from `<data>/instance/backup-history.jsonl` at start. (The instance has no index of its own; the mirror
   lives in the default profile's index and is rebuilt on open, so the YAML and the history file stay the truth.) A copy of the YAML travels inside every backup set.
4. **Secrets are references.** A value such as a password or an access key is written as `secret:<scheme>:<name>`
   (`env:`, `file:` and `pm:`, which the Bitwarden CLI `bw` serves, Q2 = B). A `SecretResolver` port resolves it at
   the moment of use; the resolved value is never logged, stored in YAML, the database, events or a backup.
   The `bw` adapter runs the external CLI with an argument vector, a timeout and no secret in argv or logs.
5. **Restore, safely, whole instance or one profile (Q8 = A).** `restore` takes a backup id, a target and a scope
   (the whole instance, or one `user/profile`), verifies the manifest and every checksum, takes a **safety backup of
   the current state** to the local target, then **stages** the restore. The hub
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
8. **Where it runs.** Inside `agentinkd` (the only process that links DuckDB; clients are thin and keep no DuckDB,
   ADR 0071), as a new bounded context `internal/backups` with one slice per use case, a `Target` port and three
   adapters (`internal/backups/target/{local,sftp,s3}`), reusing `internal/platform` (`layout`, `atomicfile`, the new
   `secrets` and `ageseal` packages). The CLI and the web client only call the hub's API. Live external side-effects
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
11. **Always encrypted (Q3 = C).** There is no unencrypted mode. Each part is sealed with `filippo.io/age` before it
    leaves the machine, for every target including `local`, with a passphrase or an age key taken from a secret
    reference. A missing or unresolvable key is a loud boot and validation error, never a silent plain set. The
    manifest records the cipher and an owner-chosen **key id** (a label, not derived from the key), never the key.
    The manifest itself is plain JSON with names and counts but no content; integrity of a set rests on the sha256
    chain in the manifest, not on a signature (open question Q9).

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

## Next releases
Decided to wait, kept here so they are not lost (owner, 2026-12-29):
- **Signed manifest** (Q9-B): sign the manifest with an age identity or an ed25519 key held in the password manager, to detect a forged
  set written by someone with write access to a target. Not needed for the first release (threat model: a lost disk, a leaked target).
- **Parquet import on restore** (Q11-B): import the index tables at apply time instead of rebuilding the index; only if the rebuild time
  after a restore proves too long on a large profile.
- **`vault:` secret scheme** (Q16): the owner wants values that today come from the environment to come from Vault later. `secret:vault:<name>` is reserved in the YAML shape and the `SecretResolver` port; no adapter yet.
- Plan items 6 to 8 (SFTP and S3 adapters, the `/v1/backup/...` routes, `agentink-cli backup` and the Backups view) are the next slices.

## Clarify
One round. The recommended answer is first. The owner answers in the panel Inbox; unanswered questions use
the recommended answer and the assumption is recorded in the Log.

**Answered 2026-12-29** by the owner: Q1 = A, Q2 = B, Q3 = C, Q4 = A, Q5 = A, Q6 = A with `aws-sdk-go-v2` for S3
instead of `minio-go`, Q7 = A, Q8 (new, after INK-66 and INK-69) = A. The marks below say which option stood.

### Q1. What does a backup contain?
Answered 2026-12-29: A.
- **A. The durable files, the settings copy and a Parquet export of the DuckDB index (recommended).** Truthful
  about ADR 0012 (the index can be rebuilt, the files cannot), small, and a restore can skip the rebuild.
- B. Only a copy of `hub.duckdb`. Simple, but the file is thrown away at the next start and is tied to one
  DuckDB version, so it would not protect anything.
- C. Make DuckDB a durable store and back that up. Amends ADR 0012 deeply and moves the truth out of the
  files; not recommended.

### Q2. Which password manager does the `pm:` reference use?
Answered 2026-12-29: B, the Bitwarden CLI (`bw`), as an adapter now; `env:` and `file:` ship with it.
- **A. Ship `env:` and `file:` now, reserve `pm:`, and choose the manager when the owner decides
  (recommended).** The port and the YAML shape are final; only an adapter is added later.
- B. Bitwarden CLI (`bw`).
- C. 1Password CLI (`op`).
- D. `pass` (GPG) or KeePassXC.

### Q3. Encrypt the backup sets?
Answered 2026-12-29: **C, always, for every target including local.** There is no unencrypted mode.
- **A. Optional client-side encryption (age, a passphrase or key from the password manager), on by default for
  `sftp` and `s3`, off by default for `local` (recommended).**
- B. Never; rely on the target's own protection and the transport.
- C. Always, for every target, including local.

### Q4. When do backups run?
Answered 2026-12-29: A.
- **A. On demand, plus an optional schedule (off by default); retention defaults to the last 7 sets
  (recommended).**
- B. On demand only.
- C. A schedule that is on by default for the local target (daily).

### Q5. How is a restore applied?
Answered 2026-12-29: A.
- **A. Staged, applied before the index opens at the next start, with "restore and restart" in the panel and
  the CLI (recommended).**
- B. Live swap while the hub runs (needs the index to stop and reopen; riskier with a single-writer DuckDB).

### Q6. Which libraries?
Answered 2026-12-29: A, but **`aws-sdk-go-v2` for S3 instead of `minio-go`** (SFTP: `pkg/sftp` and `golang.org/x/crypto/ssh`; YAML: `gopkg.in/yaml.v3`; encryption: `filippo.io/age`).
- **A. `pkg/sftp` with `golang.org/x/crypto/ssh` for SFTP, `minio-go` for S3, `gopkg.in/yaml.v3` for the file
  (recommended).** Each needs the licence entry in `ACKNOWLEDGMENTS.md` at implementation.
- B. `aws-sdk-go-v2` for S3 instead of `minio-go` (bigger, official).

### Q7. How is the schema versioned?
Answered 2026-12-29: A.
- **A. A fingerprint (sha256 of the DDL) plus the column description, no version number and no migrations
  (recommended).** The index is disposable, so a set from another schema imports the tables whose columns match and
  the rest are rebuilt from the files.
- B. An explicit integer `schema_version` in a table, bumped by hand, with migrations. More to maintain, and it
  contradicts ADR 0012's "drop and recreate".

### Q8. What is the scope of one backup set in the instance, user, profile layout? (new after INK-66 and INK-69)
Answered 2026-12-29: A.
- **A. One set for the whole instance with a part per profile; a restore may restore the whole instance or one profile
  (recommended).** One schedule, one retention, one manifest; per-profile isolation is kept inside the set and on restore.
- B. One set per profile plus one for the instance. Simpler to restore one profile, but retention and schedule multiply
  and the sets of one moment can drift apart.
- C. One set per user. A middle way that matches no restore the owner asked for.

### Q9. Is a signed manifest needed? (answered 2026-12-29: A now, B kept as an option for a next release)
Sets are confidential (age) and checksummed (sha256 in the manifest), but anyone who can write to a target and knows the
public recipient or the passphrase could forge a consistent set.
- **A. No; the threat model is a lost disk and a leaked target, not a hostile writer of the target (recommended).**
- B. Sign the manifest with an age identity or an ed25519 key held in the password manager.

### Q10. Where do the index Parquet files live relative to age? (answered 2026-12-29: A)
- **A. Encrypt every object, Parquet included, and decrypt into a temporary directory on restore (recommended).**
- B. Use Parquet modular encryption. Less portable across readers; not recommended.

### Q11. Does a restore import the Parquet index, or only rebuild it from the restored files? (answered 2026-12-29: A)
- **A. Rebuild only for now: the apply drops `index.duckdb` and the hub rebuilds it from the restored files, as it does for any derived index (recommended). The Parquet export stays a verified, portable copy; the import path (clean DDL, row counts against the manifest, property graph) follows with the hub wiring in plan item 7.**
- B. Import the Parquet tables at apply time, before the index opens (faster on a big index, adds DuckDB and DuckPGQ to the start path and a second source of truth).

### Q12. Jak hub ma zaufać kluczowi hosta SFTP? (odpowiedź 2026-12-29: A)
- **A (zalecane):** odcisk klucza podaje właściciel (`agentink-cli backup target trust <nazwa>` pokazuje odcisk z serwera, zapis po jawnym potwierdzeniu); zmiana klucza kończy kopię błędem, bez cichego zaufania.
- B: zaufanie przy pierwszym połączeniu (TOFU) automatycznie.
- C: systemowy `known_hosts`.

### Q13. Kto może uruchamiać kopie, odtwarzać i zmieniać ustawienia? (odpowiedź 2026-12-29: B)
- A (zalecane): tylko lokalnie (gniazdo Unix i lokalny interfejs); tokeny `client` dostają 403.
- **B (wybrane przez właściciela):** także zdalnie, dla administratora instancji z tokenem `client`.
Skutek: trasy `/v1/backup/...` wolno wołać zdalnie tylko z tokenem, który ma zdolność administratora instancji (patrz Q17); zwykły token `client` zakresu profilu nadal dostaje 403. Odtworzenie wymaga w każdym przypadku wpisanego potwierdzenia z nazwą zestawu.

### Q14. Jaki format ma harmonogram? (odpowiedź 2026-12-29: B)
- A (zalecane): prosty (`every` lub codziennie o `at`).
- **B (wybrane przez właściciela):** wyrażenie cron (pięć pól, czas lokalny huba); formularz pokazuje kolejne uruchomienia, a walidacja odrzuca niepoprawne wyrażenie głośnym błędem.

### Q15. Jak działa „odtwórz i zrestartuj”? (odpowiedź 2026-12-29: A)
- **A (zalecane):** hub kończy pracę z kodem restartu, a nadzorca (powłoka desktop, systemd, Kubernetes) uruchamia go ponownie; odtworzenie jest zastosowane przy starcie przed otwarciem indeksu. Bez nadzorcy CLI i panel mówią „uruchom agentinkd ponownie”.
- B: zawsze ręczny restart, interfejs tylko etapuje odtworzenie.

### Q16. Jakich poświadczeń używa cel S3? (odpowiedź 2026-12-29: A na razie, wartości z env później w Vault)
- **A (zalecane):** tylko jawne odwołania do sekretów (`env:`, `file:`, `pm:`) dla klucza dostępu i tajnego.
- B: także domyślny łańcuch AWS.
Właściciel: na razie A; później wartości ze zmiennych środowiskowych mają pochodzić z Vault. Schemat `vault:` jest zarezerwowany (patrz *Next releases*), bez adaptera teraz.

### Q17. Jak wyrażamy „administratora instancji” w tokenie `client`? (odpowiedź 2026-12-29: A, wynika z Q13 = B)
Dziś token `client` ma zakres użytkownik+profil (INK-69 H6) i nie ma pojęcia zdolności instancji; rola `admin` istnieje w opisie użytkowników (INK-66), ale nie w tokenie.
- **A (zalecane):** token dostaje jawną zdolność `instance_admin`, nadawaną tylko lokalnie (`agentink-cli device add --instance-admin`), niewidoczną w nagłówku i nieprzenoszalną; zdolność daje dostęp wyłącznie do tras klasy `instance` na liście dozwolonych (backup), nie do uruchamiania misji ani plików hosta.
- B: osobny rodzaj tokenu `admin`, niezwiązany z profilem.
- C: cofnąć Q13 do wariantu tylko lokalnego.

## Plan
Test first, one slice at a time; every phase ends with `just gate`, and `just e2e` at the end of the last one.
- [x] **0. Documents.** This spec, ADR 0050 and 0051, `docs/architecture/backup.md`, rows in `docs/adr/README.md`.
- [x] **1. Contracts.** `contracts/backups/{http,config,manifest,events}/v1` JSON schemas with valid and
  invalid examples; the YAML shape validated against the config schema (ADR 0008 style).
- [x] **2. Domain.** `internal/backups/domain`: pure `Decide*`/`Apply` for run and restore states, retention
  planning, manifest building and verification; the ports `Target`, `SecretResolver`, `Snapshotter`,
  `Clock`; an in-memory `Target` and a fake `Snapshotter`.
- [x] **2b. Schema.** In `internal/platform/duckindex/indexbackup` (a sub-package: `duckindex` is at its size ceiling): `Info()` (fingerprint, tables, columns, types, row counts) and `Verify()`, a check of
  the live database against `buildSchemaSQL()`; the API types in `internal/platform/api/types.go`. Tests: a clean file
  gets exactly the DDL; a dropped column or table is reported as drift; the fingerprint changes when a `ddl` changes.
- [x] **3. Settings and secrets.** The YAML store (atomic, `0600`, validation with loud boot errors), the
  database mirror, `env:`, `file:` and `pm:` (Bitwarden CLI `bw`) resolvers behind `internal/platform/secrets`; a test that no resolved secret reaches a log, an event, the
  YAML or the mirror.
- [x] **4. Local target and the backup run.** First a spike: does `EXPORT DATABASE` work with the DuckPGQ property
  graph, or is a per-table `COPY ... TO` Parquet needed (preferred); the answer is recorded in ADR 0050. Then the
  snapshotter (`CHECKPOINT` and the export under the
  index mutex, the durable files copied with their checksums), `internal/platform/ageseal` (always-on age encryption),
  the local adapter, the run slice, retention.
- [x] **5. Restore** (whole instance or one profile; a restore of profile A never touches B). Verify, create the clean schema from the DDL, import the compatible tables, rebuild the rest,
  recreate the property graph, check row counts against the manifest, safety backup, staging, apply-before-index-open at start (amends the start
  path in `duckindex`), rollback on a failed apply; a crash test between staging and apply.
  Done in `internal/backups/restore` and `cmd/agentinkd/restore.go`, except the Parquet import of the index: a restored profile has its
  `index.duckdb` dropped and the hub rebuilds it from the restored files (see Q11). The property graph and row-count check of an import belong to that
  later step.
- [ ] **6. SFTP and S3 adapters** (`pkg/sftp`; S3 with `aws-sdk-go-v2`). Conformance suite shared with the local adapter; SFTP against a test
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
| Encryption | No object of any set, on any target including local, is readable without the key: a set written with no key is refused; the manifest names the cipher and the key id and never the key; a wrong key fails verification, not silently |
| Instance and profile scope | One set holds the instance part and a part per profile; restoring profile A leaves profile B and the instance part untouched (byte-identical); restoring the whole instance restores all |
| `pm:` reference | `bw` runs with an argument vector and a timeout; the secret is in no argv, log, event, YAML or mirror; a missing `bw` is a clear error |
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
- 2026-12-29 — the owner answered the Clarify round: Q1 = A, Q2 = B (Bitwarden CLI adapter now), Q3 = C (always
  encrypt, local included, no plain mode), Q4 = A, Q5 = A, Q6 = A with `aws-sdk-go-v2` instead of `minio-go`, Q7 = A,
  and the new Q8 = A (one set per instance, a part per profile, restore of the instance or of one profile). Updated the
  spec, ADR 0050 and 0051 and `backup.md` for the instance and profile layout (ADR 0070, 0072), encryption, `bw` and the
  new dependencies; plan item 0 done. New open questions Q9 (signed manifest) and Q10 (where encryption sits).
- 2026-12-29 — implemented plan items 1 to 4 on `feat/ink-52-backup`: the contracts under `contracts/backups/`, the pure domain and ports
  (`internal/backups/domain`, `backuptest` with the shared target conformance suite), the schema fingerprint and drift check, the settings
  store, the `env:`, `file:` and `pm:` (Bitwarden CLI) resolvers in `internal/platform/secrets`, the always-on age sealing in
  `internal/platform/ageseal` (a per-set post-quantum hybrid identity wrapped by the passphrase, in the manifest), the local target,
  the snapshotter and the `runbackup` slice with retention. Spike result (phase 4): `EXPORT DATABASE` works with a DuckPGQ graph but
  writes DuckPGQ internals and its own table definitions, so the export is a per-table `COPY` of the code's tables (ADR 0050).
  Found while building: `duckindex` was 160 lines from its package-size ceiling, so the schema code and the mirror tables went to
  `indexbackup`; the mirror tables are created by the mirror, not by the index DDL, so they are neither exported nor in the fingerprint.
  Not done yet: restore (5), SFTP and S3 (6), API, CLI, scheduler and events wiring (7), web client (8).
- 2026-12-29 — implemented plan item 5 (restore): `restore.Stage` verifies the set (sha256 chain, then each decrypted part against the
  manifest), refuses a wrong key, a tampered object, a missing profile, a wrong confirmation or a second pending restore, takes a safety
  backup through the backup run, and writes `restore-pending/pending.json` last. `restore.Apply` runs at start under the data lock, before the
  layout check and before any index opens (`cmd/agentinkd/restore.go`): it builds `<dir>.restore-new` for the instance and each profile,
  commits with `apply.json`, swaps each directory journaled, rolls the old data back on a failed swap, and finishes or restarts cleanly after a
  crash at any of the 12 named steps (test `CrashAtEveryStep`). A one-profile restore touches only that profile's directory (byte-identity test).
  Instance files that are not part of a set (locks, migration journal, this machine's run history) are carried over, not restored.
- 2026-12-29 — the owner answered Q9 (A now; B, the signed manifest, is recorded under *Next releases*), Q10 (A: encrypt every object, Parquet included) and Q11 (A: restore rebuilds the index, no Parquet import yet).
- 2026-12-29 — the owner answered Q12 (A: the owner supplies and pins the SFTP host key, no silent trust), Q13 (**B**, differs from the recommendation: also remotely, for an instance administrator with a `client` token; this opens Q17, how that capability is expressed), Q14 (**B**: cron expression), Q15 (A: the hub exits with a restart code and the supervisor restarts it) and Q16 (A for now: explicit secret references only; `vault:` is reserved for later). Plan items 6 to 8 are unblocked except the token capability of Q17 for the remote routes.
- 2026-12-29 — the owner answered Q17: A (a token carries an explicit `instance_admin` capability, granted only locally with `agentink-cli device add --instance-admin`, never from a header, limited to an allow-list of `instance`-class routes: the backup routes). Plan items 6 to 8 are fully unblocked.
