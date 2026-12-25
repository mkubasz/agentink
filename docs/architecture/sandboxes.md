# Sandboxes

Architecture note for INK-50, [ADR 0035](../adr/0035-universal-sandbox-manager-and-driver-contract.md),
[ADR 0036](../adr/0036-sandbox-catalog-templates-and-the-scout-example.md) and
[ADR 0037](../adr/0037-sandbox-state-store-sqlite-and-etcd.md). The model is the owner's architecture draft
"Zarządzanie cyklem życia sandboxów w Go" v0.2 (2026-12-23, outside the repository); this note records how
it lands in AgentInk. How it is built in Go (packages, ports, numbers, fake driver, conformance, with
diagrams) is in [`sandboxes-implementation.md`](sandboxes-implementation.md); the remaining phases are in
[`docs/plans/sandbox-control.md`](../plans/sandbox-control.md).

## Vocabulary

| Term | Meaning |
|---|---|
| **Engine** | Technology family with its own lifecycle semantics (`openshell`). |
| **Driver** | Adapter from the neutral contract to one engine. |
| **Target** | A registered instance of an engine: gateway address or runner pool, limits, credential reference. |
| **Credential binding** | Access a process in the sandbox may use; the OpenShell driver maps it to an OpenShell provider. |
| **Class / Template** | Kind of environment with its rules / versioned recipe with variants per engine. |
| **Sandbox / Execution / Operation / Artifact** | Instance / one process in it / one async infrastructure change / a recorded output. |

"Provider" is never used for our own concepts: OpenShell already has providers (credentials).

## Where everything lives

Everything from the draft is namespaced under `sandboxes`; nothing takes a top-level name that exists.

```
cmd/agentinkd, agentink-cli       existing; the manager runs in the service, `agentink-cli sandbox ...` is the client
contracts/sandboxes/{common,http,catalog,driver,events}/v1     JSON schemas (ADR 0008); common holds shared definitions
internal/sandboxes/
  domain/         pure Decide*/Apply, ports: Driver, StateStore
  <slice>/        createsandbox startsandbox stopsandbox suspendsandbox resumesandbox renewsandbox deletesandbox
                  execute plansandbox registertarget publishcatalog listsandboxes getsandbox   (command.go handler.go events.go)
  controller/     reconcile loop, a managed lifecycleUnit
  driver/openshell/{gateway,workload,access,status}, driver/fake
  statestore/{memory,sqlite,etcd}   in-memory reference for tests; migrations and outbox relay (sqlite); revisions, watch, leases (etcd)
  conformance/    scenarios every driver and the store must pass
sandboxes/
  embed.go
  catalog/{classes,policies,targets,extensions,templates/{agents,training,analytics},engines}
```

| Draft path | In AgentInk |
|---|---|
| `cmd/sandboxd`, `cmd/sandbox-runner` | not created; the service hosts the manager (runner later, over the INK-19 host link) |
| `contracts/{http,catalog,driver,runner,events}/v1` | `contracts/sandboxes/...` (`runner` later) |
| `internal/{sandbox,catalog,provider,policy,placement,operation,runtime}` | `internal/sandboxes/domain` (`provider` becomes target) |
| `internal/lifecycle`, `internal/execution`, `internal/artifact` | one slice per use case under `internal/sandboxes/` |
| `internal/controller` | `internal/sandboxes/controller` |
| `internal/transport/http` | handlers in `internal/web` and `internal/platform/httpapi` routes, calling the slices |
| `internal/adapters/openshell/...` | `internal/sandboxes/driver/openshell/...` |
| `internal/adapters/{mxc,remote,k8sagent,opensandbox,e2b}` | later |
| `internal/statestore`, `internal/platform/{etcd,duckdb}` | port in `internal/sandboxes/domain`, adapters `internal/sandboxes/statestore/{sqlite,etcd}` (ADR 0037); DuckDB is not used |
| `internal/platform/{observability,secrets,objectstore}` | existing `internal/platform` (slog, vault, httpapi) |
| `internal/bootstrap` | `internal/app` composition root |
| `catalog/...` | `sandboxes/...` (no `catalog` level) |
| `conformance/...` | `internal/sandboxes/conformance` |

## Control plane (one process, inside `agentinkd`)

The shape is that of the Kubernetes control plane: the lifecycle API is the API server, the state store
plays etcd's role, the controller is a reconcile loop, and drivers are what kubelets and cloud controllers
are. The store belongs to this control plane alone; the rest of AgentInk does not use it.

```
 Workload clients                  agentinkd
 (Scout, INK-47, agents, CLI) --> Lifecycle API  --> Placement & policy --> State store (SQLite|etcd)
                                      (HTTP, v1)      validate, choose        desired state, operations,
                                                      a target                outbox, leases
                                                          ^                        ^   |
                                                  Versioned catalog                |   v
                                       classes, templates, targets, policies   Controller
                                                                               reconcile observed state
                                                                                   |
                    Runtime driver contract:  Describe / Validate / EnsureCreated / Observe / EnsureDeleted
                          |                              |                               |
                  OpenShell driver                 Remote driver (later)          Other drivers (later)
                  gateway API, workspace           runner protocol v1,            Kubernetes Agent Sandbox,
                          |                        gRPC with mutual TLS           E2B, OpenSandbox...
                  NVIDIA OpenShell Gateway         over the INK-19 host link
```

The controller is the only component that changes an engine. The API and the controller share the process
and the database; they talk through the store, not through function calls, so a crash between the two is
recovered from the pending rows at start.

## Flow

1. A request names a template (and optionally a target). `plansandbox` resolves class, revision, variant,
   target and policy into a `ResolvedPlan` (no secrets, a fingerprint, rejected variants with reasons).
