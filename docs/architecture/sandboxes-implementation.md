# Sandboxes: implementation

How the sandbox manager of [INK-50](../specs/INK-50-universal-sandbox-manager.md) is built in Go. The
model, the vocabulary and the reasons are in [`sandboxes.md`](sandboxes.md) and ADR
[0035](../adr/0035-universal-sandbox-manager-and-driver-contract.md),
[0036](../adr/0036-sandbox-catalog-templates-and-the-scout-example.md) and
[0037](../adr/0037-sandbox-state-store-sqlite-and-etcd.md); this note does not repeat them. It describes
the packages, the ports, the numbers that make the controller safe to repeat, and how the fake driver and
the conformance suite prove the behaviour. The remaining phases are planned in
[`docs/plans/sandbox-control.md`](../plans/sandbox-control.md).

Every diagram exists twice: as Mermaid in this file, and as an Excalidraw drawing with a rendered PNG under
[`diagrams/`](diagrams/). The four drawings cover the whole design: the control plane, the lifecycle, the
create sequence, and restart adoption with the crash window. When a diagram changes, change the Mermaid,
the `.excalidraw` file and its PNG together (the same rule as `docs/architecture/diagrams/hub-communication.excalidraw`).

## Status

Each part is marked **built** (exists, with tests, after INK-50 phases 0 to 3) or **planned** (the phase
that builds it). Nothing planned is described as if it existed.

| Part | Package or path | Status |
|---|---|---|
| Scout lab as the example template | `sandboxes/templates/analytics/scout-lab/` | built (phase 0: moved, references fixed) |
| Wire contracts | `contracts/sandboxes/{common,http,catalog,driver,events}/v1` | built (phase 1) |
| Domain: model, `Decide*`, `Apply`, planning, ports | `internal/sandboxes/domain` | built (phase 2) |
| Use-case slices | `internal/sandboxes/<slice>/` | built for plan, create, the five actions, delete, get, list (phase 2); `execute`, `registertarget`, `publishcatalog` planned (phases 5 and 8) |
| In-memory state store | `internal/sandboxes/statestore/memory` | built (phase 2) |
| Fake driver | `internal/sandboxes/driver/fake` | built (phase 3) |
| Conformance suite | `internal/sandboxes/conformance` | built for the driver and the store (phase 3) |
| Controller (reconcile loop) | `internal/sandboxes/controller` | planned (phase 4) |
| Catalog loader and `catalog lint` | `sandboxes/embed.go`, `internal/sandboxes/publishcatalog` | planned (phase 5) |
| SQLite and etcd adapters, outbox relay | `internal/sandboxes/statestore/{sqlite,etcd}` | planned (phase 6) |
| `openshell` driver | `internal/sandboxes/driver/openshell/{gateway,workload,access,status}` | planned (phase 7) |
| HTTP API, `agentink-cli sandbox`, SSE, config, Scout wiring | `internal/web`, `internal/app`, `cmd/` | planned (phase 8) |

## Shape: a Kubernetes-style control plane inside `agentinkd`

The sandbox manager is not a separate process. It is a set of packages that `internal/app` wires into
`agentinkd`, shaped like the Kubernetes control plane: the lifecycle API plays the API server, the
`StateStore` plays etcd, the controller is the reconcile loop, and drivers play the part of kubelets and
cloud controllers. The API and the controller never call each other; they meet only in the store.

```mermaid
flowchart TB
  subgraph clients[Workload clients]
    scout[Scout expeditions]
    cli[agentink-cli sandbox]
    other[INK-47 encoder, agents]
  end

  subgraph hub[agentinkd process]
    api[Lifecycle API - HTTP v1, planned phase 8]
    slices[Use-case slices - plansandbox, createsandbox, actions, deletesandbox, getsandbox, listsandboxes]
    domain[Domain - pure Decide and Apply, planning, ports]
    catalog[Versioned catalog - classes, templates, policies, targets]
    store[(StateStore port - memory now, SQLite or etcd in phase 6)]
    relay[Outbox relay - planned phase 6]
    ctrl[Controller - reconcile loop, planned phase 4]
    eventlog[Hub event log and SSE]
  end

  subgraph drivers[Driver contract v1 - Describe, Validate, EnsureCreated, Observe, EnsureDeleted]
    fake[fake driver - tests]
    openshell[openshell driver - planned phase 7]
    later[later drivers]
  end

  gateway[OpenShell Gateway]

  scout --> api
  cli --> api
  other --> api
  api --> slices
  slices --> domain
  slices --> catalog
  slices -->|CommitIntent| store
  ctrl -->|ClaimWork, CommitObservation, ConfirmRemoval| store
  store -->|ObserveChanges, ListPending| ctrl
  ctrl --> domain
  ctrl --> fake
  ctrl --> openshell
  ctrl --> later
  openshell --> gateway
  store -->|outbox rows| relay
  relay --> eventlog
```

