# 0035 — Universal sandbox manager with an engine port

- **Status:** proposed
- **Date:** 2026-12-23
- **Spec:** [INK-26](../specs/INK-26-universal-sandbox-manager.md)
- **Builds on:** ADR 0001 (contexts, events, slices), ADR 0002 (layout), ADR 0015 (Scout OpenShell sandbox),
  ADR 0031 (OpenShell exposure)
- **Amends:** ADR 0015 (the runner moves out of Scout)
- **Architecture:** [`sandboxes.md`](../architecture/sandboxes.md)

## Context

Sandboxes exist today only as a Scout feature. `internal/scout/domain/sandbox.go` mixes neutral ideas
(a name, a state, a workspace) with OpenShell specifics (the 19-character name limit, the policy YAML
writer, `--forward`), and `SandboxRunner` in `internal/scout/domain/sandbox_runner.go` is Marimo-shaped
(`ProbeMarimo`, `marimo edit`). INK-22 and INK-23 already need a second kind of sandbox (encoder
inference), and the owner wants to run agent tasks in sandboxes too, on more than one isolation mechanism
over time. The owner moved the Scout lab files to `sandboxes/` to make room for this.

Two words are taken. In OpenShell a *provider* is a credential object attached to a sandbox (see ADR 0031),
so this design never uses "provider" for the mechanism that runs a sandbox. A *runner* is already the
Scout class name and carries Marimo assumptions.

## Decision

1. **A new bounded context, `internal/sandboxes/`** (ADR 0001, ADR 0002). It owns the sandbox lifecycle
   and nothing about what runs inside. Scout, the encoder server and future agent tasks are **owners**
   that ask it for a sandbox through the port `SandboxService`; they never import an engine.
2. **Vocabulary.** An **engine** is the adapter for one isolation mechanism (`openshell` first). A
   **template** is a reusable recipe for one kind of sandbox (image, ports, readiness, network intents,
   bootstrap); Scout Lab is one template. An **owner** is the thing that requested a sandbox (for
   example `scout.expedition/<id>`). The **sandbox manager** is the context as a whole; the **controller**
   is its reconcile loop.
3. **Event-sourced state, pure decider.** A `Sandbox` aggregate with a fixed state machine
   `requested → creating → starting → running → stopping → stopped → deleted`, plus `failed`.
   `Decide*` and `Apply` are pure (zero I/O), as in `internal/agents/domain/decider.go`. Events:
   `sandbox.requested`, `.created`, `.started`, `.stopped`, `.failed`, `.deleted`, `.exec.finished`,
   `.file.written`.
4. **Controller.** A managed `lifecycleUnit` (never a bare goroutine from `cmd/`) reconciles the wanted
   state with what the engine reports: it creates, starts, stops, expires on TTL, enforces the
   active-sandbox limit, and adopts running engine resources after a hub restart by their labels. Engine
   side effects run through `bus.React` on a bounded worker drained in `App.Close()`, and are off on a
   zero-value `config.Config{}` so tests never touch local tools.
5. **The `Engine` port** lives in `internal/sandboxes/domain`, with no engine vocabulary in its types:
   `Create`, `Get`, `Start`, `Stop`, `Delete`, `Exec`, optional `ExecStream`, `PutFile`, `GetFile`,
   optional `Expose`, and `Capabilities()`.
6. **Capabilities, not assumptions.** Each engine declares what it can do: `ExecStream`, `Expose`,
   `Snapshot`, `Persistence` (`none | workspace-on-stop | full`), `NetworkPolicy` (`none | allowlist`),
   `LiveNetworkPolicy`, `CredentialInjection`, `PrivateImages`, `Gpu`, `MaxFileBytes`, `MaxIdle`. The
   manager rejects a `Spec` the chosen engine cannot honour with `ErrUnsupported` before creating
   anything. A missing optional capability is never silently emulated.
7. **One error vocabulary.** Engines map their own failures to `ErrNotFound`, `ErrConflict` (wrong
   state), `ErrCapacity`, `ErrUnsupported`, `ErrAuth`, `ErrRuntimeMissing`, and `ErrTimeout`.
8. **Engines are adapters, not slices.** They live in `internal/sandboxes/engine/<name>/` and import only
   the context's `domain`. `internal/arch` gets a rule: nothing outside `internal/sandboxes/engine/<name>`
   may import that package except `internal/app` (composition root).
9. **Conformance suite and a fake engine.** `internal/sandboxes/enginetest` holds one table of behaviours
   every engine must pass (state machine, idempotent create, wrong-state errors, file limits, TTL,
   capability honesty). `internal/sandboxes/engine/fake` is an in-memory engine with injectable latency
   and failures; it backs every manager, API and Scout test so the gate never needs Docker or OpenShell.
10. **First release: `openshell` and `fake` only.** Other engines are added later, each with its own ADR
    only if it changes the port.

Alternatives considered: generalise `SandboxRunner` in place inside Scout (keeps Marimo and OpenShell
words in a neutral API, and every new owner would depend on Scout); one interface per engine under
`internal/platform` (no lifecycle owner, so every owner reinvents TTL and limits); shell out to a generic
wrapper CLI (no typed errors, no capabilities, hard to test).

## Consequences

- Scout shrinks to a template plus a thin façade; `internal/scout/domain/sandbox*.go` and
  `internal/scout/manage/sandbox*.go` move or disappear in phases (INK-26 plan).
- The port is larger than today's runner, and some capabilities are optional, so callers must check
  `Capabilities()` before using `ExecStream` or `Expose`.
- The gate gets faster and offline because the fake engine replaces the exec-stub runner tests.
- A second engine will expose gaps in the port; that is accepted, and the conformance suite is how those
  gaps become visible early.
