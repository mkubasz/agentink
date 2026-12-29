# Backup and restore of the hub's data

Status: plan items 1 to 4 implemented (contracts, domain, schema, settings and secrets, local target and the backup run); restore, SFTP and S3, the API, the CLI and the web client follow. Amended 2026-12-29 for the instance and profile layout, always-on encryption, `bw` and Q6. Spec: [INK-52](../specs/INK-52-duckdb-backup-and-restore.md). Decisions:
[ADR 0050](../adr/0050-hub-backup-targets-and-restore.md) (sets, targets, restore) and
[ADR 0051](../adr/0051-backup-settings-in-yaml-and-secret-references.md) (settings, secret references).

## What is protected, and what is not

| Data | Truth or derived | In a backup set |
|---|---|---|
| Per profile (`users/<user>/profiles/<profile>/`): project `events.jsonl`, `decision-graph.jsonl`, `business-reports.jsonl`, orders, pages, missions, activity | Truth (files first, ADR 0001, ADR 0005) | Yes, in the profile's part, each with a checksum |
| Instance (`instance/`): users, devices, machines, tokens as hashes, instance events, `steward.json`, the Scout equipment vault, settings | Truth | Yes, in the instance part |
| Each profile's `index.duckdb` (base tables) | **Derived**: dropped and recreated at every open (ADR 0012, `duckindex.go`) | As a Parquet export per profile, so a restore can skip the rebuild |
| DuckPGQ property graph `decision_graph` | Derived from `decision-graph.jsonl` (ADR 0019) | No; recreated on open, with a CTE fallback when DuckPGQ is absent |
| `instance/backup.yaml` | Truth for the backup settings | Yes, a copy (secret references only) |
| Repositories, specs, plans | Truth in git | No |
| Sandbox state (INK-50) | Its own store | No (out of scope) |
| Secrets (passwords, keys) | Held by the password manager (`bw`) or env or a `0600` file | **Never** |
| Every object of a set | n/a | **Encrypted with age, always**, local target included |

## Components

```mermaid
flowchart LR
  CLI["agentink-cli backup"] -->|HTTP /v1/backup| API["agentinkd API"]
  Web["Panel: Backups view"] -->|HTTP and SSE| API
  subgraph Hub["agentinkd"]
    API --> Slices["internal/backups slices"]
    Slices --> Domain["domain: Decide and Apply, retention, manifest"]
    Slices --> Snap["Snapshotter: CHECKPOINT, EXPORT DATABASE, file copy"]
    Slices --> Cfg["backup.yaml store and database mirror"]
    Slices --> Res["SecretResolver"]
    Slices --> Port["Target port"]
    Snap --> Idx["duckindex, single writer"]
  end
  Port --> Local["local adapter: directory"]
  Port --> Sftp["sftp adapter: NAS or disk array"]
  Port --> S3["s3 adapter: S3-compatible cluster, aws-sdk-go-v2"]
  Res --> Env["env: and file:"]
  Res --> Pm["pm: Bitwarden CLI bw"]
```

The CLI and the panel call the same API. Only `agentinkd` links DuckDB, so snapshots are taken there.

## The shape of a set

```
<set-id>/
  instance/...                       swept from <data>/instance (exclusions: locks, journals, partials), each object age-sealed
  instance/backup.yaml               the settings copy, secret references only
  users/<user>/profiles/<profile>/
    ...                              the profile's durable files, at the same relative paths as on disk
    .backup/index/<table>.parquet    the profile's index export (code tables only, per-table COPY)
    .backup/schema.sql               the DDL snapshot of that profile's index
  manifest.json                      written last: the commit marker; cipher, key id, parts with sha256, per-profile fingerprints
```

A restore chooses the whole instance or one `user/profile`; it reads and writes only that part's prefix and directory.

## A backup run

```mermaid
sequenceDiagram
  participant U as Owner (CLI or panel)
  participant H as agentinkd
  participant S as Snapshotter
  participant R as SecretResolver
  participant T as Enabled targets
  U->>H: backup run
  H->>S: snapshot (CHECKPOINT, export index, copy files)
  S-->>H: staged set and manifest (every object sealed with age)
  loop every enabled target
    H->>R: resolve references for this target
    R-->>H: values, used once
    H->>T: put set (temporary name, then rename)
    T-->>H: result
    H->>T: apply retention
  end
  H-->>U: per-target results and SSE BackupFinished
```