Drawing: [`sandboxes-control-plane.excalidraw`](diagrams/sandboxes-control-plane.excalidraw), rendered as [`sandboxes-control-plane.png`](diagrams/sandboxes-control-plane.png).

## Package map

```
contracts/sandboxes/
  common/v1/   defs.schema.json                         shared ids, states, phases, capabilities
  http/v1/     sandbox, sandbox-list, create-sandbox-request, action-request,
               sandbox-plan-request, resolved-plan, operation, problem
  catalog/v1/  class, template, policy, target
  driver/v1/   capability-report, validate-result, ensure-created, observation, ensure-deleted
  events/v1/   envelope
internal/sandboxes/
  domain/          vocabulary, Sandbox, Operation, catalog model, Target, planning,
                   events, Decide*, Apply, NextStep, the Driver and StateStore ports
  plansandbox/     resolve a request into a ResolvedPlan, no allocation
  createsandbox/   plan again, then CommitIntent; answers with sandbox and operation ids
  startsandbox/ stopsandbox/ suspendsandbox/ resumesandbox/ renewsandbox/
                   one action each: If-Match, capability check, CommitIntent
  deletesandbox/   Delete wins over earlier intent
  getsandbox/ listsandboxes/
  statestore/memory/   in-memory StateStore, the reference behaviour for the real adapters
  driver/fake/         in-memory engine with injectable faults
  conformance/         RunDriver and RunStateStore suites; Gate-row acceptance tests
```

Every slice has `command.go` (the input), `handler.go`, `events.go` (the event types it can emit) and
tests. The shared wire contracts sit in the root `contracts` package (one embedded schema set and one
`Validate`, ADR 0008), so slices keep importing only `contracts`, their own `domain` and
`internal/platform`.

### Import rule

ADR 0001 holds unchanged, and `internal/arch` gains the rule ADR 0035 announced:

| Package | May import |
|---|---|
| `internal/sandboxes/domain` | the standard library, `contracts`, `internal/platform/...` |
| a slice, `statestore/*`, `driver/*`, `conformance` | `internal/sandboxes/domain` and the above |
| `internal/sandboxes/driver/*` and `statestore/*` | imported only by `internal/app` (and by tests) |

The general rule already gives the last row (a slice, an adapter and `conformance` may import only the
domain, never each other); `internal/arch` pins it with explicit cases. Test files are outside the rule,
which is how the conformance acceptance tests reach the slices, the fake driver and the memory store
together.

## The domain

### Model

| Type | Holds |
|---|---|
| `Sandbox` | id, owner label, pinned `ResolvedPlan`, `Desired`, `Generation`, `ResourceVersion`, `ExpiresAt`, `Status`, `Binding`, `Reservation`, event `Sequence` |
| `Status` | `Phase`, `Conditions`, `ObservedGeneration`, `RuntimeEpoch`, `ObservedAt`, `LastConfirmedAt`, `LastOperationID`, `Reason`, `ExitCode` |
| `Binding` | private runtime binding: `AllocationKey` (stable, derived from the sandbox id), `ExternalID`, `OwnershipProof` |
| `Reservation` | target id and whether capacity is held; released only by `ConfirmRemoval` |
| `Operation` | id, sandbox id, action, generation, state, attempt, error code, correlation id, times |
| `Class`, `Template`, `Variant`, `Policy` | the catalog model; loading files is phase 5 |
| `Target`, `CapabilityReport` | a registered engine instance and what it confirmed, with `ValidUntil` |
| `ResolvedPlan` | class and template revisions, target, engine, variant, workload mode, resources, effective capabilities, network intents, credential **names**, policy digest, fingerprint, rejected variants |

### Pure functions

All decisions are functions of their inputs, with no clock, store or engine inside; the caller passes `now`
and the ids. Each `Decide*` returns events, and `Apply` folds one event into a `Sandbox`, so a replay of
the stored events rebuilds the record.

