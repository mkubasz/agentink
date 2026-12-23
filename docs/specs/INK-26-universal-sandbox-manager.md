---
id: INK-26
title: Universal sandbox manager with pluggable engines
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-23
updated: 2026-12-23
tags: [spec/INK-26, area/sandbox, area/platform]
---
<!-- spec-card -->

# INK-26 — Universal sandbox manager with pluggable engines

## Summary
Turn the Scout-only OpenShell sandbox into a **sandbox manager**: one bounded context
(`internal/sandboxes`) that owns the lifecycle of many sandboxes, independent of what runs in them and of
the mechanism that isolates them. Mechanisms plug in as **engines** behind one port; `openshell` is the
first and only real engine in this spec. Scout Lab becomes one **template** (`sandboxes/templates/scout-lab`)
and Scout becomes one **owner**. Decisions: [ADR 0035](../adr/0035-universal-sandbox-manager-and-engine-port.md)
(manager, engine port, capabilities) and [ADR 0036](../adr/0036-sandbox-templates-and-engine-artefacts.md)
(templates, network intents, credentials). Architecture: [`sandboxes.md`](../architecture/sandboxes.md).
Builds on [ADR 0015](../adr/0015-scout-openshell-marimo-python314-sandbox.md) and
[INK-23](INK-23-openshell-encoder-inference-sandbox.md).

## Why
Sandbox code lives inside Scout and speaks OpenShell and Marimo directly, so the encoder server (INK-23)
and agent tasks cannot reuse it, and a second isolation mechanism would mean a second copy. The owner
moved the lab files to `sandboxes/` to start a shared manager and wants it universal: many sandboxes at
once, a controller that does not care which engine runs them, and OpenShell as one engine among possible
ones, together with its own policies and credential providers.

## What
1. **Context.** `internal/sandboxes/` with `domain`, one slice per use case (`create`, `start`, `stop`,
   `delete`, `exec`, `putfile`, `getfile`, `expose`, `list`, `get`), and a controller. No other context
   imports an engine.
2. **Aggregate and events.** A `Sandbox` with the state machine `requested, creating, starting, running,
   stopping, stopped, deleted, failed`, changed only by pure `Decide*` and `Apply`; events
   `sandbox.requested|created|started|stopped|failed|deleted|exec.finished|file.written`.
3. **Controller.** Reconciles wanted and observed state, enforces TTL and the active-sandbox limit,
   serialises transitions per sandbox, and adopts engine resources by label after a hub restart.
4. **Engine port and capabilities.** As in ADR 0035: neutral `Spec`, optional `ExecStream` and `Expose`,
   a `Capabilities` value, and one error vocabulary. A spec an engine cannot honour is refused before
   anything is created.
5. **Engines.** `openshell` (moved and generalised from `internal/scout/manage/sandbox_runner.go`) and
   `fake` (in-memory, deterministic, injectable latency and failures) for tests. A shared conformance
   suite (`enginetest`) runs against both; the real OpenShell run is gated behind a live-check recipe, not
   the default gate.
6. **Templates.** `sandboxes/templates/<id>/template.yaml` (engine-neutral), `sandboxes/engines/openshell/`
   for network-policy fragments and OpenShell credential providers; `scout-lab` is migrated, with the alias
   `python314-uv-marimo` for stored data. `agentink-cli sandbox template lint [id]`.
7. **Owners.** Scout expeditions request a sandbox through `SandboxService.Ensure`; the Scout API keeps
   `/v1/scout/expeditions/{id}/sandbox*` as a façade until the UI moves to `/v1/sandboxes`.
8. **API and CLI.** `GET/POST /v1/sandboxes`, `GET/DELETE /v1/sandboxes/{id}`, `POST .../start|stop|exec`,
   `PUT/GET .../files`, `GET .../events`; `agentink-cli sandbox list|new|start|stop|rm|exec|put|get|logs`.
   Request and response shapes get a JSON schema in `contracts/` first (ADR 0008).
9. **Configuration.** `--max-active-sandboxes` (and env), default engine, and engine availability,
   checked in `cfg.Validate()` with loud boot errors.