2. `createsandbox` rechecks, reserves, pins revisions and, in **one transaction**, writes the intent, the
   reservation, the operation, the idempotency key and the pending event. It answers 202 with the sandbox
   and operation ids. Only then does anything touch an engine.
3. The controller claims the sandbox (gets an epoch), calls `Observe`, takes at most one step
   (`EnsureCreated`, power change, `EnsureDeleted`) and commits the observation; a stale epoch or
   generation is rejected.
4. The outbox relay publishes `sandbox.*` events to the hub event log and SSE (duplicates are harmless).
5. Executions, sessions and file transfer need the matching extension and a ready sandbox.

## Lifecycle

Desired: `Running`, `Stopped`, `Suspended`, `Deleted`. Phases: `Pending`, `Provisioning`, `Ready`,
`Stopping`, `Stopped`, `Starting`, `Suspending`, `Suspended`, `Resuming`, `Deleting`, `Deleted`, `Completed`, `Failed`,
`Unknown`. Conditions: `PolicyApplied`, `RuntimeReady`, `CredentialsReady`, `CleanupPending`, `NeedsReview`.
Operations: `Queued`, `Running`, `Reconciling`, `Succeeded`, `Failed`, `Superseded`.

- A repeated action whose target is already reached is a safe retry; a conflicting action in a transitional
  phase is a conflict; Delete wins.
- A lost connection yields `Unknown` with the last confirmed time, never "deleted".
- TTL expiry changes the target to `Deleted`; stop and suspend do not pause the TTL clock.
- The main process ending moves the sandbox to `Completed` or `Failed`; no automatic rerun.
- Three different deadlines: heartbeat loss (host uncertain), controller lease expiry (another controller may
  reconcile after checking the epoch), sandbox TTL (cleanup). None of them alone releases the reservation.

## State

One `StateStore` port, two adapters, one per hub chosen by the operator (`--sandbox-store sqlite|etcd`),
used only by the sandbox control plane (ADR 0037). The port keeps the draft's operations: `CommitIntent`,
`ClaimWork`, `CommitObservation`, `ListPending`, `ObserveChanges`, `ConfirmRemoval`. The number `ClaimWork`
returns is the claim's lease (a fencing token); `runtimeEpoch` stays one lifetime of the process (see
[`sandboxes-implementation.md`](sandboxes-implementation.md#three-numbers-and-the-claim-lease)).

| | SQLite (default) | etcd |
|---|---|---|
| Where | `sandboxes.sqlite` in the profile's data directory, written only by this service | a local etcd service the operator runs; endpoints by configuration |
| Write | one immediate transaction with row versions and unique constraints | a transaction comparing revisions, with uniqueness and reservation checks |
| Change tracking | in-process notification after commit, scan at start and periodically | consistent read at revision R, watch from R+1; after compaction re-read and resume |
| Presence | timestamped rows that lapse | leases (presence and controller ownership only) |
| Outbox | table written in the same transaction | key range written in the same transaction |
| Failure | single file, one writer; back up with the profile | a single member cannot survive its own loss; operator's backup |

| Kept durable | Allowed to lapse |
|---|---|
| catalog revisions, sandbox target and state, `expiresAt`, reservation, external id, ownership proof, epoch, idempotency keys, operations, outbox | runner presence, controller lease; a lapse never deletes a durable record (in etcd never attach durable keys to a lease) |

Capacity is released only after `ConfirmRemoval`. An unavailable store stops new allocations; there is no
fallback to the other adapter. Switching adapters is a drained migration, never a failover. The conformance
suite runs against both.

## OpenShell driver

| Concern | Rule |
|---|---|
| Identity | gateway, workspace, name and OpenShell's immutable id; a same-named foreign instance is never deleted |
| Workload | exactly one mode: `NativeTemplate` (a gateway template) or `InlineWorkload` (image and resources); never a template plus a resource override |
| Access | credential bindings become OpenShell providers; policy applied and confirmed before `Ready` |
| Status | `Ready` needs the Supervisor; `Ready` may fall back to `Provisioning` after a lost session; `ConfigurationInvalid` is a visible block; `Error` keeps reason and exit code |
| Limits | an accepted field is not proof of enforcement; GPU work only on targets that confirm the allocation |
| Version | reference documentation is v0.1.13 (ADR 0031); newer protocol features are not assumed |

Extensions offered: `network.egressAllowlist`, `credentials.bind`, `files.transfer`, `exec.exitCode`,
`exec.streams`, `session.terminal`; suspend and resume are verified per target version, not assumed.

## Catalog and the Scout example

`sandboxes/templates/analytics/scout-lab/` is the reference example: `template.yaml` (class
`research-lab`, a variant for `openshell`, an HTTP readiness probe on the `marimo` port, intents
`pypi-read` and `github-read`), `Dockerfile`, the Python project, the notebook and
`engines/openshell/base-policy.yaml`. Scout asks the manager for it exactly as any other owner would.
Details of the catalog files are in ADR 0036.

## Safety

- Execution only inside an engine, never on the host (ADR 0015 still holds).
- Secret values never reach events, logs, API bodies, plans or catalog files; only names.
- Default-deny egress; templates opt in by intent; request parameters cannot widen permissions.
- Handwriting and other recognised text are data and never become a sandbox command.
- Limits: `--max-active-sandboxes`, per-file size, idle TTL, validated at boot.

## Observability

`slog` with sandbox id, owner, template, engine, target, phase and correlation id; no command arguments or
file contents. A new SSE event type must be registered in `sse-worker.js` and `realtime.js` (INK-20 rule).