| Function | Decides |
|---|---|
| `DecidePlan` | template, parameters, TTL, class rules, variants against targets; a capability counts only if the driver declares it, the target confirmed it in a fresh report and the policy allows it; a native template with a resource override is rejected |
| `DecideCreate` | the first events of a sandbox from a plan: `sandbox.requested`, generation 1, reservation held |
| `DecideAction` | `start`, `stop`, `suspend`, `resume`, `renew`: safe retry when the target is reached, conflict in a transitional phase, `UnsupportedCapability` when the plan lacks the extension |
| `DecideDelete` | Delete wins: new generation, desired `Deleted`, earlier in-flight operation superseded |
| `DecideExpire` | TTL passed: desired becomes `Deleted`, `sandbox.expired` |
| `NextStep` | for the controller, from the record and a fresh observation: `None`, `Create`, `Start`, `Stop`, `Suspend`, `Resume`, `Delete`, `ConfirmRemoval`, or `Review`; a sandbox that existed and vanished is never recreated |
| `DecideStep` | the controller starts a step: transitional phase, and a new `RuntimeEpoch` for steps that start a runtime lifetime (create, start, resume) |
| `DecideObservation` | what an `Observe` result means; rejects a stale generation or epoch; `Unknown` on a lost answer; `NeedsReview` on a foreign or undecidable result, signalled once (a repeat is a heartbeat); an unchanged answer is only the internal `sandbox.observed` heartbeat |
| `DecideRemoval` | the release of the reservation, only on a confirmed absence of the right allocation |
| `AllocationLabels` | the labels sent to the engine: the sandbox's labels plus `agentink.dev/sandbox` and `agentink.dev/ownership-proof`, which a restarted hub adopts by |

Three small helpers in `domain/usecase.go` are the only domain functions that call a port. They hold no
lifecycle rule and keep the action slices identical in their I/O order: `Replay` (a repeated
idempotency key), `LoadForChange` (`If-Match` against `resourceVersion`, then the last operation) and
`CommitChange` (nothing for a safe retry, otherwise one `CommitIntent`).

### Lifecycle

Desired states are `Running`, `Stopped`, `Suspended` and `Deleted`. The phases below are observed; the
transitional ones are entered by `DecideStep` and left by `DecideObservation`. `Starting` is the draft's
phase for a start after a stop; it was missing from the phase list of `sandboxes.md` and is added there.

```mermaid
stateDiagram-v2
  [*] --> Pending: create accepted
  Pending --> Provisioning: step Create
  Provisioning --> Ready: observed ready
  Provisioning --> Failed: create failed
  Ready --> Provisioning: supervisor session lost
  Ready --> Stopping: step Stop
  Stopping --> Stopped: observed stopped
  Stopped --> Starting: step Start
  Starting --> Ready: observed ready
  Ready --> Suspending: step Suspend
  Suspending --> Suspended: observed suspended
  Suspended --> Resuming: step Resume
  Resuming --> Ready: observed ready
  Resuming --> Failed: memory not restored
  Ready --> Completed: main process exited 0
  Ready --> Failed: main process failed
  Ready --> Unknown: observation lost
  Unknown --> Ready: observed again
  Ready --> Deleting: desired Deleted
  Stopped --> Deleting: desired Deleted
  Suspended --> Deleting: desired Deleted
  Completed --> Deleting: desired Deleted
  Failed --> Deleting: desired Deleted
  Unknown --> Deleting: desired Deleted
  Pending --> Deleting: desired Deleted
  Deleting --> Deleting: still visible, reservation held
  Deleting --> Deleted: absence confirmed, reservation released
  Deleted --> [*]
```

Drawing: [`sandboxes-lifecycle.excalidraw`](diagrams/sandboxes-lifecycle.excalidraw), rendered as [`sandboxes-lifecycle.png`](diagrams/sandboxes-lifecycle.png).

Any non-terminal phase may become `Unknown` when an observation is lost, and any phase except `Deleted`
may move to `Deleting`; the diagram shows the common edges only. `Deleted` is irreversible for an id.

### Three numbers, and the claim lease

| Number | Bumped by | Guards against |
|---|---|---|
| `generation` | every accepted intent (create is 1; each action and delete adds 1) | an observation or step for an intent that was replaced; `CommitObservation` rejects a lower generation |
| `runtimeEpoch` | `DecideStep` for a step that starts a runtime lifetime (create, start, resume) | a late answer from an earlier lifetime of the process, and executions or sessions bound to it |
| `resourceVersion` | every committed write of the record | lost updates through the API: it is the ETag, `If-Match` compares it |
| claim `Lease` | every successful `ClaimWork` | a controller that lost its claim writing afterwards (a fencing token) |

The draft says "ClaimWork returns an epoch". Here that number is the claim's `Lease`; `runtimeEpoch` keeps
the meaning ADR 0035 gives it, one lifetime of the process. `CommitObservation` checks all three that apply:
current lease, generation not lower, epoch not lower.

## The `StateStore` port

