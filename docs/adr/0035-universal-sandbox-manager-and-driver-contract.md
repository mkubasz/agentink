# 0035 — Universal sandbox manager, engines, drivers and the `internal/sandboxes` namespace

- **Status:** proposed
- **Date:** 2026-12-23
- **Spec:** [INK-50](../specs/INK-50-universal-sandbox-manager.md)
- **Builds on:** ADR 0001 (contexts, events, slices), ADR 0002 (layout), ADR 0008 (contracts), ADR 0015
  (Scout sandbox), ADR 0031 (OpenShell exposure, provider profiles)
- **Amends:** ADR 0015 (the runner moves out of Scout)
- **Architecture:** [`sandboxes.md`](../architecture/sandboxes.md)
- **Source design:** the owner's architecture draft "Zarządzanie cyklem życia sandboxów w Go" v0.2
  (2026-12-23, kept outside the repository). This ADR adopts its model and records where AgentInk differs.

## Context

Sandboxes exist only as a Scout feature. `internal/scout/domain/sandbox.go` mixes neutral ideas with
OpenShell and Marimo specifics, and `SandboxRunner` is Marimo-shaped. INK-23 needs a second kind of
sandbox, agent tasks need more, and the owner wants several isolation mechanisms over time, with OpenShell
first. The draft describes a standalone `sandbox-control` service (HTTP API, catalog, controller, drivers,
remote runners, an etcd or DuckDB state store). Its folder skeleton (`cmd/`, `contracts/`, `internal/`
with `platform`, `catalog`, `runtime`, `policy`...) overlaps names that already exist in this repository,
and it is a skeleton only: the 74 files in the draft's `sandbox-control/` folder are READMEs, with no Go code.

Two words are taken: in OpenShell a *provider* is a credential object (ADR 0031), so this design never
uses "provider" for engine registrations or for credentials of our own.

## Decision

1. **One bounded context, namespaced.** Everything from the draft lands under `sandboxes`, never at a
   top-level name that already exists: Go code in `internal/sandboxes/`, wire contracts in
   `contracts/sandboxes/`, declarative data and the example template in `sandboxes/`. `internal/platform`
   is reused (logging, secrets, vault, httpapi), not copied.
2. **The sandbox manager runs inside `agentink-service`, owner decision.** No `sandboxd` process, now or
   as a profile of this design. The
   draft's `cmd/sandboxd` and `cmd/sandbox-runner` are not created; a remote runner is a later step and
   must reuse the INK-19 host link instead of adding a second gRPC channel (own ADR when it comes).
3. **Vocabulary** (the draft's, with "provider" removed):

   | Term | Meaning |
   |---|---|
   | **Engine** | Technology family with its own lifecycle semantics: `openshell`. |
   | **Driver** | Adapter that maps the neutral contract to one engine's protocol. |
   | **Target** | A registered instance of an engine: a gateway address or runner pool, limits, a credential reference. (The draft's `RuntimeProvider`.) |
   | **Credential binding** | Access a process inside the sandbox may use. For OpenShell the driver maps it to an OpenShell provider. (The draft's `CredentialProvider`.) |
   | **Class** | Custom kind of environment: isolation rules, requirements, allowed engines. |
   | **Template** | Versioned recipe: a class, parameters and variants per engine. |
   | **Sandbox / Execution / Operation / Artifact** | Instance; one process run inside it; one asynchronous infrastructure change; a recorded output. |
4. **Driver contract v1** is the draft's five operations: `Describe`, `Validate`, `EnsureCreated`,
   `Observe`, `EnsureDeleted`. They are idempotent and reconcile-shaped, so the controller can repeat
   them after a crash. Everything else is an optional **extension** negotiated by name:
   `power.stopStart`, `memory.suspendResume`, `lifetime.renew`, `exec.exitCode`, `exec.streams`,
   `exec.cancel`, `session.terminal`, `files.transfer`, `network.egressAllowlist`, `credentials.bind`,
   `gpu.compute`. A capability must be declared by the driver, confirmed on the target and allowed by
   policy; an unknown feature never satisfies a hard requirement.
5. **Desired state and the controller.** Desired states are `Running`, `Stopped`, `Suspended`, `Deleted`.
   Only the controller mutates an engine. It carries `generation` (intent), `runtimeEpoch` (one lifetime
   of the process) and `resourceVersion` (record version), takes at most one step per sandbox at a time,
   and treats a lost connection as `Unknown`, never as proof of absence. Delete wins over earlier intent.
   The controller is a managed `lifecycleUnit`; side effects run through `bus.React` on a bounded worker
   drained in `App.Close()` and default off on a zero-value `config.Config{}`.
   **Shape of the control plane** (from the draft's diagrams, all in one process): a client calls the
   *lifecycle API*; *placement and policy* validate the request against the *versioned catalog* and choose
   a target; the intent is committed to the *state store*; the *controller* and the store talk in both
   directions (the controller claims work and commits observations); the controller reaches engines only
   through the *runtime driver contract* (`Describe`, `Validate`, `EnsureCreated`, `Observe`,
   `EnsureDeleted`), implemented by the `openshell` driver now and by further drivers later.
6. **Slices, not horizontal packages.** ADR 0001 and 0002 apply. The draft's packages map to
   `internal/sandboxes/domain` (sandbox, catalog model, target, policy, placement, operation, the driver
   and state-store ports, all pure `Decide*`/`Apply`), one slice per use case
   (`createsandbox`, `startsandbox`, `stopsandbox`, `suspendsandbox`, `resumesandbox`, `renewsandbox`,
   `deletesandbox`, `execute`, `plansandbox`, `registertarget`, `publishcatalog`, `listsandboxes`,
   `getsandbox`), the controller, and driver packages under `internal/sandboxes/driver/<engine>/`. The full
   mapping is in the architecture note.
7. **First release:** the `openshell` driver and an in-memory `fake` driver for tests. Not in this release:
   MXC and Windows Sandbox, Kubernetes Agent Sandbox, OpenSandbox, E2B, the runner channel, external
   (out-of-process) drivers. The contract already leaves room for them.
8. **Conformance.** `internal/sandboxes/conformance` holds scenarios every driver must pass (idempotent
   create, duplicate suppression, unsupported capability refused at planning, ambiguous create reconciled,
   delete confirmed before the reservation is released, foreign instance never deleted). The `fake` driver
   backs every manager, API and Scout test, so `just gate` needs neither Docker nor OpenShell.
9. **Scope differences from the draft**, on purpose: no multi-project tenancy prefix (a profile is one
   owner, INK-25; ownership is a label such as `scout.expedition/<id>`), and the state store follows
   [ADR 0037](0037-sandbox-state-store-sqlite-and-etcd.md) (SQLite by default, etcd as the second adapter; no DuckDB).

Alternatives considered: build the draft as a separate service now (a second deployable and state store
before there is a second engine); keep growing the Scout runner (neutral API with Marimo and OpenShell
words inside, every owner depends on Scout); a richer imperative driver (`Create`, `Start`, `Stop`...) as
the core contract (not safe to repeat after a crash, and hides which operations are optional).

## Consequences

- `internal/scout/domain/sandbox*.go` and `internal/scout/manage/sandbox*.go` shrink to a consumer of the
  manager and are removed in phases (INK-50 plan).
- The contract is larger than the old runner; extensions mean every caller checks capabilities first.
- `internal/arch` gains rules: only `internal/app` imports `internal/sandboxes/driver/*`; drivers import
  only `internal/sandboxes/domain`.
- The draft stays the reference for later engines; this ADR must be amended when one is added only if the
  contract changes.
