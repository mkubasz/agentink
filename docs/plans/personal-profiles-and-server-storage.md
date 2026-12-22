# AgentInk personal profiles and server storage

**Status:** Proposed, 2026-12-20. No implementation or migration has been approved.

Related documents: [Research and migration scenarios (Polish)](../research/agentink_refaktoryzacja_profili_i_danych.md), [current Linux paths](../../deploy/README.md#data-directories-and-backups), [desktop distribution draft](../specs/INK-14-agentink-desktop-and-kubernetes-distribution.md), [embedded index decision](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md).

## Outcome

Follow-up: [Secret storage and IAM](secret-storage-and-iam.md). Agree on profile identity before binding credentials; never migrate plaintext credentials as ordinary configuration.

An OS account can open the same project in Desktop, Web and `agentink-cli` without copying data. Compatible native clients share one Personal hub per profile. Server runs independently under a service identity and requires explicit selection. A missing Personal hub must never redirect a client to Server.

This plan does not introduce a database service, multi-tenant accounts, a UI rewrite or changes to container volumes.

## 1. Agree on the compatibility contract

Before code changes, reconcile two differences with the distribution draft: whether the local index can leave the data root and who owns a hub after its launching window closes. Record the agreed behavior in the relevant English specifications, ADR and architecture note. Define API compatibility, browser session bootstrap, fallback startup without systemd and handling of custom profiles.

**Exit criterion:** every supported client has an explicit reuse, start, stop and refusal policy. Keep preview, Flatpak and experimental shells isolated until their respective boundaries are verified.

## 2. Separate storage responsibilities

Centralize path resolution in `internal/platform/config/`. Have `internal/app/` pass explicit locations to stores and `internal/platform/duckindex/`. Preserve flag precedence over environment variables and defaults. Custom data roots must not accidentally share an index or endpoint.

| Purpose | Personal on Linux | Server on Linux |
|---|---|---|
| Durable records and uploads | `$XDG_DATA_HOME/agentink` | `/var/lib/agentink` |
| Configuration | `$XDG_CONFIG_HOME/agentink` | `/etc/agentink` for administrator settings; private service state for mutable settings |
| Diagnostics | `$XDG_STATE_HOME/agentink` | system journal |
| Rebuildable index, subject to proof | `$XDG_CACHE_HOME/agentink` | `/var/cache/agentink` |
| Private IPC | `$XDG_RUNTIME_DIR/agentink` | `/run/agentink` |

Use standard home-directory defaults for unset data, config, state and cache variables. Require a private runtime location. Keep the existing index location until reconstruction is proven. Validate macOS application directories and Windows per-user directories and named pipes separately.

**Proof:** use temporary homes, explicit overrides and two distinct profiles. Rebuild a stopped fixture without its index and compare project histories, queries, knowledge results and attachment contents. No other durable file may be required from cache.

## 3. Share the hub without sharing accounts

Update `cmd/agentink-service/`, `cmd/agentink-cli/` and `ui/tauri/` to verify owner, profile, capabilities and API version over private IPC. Lock the actual data directory before replacing an endpoint or opening writable storage. Bound startup waits and report incompatible instances without creating an empty profile. Use authenticated browser sessions and a dynamically assigned Personal loopback port; port discovery alone is not authorization.

**Proof:** race two launches with different socket paths against one data root. Verify one writer, shared project visibility, uninterrupted Web access after Desktop exits, and refusal of cross-account HTTP and IPC access. Confirm preview leaves the default profile untouched. Apply the same tests before enabling Wails or GPUI reuse.

## 4. Rehearse offline migration

Inventory accessible legacy profiles without changing them. Require explicit source and destination selection. Stop both writers, back up both profiles and external inputs, then copy into an unused staging directory. Exclude live sockets and locks. Never merge matching project names or overwrite a populated destination.

**Proof:** exercise an occupied target, interrupted copy and failed rebuild. Compare event counts, attachment checksums, repository references and permissions before switching. Retain the original profile; preserve post-cutover writes separately before rolling back.

## 5. Change packaging only after migration passes

Coordinate `installer/`, `deploy/` and service definitions. Fresh Personal installs should provide shared binaries and user-scoped startup without creating a root profile. Offer `agentink-server` separately with home-directory isolation. Preserve existing Web DEB system services and manual installations until an administrator opts into migration.

**Release evidence:** test fresh installation, upgrade, removal, reinstall and rollback on disposable hosts. Verify Server runs without login and Personal accounts can coexist. Run affected tests first, then `just gate` and `just race` for lifecycle changes. Record untested platforms separately. Update the deployment guide only when the new defaults ship.