The six operations of ADR 0037, plus two small read ports the slices and the relay need.

| Operation | Contract |
|---|---|
| `CommitIntent(Intent)` | one atomic write: sandbox record, operation(s), idempotency record, outbox events, reservation. A repeated key with the same request fingerprint returns the stored result (`Replayed`); a different fingerprint is `ErrIdempotencyMismatch`. Create needs the id to be new; a change needs `ExpectedVersion` to equal `resourceVersion` (`ErrVersionConflict`). The active-sandbox limit is checked in the same write (`ErrQuotaExceeded`). |
| `ClaimWork(id, holder, until)` | a lease on one sandbox for one controller; returns the record and a new `Lease`; `ErrClaimHeld` while another holder's lease is valid |
| `CommitObservation(claim, Update)` | writes the controller's result; rejects a stale lease, generation or epoch |
| `ListPending()` | every sandbox for which `NextStep` is not `None`: rebuilds the queue at start and on the periodic scan |
| `ObserveChanges(ctx)` | a lossy notification channel after each commit; a lost notice is found by the next `ListPending` |
| `ConfirmRemoval(claim, Update)` | the only path that releases a reservation; needs desired `Deleted` and a confirmed absence |
| `Get`, `GetOperation`, `List`, `FindIdempotent`, `ActiveOn` (`SandboxReader`) | reads for `getsandbox`, `listsandboxes`, the slices that load before they decide, the idempotency replay before planning, and the per-target reservation count the planner sees |
| `ReadOutbox`, `AckOutbox` (`Outbox`) | the relay reads committed events in order and acknowledges published ones |

### Adapters

| Adapter | Status | Notes |
|---|---|---|
| `statestore/memory` | built | one mutex, maps, a slice as the outbox; the reference behaviour; used by every test |
| `statestore/sqlite` | planned (phase 6) | `modernc.org/sqlite`, WAL, immediate transactions, row versions, migrations embedded and forward-only, outbox table |
| `statestore/etcd` | planned (phase 6) | revision-compare transactions, watch from R+1, re-read after compaction, leases only for presence and claims |

All three must pass `conformance.RunStateStore`; the etcd run needs a local etcd and runs in its own recipe.

## Flows

### Create

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant A as Lifecycle API - phase 8
  participant S as createsandbox slice
  participant D as domain
  participant ST as StateStore
  participant K as Controller - phase 4
  participant DR as Driver
  participant R as Outbox relay - phase 6
  participant E as Event log and SSE

  C->>A: POST /v1/sandboxes with Idempotency-Key
  A->>S: CreateSandbox command
  S->>D: DecidePlan, then DecideCreate
  D-->>S: ResolvedPlan and sandbox.requested
  S->>ST: CommitIntent - record, operation, key, reservation, outbox
  ST-->>S: committed, or Replayed for the same key
  S-->>A: sandbox id and operation id
  A-->>C: 202 Accepted
  ST-->>K: ObserveChanges notice
  K->>ST: ClaimWork
  ST-->>K: record and Lease
  K->>D: NextStep is Create, DecideStep
  K->>ST: CommitObservation - Provisioning, new runtimeEpoch
  K->>DR: EnsureCreated with the allocation key
  DR-->>K: handle, or uncertain
  K->>DR: Observe by allocation key
  DR-->>K: present and ready
  K->>D: DecideObservation
  K->>ST: CommitObservation - Ready, operation Succeeded
  ST->>R: outbox rows
  R->>E: sandbox.requested, sandbox.phase.changed, sandbox.ready
```

Drawing: [`sandboxes-create.excalidraw`](diagrams/sandboxes-create.excalidraw), rendered as [`sandboxes-create.png`](diagrams/sandboxes-create.png).

Nothing touches an engine before step 14, after the intent is committed. Steps 2 to 7 (the slice, the
domain and the memory store) are built; the HTTP edges (1 and 8) are phase 8; steps 9 onwards are the
controller of phase 4 and the relay of phase 6, exercised today by conformance tests that call the same
domain functions, the memory store and the fake driver by hand.

### Restart adoption and a crash between intent and engine call

```mermaid
sequenceDiagram
  autonumber
  participant ST as StateStore
  participant K as Controller after restart
  participant D as domain
  participant DR as Driver

  Note over ST: Case A - the hub stopped after CommitIntent, before EnsureCreated
  K->>ST: ListPending at start
  ST-->>K: sandbox with generation 1, observed 0, no binding
  K->>ST: ClaimWork
  K->>DR: Observe by allocation key
  DR-->>K: absent
  K->>D: NextStep is Create
  K->>DR: EnsureCreated with the same allocation key
  DR-->>K: one allocation

  Note over ST: Case B - the hub stopped while the sandbox kept running
  K->>ST: ListPending at start
  ST-->>K: sandbox Ready, lease of the old process expired
  K->>ST: ClaimWork - new Lease
  K->>DR: Observe by allocation key and ownership proof
  DR-->>K: present, proof matches
  K->>D: DecideObservation - adopted, not recreated
  K->>ST: CommitObservation

  Note over ST: Case C - a create answer was lost and the engine is unsure
  K->>DR: Observe by allocation key
  DR-->>K: undecidable, or same name with a foreign proof
  K->>D: DecideObservation - NeedsReview, operation Reconciling
  K->>ST: CommitObservation - no second EnsureCreated