10. **Safety.** No secret values in events, logs, API bodies or templates; default-deny egress; execution
    only inside an engine; recognised handwriting is never a command.

## Out of scope
Any engine other than `openshell` and `fake`; snapshots; GPU scheduling; multi-host placement of
sandboxes (INK-19 hosts are a separate seam); a browser UI for the generic manager (a read-only list may
follow); billing or quotas beyond the active-sandbox limit; owner-defined templates from a profile
directory (loader supports it, enabling it is a later slice); changing Marimo or the lab's Python code.

## Clarify
One round, recommended answer first. Not answered yet; the plan proceeds with the recommended answers.

1. **What happens to running sandboxes when the hub stops?**
   a. (Recommended) They keep running; the next hub start adopts them by label and shows them.
   b. They are stopped at shutdown (simpler, loses long jobs such as notebooks mid-run).
2. **Default active-sandbox limit?**
   a. (Recommended) 2 per hub, configurable; starting a third returns a clear `ErrCapacity`.
   b. 1 (safer on small machines); c. no limit.
3. **Does the Scout façade stay?**
   a. (Recommended) Yes, for one release, marked deprecated, then removed with the UI move.
   b. Remove it in this spec and update the UI at once.
4. **Where may a template come from beyond the embedded set?**
   a. (Recommended) Only the embedded catalogue now; the profile directory is accepted by the loader but
      disabled by default.
   b. Profile directory enabled from the start.

## Plan
0. **Move fallout (before any new code).** Fix what the `scout-lab/` to `sandboxes/templates/scout-lab/`
   move broke: `justfile` Python recipes (`test` and lint at lines using `scout-lab`), `mise.toml`
   comment, `internal/scout/domain/sandbox.go` default work directory `./scout-lab`, and the component
   names in `internal/knowledge/domain/{taxonomy,report_mermaid,report_git}.go`. Proof: `just gate` green.
1. **Contracts and docs first.** `contracts/sandbox.schema.json` for `Spec`, `Sandbox`, events and API
   bodies; this spec, ADR 0035 and 0036, the architecture note (this commit, before code).
2. **Domain, tests first.** `Sandbox` aggregate, `Decide*`, `Apply`, `Capabilities`, errors; property-style
   tests for the state machine (no illegal transition, idempotent create, wrong-state `ErrConflict`).
3. **Fake engine and conformance suite.** `engine/fake`, `enginetest.Run`; the controller built against the
   fake (TTL, limits, adoption, serialised transitions) with `just race`.
4. **Template loader.** `template.yaml` schema, aliases, intent resolution, offline validation,
   `agentink-cli sandbox template lint`; migrate `scout-lab` and its two policy fragments.
5. **`openshell` engine.** Move the command pipeline from `scout/manage/sandbox_runner.go`; compose policy
   from fragments (delete `BuildOpenShellPolicy`); credentials via OpenShell providers; map errors;
   run the conformance suite with the exec stub, then one live check (`just smoke-sandbox`).
6. **Wire Scout.** `SandboxService.Ensure`/`PutFile`; reduce `ScoutSandboxConfig`; façade routes; keep
   current Scout sandbox tests green against the fake engine.
7. **API, CLI, config, SSE registration** (`sse-worker.js` and `realtime.js` per INK-20), arch rules in
   `internal/arch` (engine imports), documentation of `agentink-cli sandbox`.
8. **Gate.** `just gate`, `just race`, `just e2e`, then a live expedition on OpenShell; qa records what it
   printed.

## Gate rows
| Proof | Where |
|---|---|
| State machine has no illegal transition | domain tests |
| Every engine passes the same behaviours | `enginetest` on `fake` and `openshell` (stub) |
| Unsupported spec refused before create | manager tests with a reduced-capability fake |
| No secret value in events, logs, API | redaction test over a full lifecycle |
| Hub restart adopts a running sandbox | controller test with a pre-populated fake |
| Scout lab still starts and serves Marimo | live check on OpenShell |

## Log
- 2026-12-23 — opened from the owner's request: universal sandbox manager, engine-independent controller,
  Scout as one template and owner, OpenShell as the first engine; ADR 0035 and 0036 and the architecture
  note drafted, Clarify unanswered.
