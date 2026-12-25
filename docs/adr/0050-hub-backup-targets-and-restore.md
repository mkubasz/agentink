---
status: proposed
date: 2026-12-24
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

## Decision
1. **A backup set** is a directory with a `manifest.json` and three kinds of parts: the durable files of
   `<data>` (copied atomically, each with sha256 and size), a copy of `backup.yaml` (ADR 0051, secret
   references only), and a **Parquet export of the DuckDB base tables** made with `CHECKPOINT` and a per-table `COPY ... TO` (or
   `EXPORT DATABASE`, if the phase 4 spike shows it copes with the DuckPGQ property graph) under the index's
   mutex. The property graph is never exported; the existing open path recreates it (ADR 0019). Parquet keeps a set
   readable across DuckDB versions. A failed export leaves the set without that part and the hub running. The manifest
   records the set id, time, hub version, DuckDB version, parts and checksums. A set is written to a temporary
   name and renamed when complete, on every target.
2. **Targets.** A `Target` port (`Put`, `Get`, `List`, `Delete`, `Stat`, `Check`) with three adapters:
   `local` (a directory, default `<data>/backups`, the default and enabled out of the box), `sftp` (host, port,
   user, remote directory, key or password, **pinned host key**) and `s3` (endpoint, region, bucket, prefix,
   path-style flag, access key, secret key, TLS verified). The owner may enable any subset of the three;
   a run writes to every enabled target and records each result separately, so one failure does not fail
   the others. Retention (last N sets, optionally D days) is per target.
3. **Restore** verifies the manifest and every checksum, takes a **safety backup** of the current state to the
   local target, and **stages** the restore under `<data>/restore-pending/`. At the next start, **before the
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
5. **Optional encryption** of the parts before they leave the machine is decided in INK-52 Q3; the default
   recommended there is on for `sftp` and `s3`. It adds one dependency (`filippo.io/age`) only if accepted.
6. **Dependencies,** each needing its own licence entry in `ACKNOWLEDGMENTS.md` when implemented: `github.com/pkg/sftp`
   with `golang.org/x/crypto/ssh` (SFTP), `github.com/minio/minio-go/v7` (S3; the S3-compatible API of a cluster),
   `gopkg.in/yaml.v3` (ADR 0051). The choice between `minio-go` and `aws-sdk-go-v2` is INK-52 Q6.
7. **A clean schema is always the code's DDL.** `buildSchemaSQL()` (`internal/platform/duckindex/schema.go`, 16 tables,
   no version number) stays the only definition of the schema. `duckindex` gains `SchemaInfo()`: a **fingerprint**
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
- Three new dependencies, and a fourth if encryption is accepted; each gets a licence entry.
- ADR 0019 is not amended, but its property graph and its tables are recreated after a restore, and its offline
  rule holds: tests of the SFTP and S3 adapters use servers the test starts, and remote targets are off on a
  zero-value config. The new mutating routes sit behind `LocalLaunchGuard` on TCP (ADR 0012, ADR 0019).
- To verify: the Gate rows of INK-52, above all restore on an empty data directory from each target and the
  crash test between staging and applying.