A failing target is reported alone; the others still finish.

## A restore

```mermaid
sequenceDiagram
  participant U as Owner
  participant H as agentinkd
  participant T as Chosen target
  participant D as Data directory
  U->>H: restore set X (confirmed by name)
  H->>T: get manifest and parts
  H->>H: verify every checksum
  H->>D: safety backup of current state (local target)
  H->>D: stage under restore-pending
  H-->>U: staged, restart to apply
  U->>H: restart
  H->>D: apply staged files, before the index opens
  H->>D: drop the derived index; the hub rebuilds it from the restored files
  H-->>U: ready
```

In code (`internal/backups/restore`): `Stage` writes `restore-pending/tree/...` then `pending.json` last; `Apply` runs under the
data lock before the layout check, builds `<dir>.restore-new` per directory (the instance and each profile of the scope), writes the
journal `apply.json` (the commit), swaps each directory (`<dir>` to `<dir>.restore-old`, new to `<dir>`) and journals each swap. A crash
at any step is finished or restarted by the next start; a failed swap puts the old directories back and leaves `failed.json`. Files of
`instance/` that are not part of a set (locks, migration journal, run history) are carried over. A restore of one profile builds and swaps
only that profile's directory. The Parquet import of the index is not done yet (spec Q11).

If the apply fails the hub restores the safety copy; if it crashes between staging and applying, the next start
finishes the apply once or leaves the old data untouched.

## The schema of a clean database

The schema is code: 16 tables in `internal/platform/duckindex/schema.go`, applied by `buildSchemaSQL()`, with no version
number (`indexbackup.SchemaFingerprint()` is the sha256 of that DDL; `indexbackup.Info` and `Verify` describe and check the live index). A restore always starts from that DDL, never from a backup's own table definitions.

```mermaid
flowchart TD
  A["Empty index file"] --> B["Apply buildSchemaSQL: current DDL"]
  B --> C{"Set fingerprint equals current?"}
  C -->|yes| D["Import every table: INSERT SELECT from Parquet"]
  C -->|no| E["Import tables whose columns all exist, by name"]
  E --> F["Rebuild the other tables from the files"]
  D --> G["Compare row counts with the manifest"]
  F --> G
  G --> H["Recreate the property graph if DuckPGQ is loaded"]
  H --> I["Index ready, schema equals the code"]
```

The manifest carries the fingerprint (sha256 of the DDL), the tables with columns and types, row counts and a
`schema.sql` snapshot. `agentink-cli db schema show|verify` and the panel's Database card show the schema and report
drift; `agentink-cli db reset --yes` stages a clean-index start (ADR 0050 decision 7).

## Settings and secrets

`<data>/instance/backup.yaml` (`0600`) is the source of truth; `backup_targets` and `backup_runs` in DuckDB are a mirror
rebuilt at start from the file and `<data>/instance/backup-history.jsonl`. A credential is a reference such as
`secret:env:BACKUP_S3_KEY` or, later, `secret:pm:nas/password`; the resolved value lives in memory for one call.
Illustrative shape (not final until the contract exists):

```yaml
targets:
  local: { enabled: true, path: ~/.local/share/agentink/backups, retention: { keep: 7 } }
  sftp:  { enabled: false, host: nas.lan, port: 22, user: backup, dir: /volume1/agentink,
           auth: { password: "secret:pm:nas/password" }, host_key: "SHA256:...", retention: { keep: 14 } }
  s3:    { enabled: false, endpoint: https://s3.cluster.lan, region: eu-1, bucket: agentink, prefix: hub/,
           path_style: true, access_key: "secret:env:BACKUP_S3_KEY", secret_key: "secret:env:BACKUP_S3_SECRET",
           retention: { keep: 30 } }
schedule: { enabled: false, at: "03:00" }
encryption: { key: "secret:pm:agentink-backup/password", key_id: main }   # always on; no enabled switch
```

## Security notes

- Outbound SFTP and S3 are new network use from `agentinkd`: host keys pinned, TLS verified, no skip-verify switch.
- API responses and the panel show a reference and `has_value`, never a value; logs and events never carry one.
- The restore needs a typed confirmation in the panel and `--yes` or a prompt in the CLI.
- In the Kubernetes mode (ADR 0046) `local` is a path on the pod's volume and S3 is the usual target.
