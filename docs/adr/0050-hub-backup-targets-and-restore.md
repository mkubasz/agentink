---
status: proposed
date: 2026-12-24
amended: 2026-12-29
---

# 0050 — Hub backup sets, three targets (local, SFTP, S3) and a restore applied before the index opens

- **Spec:** [INK-52](../specs/INK-52-duckdb-backup-and-restore.md) · **Amends:** [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md) · **Builds on:** [ADR 0019](0019-knowledge-base-duckpgq-decision-graph-and-session-resume.md)

## Context
`hub.duckdb` is a disposable index: `internal/platform/duckindex/duckindex.go:116` drops and recreates its tables on
every start and `removeDBFiles` deletes the file (ADR 0012, ADR 0019). The durable truth is in files under
`<data>`: `events.jsonl`, `decision-graph.jsonl` (`internal/knowledge/domain/store.go`),
`business-reports.jsonl`, `steward.json`, the Scout equipment vault, pages, and the specs and plans of the
registered repositories. The durable decision graph (`decision-graph.jsonl`, ADR 0019) holds enrichments from a cheap-model batch
classifier, so it cannot be regenerated for free or identically, and is the most valuable file in a set. The
owner wants backup and restore of the DuckDB database from the CLI and the web
client, with copies on the local disk, on a NAS over SFTP and on an S3 cluster. Two facts shape it: a copied
`hub.duckdb` would be deleted at the next start and is tied to one DuckDB version, and DuckDB allows one writer
process, which is `agentinkd` (`agentink-cli` links no DuckDB; ADR 0012's arch test).

## Amendment 2026-12-29 (owner's answers to the INK-52 Clarify round; ADR 0070 and 0072)
The hub is now an instance with users and profiles: `<data>/instance/...` and `<data>/users/<user>/profiles/<profile>/...`,
one `index.duckdb` per profile (`internal/platform/layout` is the only builder of those paths). The owner decided: Q1 = A,
Q2 = B (Bitwarden CLI), **Q3 = C (always encrypt, every target, no plain mode)**, Q4 = A, Q5 = A, **Q6 = A with
`aws-sdk-go-v2` for S3**, Q7 = A, **Q8 = A (one set per instance, a part per profile, restore of the instance or of one
profile)**. Decisions 1, 3, 5 and 6 below are written in their amended form; the original text is kept where it still holds.

## Decision
1. **A backup set** is one set per **instance**: a directory of objects with a `manifest.json` written last (it is the commit
   marker; a set without one is incomplete, ignored by `List` and removed by cleanup, on every target). It has an
   **instance part** (`instance/...`: users, devices, machines, tokens as hashes, instance events, vaults, settings; the
   files are swept from `instance/` minus an exclusion list of locks, journals and partial files, so a new file is
   protected without editing a list) and a **profile part** per profile under `users/<user>/profiles/<profile>/` (the
   profile's files swept the same way, minus `index.duckdb` and its WAL; its `schema.sql`; and a **Parquet export of the
   profile's DuckDB base tables**). A copy of `backup.yaml` (ADR 0051, secret references only) is in the instance part.
   The export is made with `CHECKPOINT` and a per-table `COPY <table> TO '<file>.parquet' (FORMAT PARQUET)` for the tables of
   the code's DDL only, under the index's mutex (the phase 4 spike, below, chose this over `EXPORT DATABASE`). The property graph is never exported; the existing open path recreates it (ADR 0019). Parquet keeps a set
   readable across DuckDB versions. A failed export leaves the set without that part (the profile's entry says `index: failed`) and the hub running.
   Every object is **age-encrypted** (decision 5); the manifest stores the sha256 of the stored (encrypted) bytes, so a
   part is verified before it is decrypted, and the sha256 of the plain bytes, so a decryption is verified too. The manifest
   records the set id, time, hub version, DuckDB version, parts and checksums. Each object is written to a temporary name and renamed, and the manifest goes last.
2. **Targets.** A `Target` port (`Put`, `Get`, `List`, `Delete`, `Stat`, `Check`) with three adapters:
   `local` (a directory, default `<data>/backups`, the default and enabled out of the box), `sftp` (host, port,
   user, remote directory, key or password, **pinned host key**) and `s3` (endpoint, region, bucket, prefix,
   path-style flag, access key, secret key, TLS verified). The owner may enable any subset of the three;
   a run writes to every enabled target and records each result separately, so one failure does not fail
   the others. Retention (last N sets, optionally D days) is per target.
3. **Restore**, of the whole instance or of **one profile**, verifies the manifest and every checksum of the parts it
   needs, takes a **safety backup** of the current state to the local target, and **stages** the restore under
   `<data>/restore-pending/` (outside `instance/` and the profile directories, which the apply replaces). A restore of
   profile A reads and writes only A's objects and directory; B and the instance part are untouched (a test compares
   bytes). At the next start, **before the
   index opens**, the hub applies the staged restore: the durable files are replaced, then the index is built
   from the Parquet export (or rebuilt from the files if the export is missing or the DuckDB version cannot read
   it). The start path in `duckindex` learns one rule: a staged export is imported once instead of the index
   being deleted. A restore never swaps the file under a running hub and never starts without an explicit
   confirmation naming the set. A failed apply rolls back to the safety copy.
4. **Surfaces.** `agentink-cli backup run|list|verify|restore|config|status` and a "Backups" view in the panel
   call the same hub API (`/v1/backup/...`, events `BackupStarted`, `BackupFinished`, `BackupFailed`,
   `RestoreStaged`). A bounded context `internal/backups` with one slice per use case; the targets register
   their live side-effects through `bus.React` on a bounded async worker, default off on a zero-value
   `config.Config{}` (CLAUDE.md).
5. **Encryption is always on (Q3 = C).** Every object is sealed with `filippo.io/age` before it leaves the machine, for
   every target including `local`; there is no unencrypted mode. The key is an age passphrase or an age identity (post-quantum hybrid or classic X25519)
   named by a secret reference (ADR 0051), resolved at the moment of use. With an identity, every object is encrypted to its
   recipient. With a passphrase, a fresh hybrid (post-quantum) identity is made per set, every object is encrypted to it (one scrypt per set, not
   one per object), and the identity is wrapped with the passphrase (age scrypt) into `cipher.wrapped_key` of the manifest. A missing or unresolvable key is a loud
   validation and boot error. The manifest records `cipher: age` and the owner-chosen `key_id` (a label, never derived
   from the key). `internal/platform/ageseal` is the only package that touches `age`. Limit: the manifest is plain
   JSON (names, sizes, counts, no content) and a set is authenticated only by the sha256 chain, not signed (Q9).
6. **Dependencies,** each with a licence entry in `ACKNOWLEDGMENTS.md` before it enters `go.mod`:
   `gopkg.in/yaml.v3` (MIT and Apache-2.0; settings, ADR 0051) and `filippo.io/age` (BSD-3-Clause; encryption) arrive with
   slices 3 and 4; `github.com/pkg/sftp` (BSD-2-Clause) with `golang.org/x/crypto/ssh` (BSD-3-Clause) for SFTP, and
   **`github.com/aws/aws-sdk-go-v2`** (Apache-2.0; `config`, `credentials`, `service/s3`, `feature/s3/manager` only) for S3,
   arrive with slice 6 (owner's Q6: the official SDK instead of `minio-go`; it speaks to any S3-compatible endpoint with
   a custom endpoint resolver and path-style addressing). The Bitwarden CLI `bw` is an external program run by an
   adapter, not a Go dependency.
7. **A clean schema is always the code's DDL.** `buildSchemaSQL()` (`internal/platform/duckindex/schema.go`, 16 tables,
   no version number) stays the only definition of the schema. `internal/platform/duckindex/indexbackup` (a sub-package, so `duckindex` stays under its size ceiling; it reaches the index through `Index.WithDB`) gains `Info()` and `Verify()`: a **fingerprint**
   (sha256 of the DDL), the tables with their columns and types, and row counts. The manifest records the
   fingerprint, the description and the row counts, and the set carries a `schema.sql` snapshot (readable without
   the hub, for the Parquet files). On restore the tables are **created from the current DDL on an empty file and
   filled with `INSERT INTO t (cols) SELECT cols FROM read_parquet(...)`**, never created from the Parquet's own
   types, so defaults, types and constraints come from the code. If the fingerprint matches, every table is
   imported; if it differs, a table whose columns all exist is imported by name and any other is rebuilt from the
   files, which is safe because every table is derived (ADR 0012). Row counts are compared with the manifest; a
   mismatch rebuilds that table. `agentink-cli db schema show|verify` and the panel show the schema and report
   drift against the DDL; `agentink-cli db reset --yes` stages an empty-index start (applied before the index
   opens, as a restore is) and the hub rebuilds from the files. No migrations and no `schema_version` table.

## Spike result (2026-12-29, DuckDB v2.0.1 with DuckPGQ loaded)
With the DuckPGQ property graph present, `EXPORT DATABASE ... (FORMAT PARQUET)` succeeds, but it also writes
`__duckpgq_internal.parquet` and a `schema.sql` whose `CREATE PROPERTY GRAPH` only loads where the extension is installed, it
covers every table in the file (including derived mirrors), and its table definitions come from the export, not from our DDL.
A per-table `COPY ... TO` Parquet works with the graph present, and `INSERT INTO t (cols) SELECT cols FROM read_parquet(...)` into
a table created from `buildSchemaSQL()` restores the rows. **Decision: per-table `COPY` of the tables in `IndexTableNames()`;
never `EXPORT DATABASE`.** (Executing `CREATE PROPERTY GRAPH` as a prepared statement still crashes the driver,
cwida/duckpgq-extension#390; the existing unprepared path is the only way to create the graph, and the export never needs it.)

## Restore rebuilds the index (2026-12-29)
The index is derived from the durable files (ADR 0012), so the first restore implementation drops a restored profile's
`index.duckdb` and lets the hub rebuild it. The Parquet export remains a verified portable copy; importing it is a later
optimisation (spec Q11). The apply swaps whole directories with a journal (`<dir>.restore-new`, `apply.json`, `<dir>.restore-old`)
because a rename of a directory is the only atomic step the filesystem offers; the staged tree is checksummed twice, at stage and at build.

## Alternatives
- **Copy `hub.duckdb`.** Rejected: it is deleted at the next start, tied to one DuckDB version, and would give
  a false sense of safety, since the index is not the truth.
- **Make DuckDB durable** (stop dropping tables) and back that up. Rejected: it moves the truth out of the
  files, reverses ADR 0001's "files first" and ADR 0012, and makes every schema change a migration.
- **A separate backup service or sidecar.** Rejected: DuckDB has one writer (`agentinkd`), and the hub must not
  grow another process; the backup context lives inside it.
- **An explicit `schema_version` with migrations.** Rejected: the index is dropped and recreated at every start
  (ADR 0012), so a migration would run on data that is about to be discarded; a fingerprint detects every change
  without a number to forget. Reconsidered only if a table ever becomes durable.
- **Live swap of the index on restore.** Rejected for the first version: the single-writer handle would have to
  close and reopen under load; staging and applying at start is simpler to prove, including after a crash.
- **`rclone` or `restic` as the engine.** Rejected: an external binary and its configuration would sit beside the
  settings file and the secret references and could not follow the manifest and verification rules; a possible
  later adapter.

## Consequences
- The owner's data survives a lost disk when at least one remote target is enabled; the default local target
  protects only against a mistake, and the panel says so.
- ADR 0012 changes in one place: the start path honours a staged restore. Everything else about the disposable
  index stays.
- New outbound network use from `agentinkd` (SFTP, S3) enters `docs/architecture/security.md`; host keys are
  pinned and TLS is verified, with no "skip verify" switch.
- Five new direct dependencies in total (`yaml.v3`, `age`, `pkg/sftp` with `x/crypto/ssh`, `aws-sdk-go-v2`); the AWS SDK is
  the largest by far, which the owner accepted; each gets a licence entry before it is added.
- A lost key means a lost set: with encryption always on, the owner must keep the passphrase or identity (in `bw`);
  the panel says so next to the key id.
- ADR 0019 is not amended, but its property graph and its tables are recreated after a restore, and its offline
  rule holds: tests of the SFTP and S3 adapters use servers the test starts, and remote targets are off on a
  zero-value config. The new mutating routes sit behind `LocalLaunchGuard` on TCP (ADR 0012, ADR 0019).
- To verify: the Gate rows of INK-52, above all restore on an empty data directory from each target and the
  crash test between staging and applying.
