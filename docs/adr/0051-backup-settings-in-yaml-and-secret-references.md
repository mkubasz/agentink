---
status: proposed
date: 2026-12-24
amended: 2026-12-29
---

# 0051 — Backup settings live in a YAML file, mirrored in the database, and hold secret references only

- **Spec:** [INK-52](../specs/INK-52-duckdb-backup-and-restore.md) · **Builds on:** [ADR 0050](0050-hub-backup-targets-and-restore.md), [ADR 0014](0014-scout-research-expeditions-equipment-vault-and-pixijs-map.md) (the `0600` vault)

## Context
A restore on a machine that has lost its data needs to know where the backups are before there is any
database to ask, so the settings cannot live only in `hub.duckdb`, which is disposable. The owner wants the
settings kept in the database and in a file, YAML for now, and the file to work with a password manager. The
settings include credentials (an SFTP password or key, S3 access and secret keys, an encryption passphrase),
and `docs/architecture/security.md` and ADR 0014 forbid secrets in `events.jsonl`, in logs and in HTTP
responses.

## Amendment 2026-12-29
The owner chose Q2 = B (the Bitwarden CLI `bw` serves `pm:` now), Q3 = C (encryption always on, so the `encryption:` block
holds a key reference and a key id and has no `enabled` switch) and Q6 (`gopkg.in/yaml.v3`, kept). The file lives in the
instance directory of the new layout: `<data>/instance/backup.yaml`, with `backup-history.jsonl` beside it, both built by
`internal/platform/layout`.

## Decision
1. **`<data>/instance/backup.yaml` is the source of truth.** Mode `0600`, written atomically (`internal/platform/atomicfile`),
   validated at boot by an explicit `Validate()` with loud errors, never a `panic`, and against a JSON Schema in
   `contracts/backups/config/v1` (ADR 0008). Its path can be overridden by a flag or `AGENTINK_BACKUP_CONFIG`
   (resolution in `internal/platform/config/`). Shape: a `targets:` map with the keys `local`, `sftp` and `s3`, each
   with `enabled`, its own settings and its `retention`; a `schedule:`; an `encryption:` block (`key: secret:...`, `key_id: <label>`; both required, no `enabled`).
2. **Secrets are references, never values.** A credential is written as `secret:<scheme>:<name>`:
   `secret:env:BACKUP_S3_KEY`, `secret:file:/run/secrets/s3-key` (a `0600` file), and the reserved
   `secret:pm:<item>/<field>` for the password manager. A `SecretResolver` port in `internal/platform/secrets`
   resolves a reference at the moment of use and returns a value that is zeroed after use and has no `String()`;
   the resolved value never reaches the YAML, the database, `events.jsonl`, a log line, an API response or a
   backup set. API responses and the panel show `has_value` and the reference, never the value.
3. **The `pm:` adapter is the Bitwarden CLI (Q2 = B).** `secret:pm:<item>/<field>` runs `bw get <field> <item>` (field `password`,
   `username`, `notes`, or a custom field through `bw get item` and a JSON read) with an argument vector (never a shell), a
   timeout, no secret in argv (the item name is not a secret; a `BW_SESSION` comes from the hub's environment or a `file:`
   reference and travels in the child's environment only, never in argv or logs), and the output read from stdout and zeroed
   after use. The port in `internal/platform/secrets` stays manager-neutral, so 1Password, `pass` or KeePassXC can be added
   as adapters. A missing `bw` or a locked vault is a clear validation error, not a hang.
4. **A mirror in the database.** The tables `backup_targets` and `backup_runs` in `hub.duckdb` hold the settings
   (references only) and the run history for the panel's queries. They are **derived**: at start they are rebuilt
   from `backup.yaml` and `<data>/backup-history.jsonl` (append-only, one line per run), exactly like the rest of
   the index. Writes go to the file first, then the mirror; the mirror is never read back as a source.
5. **The settings travel with the data.** Every backup set contains a copy of `backup.yaml`, so a restore on a fresh
   machine needs only a set, the YAML and access to the password manager (or the `env:` and `file:` sources the
   references name). `agentink-cli backup restore --config backup.yaml <id>` is the documented bootstrap.
6. **Edits go through one writer.** The panel and `agentink-cli backup config set` call the hub, which validates,
   writes the file and updates the mirror; hand-edits of the file are re-validated on the next start and on a
   `backup config validate`. A change that enables a remote target runs the target's `Check` before it is saved.
7. **YAML library.** `gopkg.in/yaml.v3` (MIT and Apache-2.0), decoded with unknown fields rejected; its licence entry is added to
   `ACKNOWLEDGMENTS.md` before it enters `go.mod`.
   The sandbox manager's catalog (INK-50, phase 5) needs YAML too and should share the one dependency.

## Alternatives
- **Settings only in the database.** Rejected: the database is deleted at start (ADR 0012), and a restore needs the
  settings before any database exists.
- **Secret values in the YAML, protected by `0600`.** Rejected: the file is copied into every backup set and may
  be read by tools and by the owner's editor and VCS; ADR 0014's vault is acceptable for one local secret, not for
  a file that travels to a NAS and a cluster.
- **Reuse the Scout equipment vault (`scout-equipment.json`).** Rejected for this use: it belongs to Scout, holds
  tokens by name, and is itself part of what a backup protects; a shared resolver can read it later through a
  `file:`-like adapter.
- **A single settings format mixed into `steward.json`.** Rejected: unrelated lifecycles and owners.
- **TOML or JSON instead of YAML.** The owner chose YAML for now; the schema is format-neutral, so a later change
  is a reader, not a redesign.

## Consequences
- A restore can start from the YAML alone plus the password manager, which is the property the owner asked for.
- The YAML is safe to keep in a repository or to copy to a NAS, because it contains no secret.
- A lost password manager is a lost key: the panel says so next to every remote target, and a set encrypted with
  a key held only there cannot be read without it.
- One more dependency (`gopkg.in/yaml.v3`) and a new `internal/platform/secrets` package with an arch rule that
  nothing outside the resolver and the target adapters imports a resolved secret.
- To verify: the secrets Gate row of INK-52 (no value in YAML, mirror, events, logs, API or a set) and a boot test
  that a malformed or over-permissive (`0644`) file is refused with a clear error.