```

Drawing: [`sandboxes-restart-and-crash.excalidraw`](diagrams/sandboxes-restart-and-crash.excalidraw), rendered as [`sandboxes-restart-and-crash.png`](diagrams/sandboxes-restart-and-crash.png).

The allocation key is derived from the sandbox id, so every repeat of `EnsureCreated` asks the engine for
the same allocation, and the driver answers with the existing one. A same-named instance whose ownership
proof differs is foreign: it is never deleted and never adopted; the sandbox gets `NeedsReview`.

## Fake driver and conformance

`driver/fake` is an in-memory engine that implements the five operations and, when configured, the
`power.stopStart` and `memory.suspendResume` extensions. Its knobs reproduce the Gate rows:

| Knob | Reproduces |
|---|---|
| declared and confirmed capabilities | a driver without `exec.streams` or `power.stopStart` |
| `DropNextCreateAnswer()` | the gateway does not answer, but the allocation exists |
| `LingerAfterDelete(n)` | delete accepted, resource still visible for `n` observations |
| `PlantForeign(key)` | a different instance already holds the name |
| `SetUnreachable(true)` | the target does not answer: `Observe` is `Unknown` (never absent), `Describe` fails so planning skips the target |
| `Vanish(key)` | the runtime was lost behind the hub's back |
| a hub restart | `fake.New(engine, ...)`: a new driver value over the same `Engine`, which keeps its allocations |
| `Engine.Secret(key, name)` | credential values reach the engine only, so the redaction test can look for them everywhere else |

`internal/sandboxes/conformance` has two reusable suites, written against the ports only:

- `RunDriver(t, newHarness)` runs the driver contract scenarios: a current report within the declared
  extensions and valid against `driver/v1/capability-report`, a repeated create returning the same
  allocation, an unknown key observed as absent, a foreign instance observed as foreign and refused by
  delete, an idempotent delete that ends absent (lingering allowed), `Validate` naming what the target
  cannot give, and stop/start keeping the allocation when `power.stopStart` is declared. A harness that
  cannot plant a foreign instance, or a driver without the extension, skips that scenario with a reason,
  so the same suite later runs against the `openshell` driver. The fault scenarios that need the fake's
  knobs (lost answer, unreachable target) are in the fake's own tests and in the acceptance tests.
- `RunStateStore(t, newStore)` runs the store scenarios (identical creates, idempotency mismatch, version
  conflict, quota, interrupt after intent found by `ListPending`, lost notification found by the scan,
  stale lease, epoch and generation rejected, removal only after confirmation).

`acceptance_test.go` in the same folder walks the Gate rows of INK-50, one test per row, through the
slices, the memory store and the fake driver. The controller does not exist yet, so `harness_test.go` holds
a test-only reconcile pass (claim, observe, `DecideObservation`, `NextStep`, `DecideStep`, commit, engine
call, or `DecideRemoval` and `ConfirmRemoval`). It is not the phase-4 controller: no workers, backoff,
watch or lease renewal; it only shows that the pure functions and the ports compose as the flows above
say. The rows that need parts not built yet are skipped with the phase that enables them: "Database newer
than the binary" (phase 6) and "Scout lab starts and serves Marimo" (phase 7 live check).

## Rules the code keeps

- No secret value in the domain at all: plans and events carry credential names; the redaction test runs
  a whole lifecycle with a credential value known only to the fake engine and searches the API view, the
  plan, the operation, the create result, every outbox row and the structured (JSON `slog`) log for it.
  `domain.Secret` prints and marshals as `[redacted]`.
- The word "provider" is not used for any of our own types; an OpenShell provider appears only inside the
  `openshell` driver (phase 7).
- Recognised handwriting is never a sandbox command: no slice takes free text as a command.
- The controller will be a managed `lifecycleUnit` with side effects through `bus.React`, off on a
  zero-value `config.Config{}` (phase 4 and 8).
