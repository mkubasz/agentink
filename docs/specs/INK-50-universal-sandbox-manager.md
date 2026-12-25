---
id: INK-50
title: Universal sandbox manager with pluggable engines
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-23
updated: 2026-12-23
tags: [spec/INK-50, area/sandbox, area/platform]
---
<!-- spec-card -->

# INK-50 — Universal sandbox manager with pluggable engines

## Summary
Turn the Scout-only OpenShell sandbox into a **sandbox manager**: one bounded context
(`internal/sandboxes`) that owns the lifecycle of many sandboxes, independent of what runs in them and of
the mechanism that isolates them. Mechanisms plug in as **engines**, reached through **drivers** with one
small contract and optional extensions; `openshell` is the first and only real engine in this spec. The
current Scout Lab becomes an **example template** in a catalog (`sandboxes/catalog/templates/analytics/scout-lab`),
and Scout expeditions become one **owner** among others. The model comes from the owner's architecture draft
"Zarządzanie cyklem życia sandboxów w Go" v0.2 (2026-12-23, kept outside the repository), adapted to this
repository's layout. Decisions: [ADR 0035](../adr/0035-universal-sandbox-manager-and-driver-contract.md)
(manager, vocabulary, driver contract, namespacing), [ADR 0036](../adr/0036-sandbox-catalog-templates-and-the-scout-example.md)
(catalog, templates, network intents, credential bindings) and
[ADR 0037](../adr/0037-sandbox-state-store-sqlite-and-etcd.md) (state store: SQLite and etcd). Architecture:
[`sandboxes.md`](../architecture/sandboxes.md). Builds on
[ADR 0015](../adr/0015-scout-openshell-marimo-python314-sandbox.md); related:
[INK-47](INK-47-openshell-encoder-inference-sandbox.md) (a second template) and
[INK-24](INK-24-an-agent-in-an-openshell-sandbox-as-a-host.md) (an agent in a sandbox as a host).

## Why
Sandbox code lives inside Scout and speaks OpenShell and Marimo directly, so the encoder server (INK-47),
a sandboxed agent host (INK-24) and later agent tasks cannot reuse it, and a second isolation mechanism
would mean a second copy. The owner wants many sandboxes at once, a controller that does not care which
engine runs them, and OpenShell as the first of several engines, with its own network policies and
credential providers kept inside the OpenShell driver. The draft's folder skeleton overlaps existing names
(`cmd`, `contracts`, `internal/platform`, `catalog`...), so everything is namespaced under `sandboxes`.

## What
1. **Namespacing.** Go in `internal/sandboxes/`, wire contracts in `contracts/sandboxes/<area>/v1`,
   declarative data and templates in `sandboxes/`. `internal/platform` is reused, not duplicated. No new
   `cmd/` binary: the manager runs inside `agentinkd`; `agentink-cli sandbox ...` is the client.
2. **Model.** Sandbox, Execution, Operation, Artifact, Class, Template (immutable revisions), Policy, and
   **Target** (a registered instance of an engine) with **credential bindings**. "Provider" is not used for
   any of our own concepts; it stays an OpenShell word.
3. **Driver contract v1.** `Describe`, `Validate`, `EnsureCreated`, `Observe`, `EnsureDeleted`, all
   idempotent, plus named optional extensions (`power.stopStart`, `memory.suspendResume`,
   `lifetime.renew`, `exec.*`, `session.terminal`, `files.transfer`, `network.egressAllowlist`,
   `credentials.bind`, `gpu.compute`). A capability must be declared by the driver, confirmed on the
   target and allowed by policy.
4. **Planning.** `POST /v1/sandbox-plans` resolves class, template revision, target, variant and policy to
   a `ResolvedPlan` with rejected variants and reasons; creating re-checks, reserves and pins revisions.
5. **Controller.** Desired states `Running|Stopped|Suspended|Deleted`; `generation`, `runtimeEpoch`,
   `resourceVersion`; one step at a time per sandbox; `Unknown` on lost observation; Delete wins; TTL moves
   the target to `Deleted` and cleanup survives a restart; an ambiguous create is reconciled by its stable
   key and ownership proof, never duplicated (`NeedsReview` when undecidable).
6. **State** of the sandbox control plane only (as etcd serves the Kubernetes control plane; the rest of
   AgentInk does not use it) sits behind a `StateStore` port with two adapters shipped in release 1:
   embedded **SQLite** (default; `sandboxes.sqlite`, pure-Go `modernc.org/sqlite`) and **etcd** (an external
   local service the operator runs, chosen with `--sandbox-store`); one per hub, no automatic fallback. Public
   events leave through a transactional outbox (ADR 0037). No durable DuckDB file.
7. **Engines now:** the `openshell` driver (gateway, workload, access, status parts of the draft) and an
   in-memory `fake` driver. A conformance suite (`internal/sandboxes/conformance`) runs against both; one
   live OpenShell check is a separate recipe, not part of `just gate`.
8. **Catalog.** `sandboxes/catalog/{classes,policies,targets,extensions,templates,engines}`, embedded in the
   binary; Scout Lab is the reference example template (alias `python314-uv-marimo`); network intents map
   to OpenShell policy fragments; `agentink-cli sandbox catalog lint`.
9. **API and CLI.** `GET /v1/engines`, `/v1/targets`, `/v1/{classes|templates|policies}`, `POST
   /v1/sandbox-plans`, `/v1/sandboxes` (create 202, get, list, `actions/{start|stop|suspend|resume|renew}`,
   delete), `/v1/operations/{id}`, executions and cancel, `/v1/sandboxes/{id}/events` (SSE with
   `Last-Event-ID`), artifacts. Mutations take `Idempotency-Key`; changes to existing records take
   `If-Match`; errors are `application/problem+json`. Shapes get JSON schemas first (ADR 0008).
10. **Scout as an owner.** Expedition sandboxes call the manager with `analytics/scout-lab`; the
    `/v1/scout/expeditions/{id}/sandbox*` endpoints stay as a façade until the UI moves.
11. **Safety.** No secret value in events, logs, API bodies, plans or catalog files; default-deny egress;
    execution only inside an engine; request parameters cannot widen permissions; recognised handwriting is
    never a command; `cfg.Validate()` checks the sandbox flags at boot.

## Out of scope
Engines other than `openshell` and `fake` (MXC and Windows Sandbox, Kubernetes Agent Sandbox, OpenSandbox,
E2B); the runner channel and out-of-process drivers (a remote runner must reuse the INK-19 host link, own
ADR); installing or operating etcd for the owner (the adapter only connects); a store shared by several hubs; a multi-project tenancy prefix; Parquet export of history; GPU scheduling;
snapshots beyond `memory.suspendResume` on engines that offer it; a browser UI for the manager (a read-only
list may follow); owner-published catalog revisions from a profile directory (loader supports it, disabled
by default); changing Marimo or the lab's Python code; the sandboxed agent host itself (INK-24).

## Clarify
One round, recommended answer first. Not answered yet; the plan proceeds with the recommended answers.

1. **State store.** *Decided by the owner (2026-12-23):* the control-plane store is only for sandboxes and
   both adapters ship in release 1, SQLite by default and etcd by flag (ADR 0037). Left open: the SQLite
   driver, `modernc.org/sqlite` (pure Go, recommended, no C toolchain) or a CGO driver such as
   `mattn/go-sqlite3`; and whether the installers offer to set up a local etcd (recommended: no, document it).
2. **Where does the draft's `sandboxd` run?** *Decided by the owner (2026-12-23):* inside `agentinkd`,
   no separate process. Left open: remote runners later over the INK-19 host link (recommended) or their own
   gRPC channel as in the draft.
3. **Running sandboxes when the hub stops.**
   a. (Recommended) They keep running; the next start adopts them by label and ownership proof.
   b. They are stopped at shutdown.
4. **Default active-sandbox limit.**
   a. (Recommended) 2 per hub, configurable; the third request gets `QuotaExceeded`.
   b. 1; c. none.
5. **Scout façade.**
   a. (Recommended) Keep for one release, deprecated, then remove with the UI move.
   b. Remove now and move the UI in this spec.
6. **The draft itself.**
   a. (Recommended) Commit it as `docs/research/architektura-sandbox-go.md` (Polish allowed there), so the
      ADRs can link to it.
   b. Keep it outside the repository (`.research/` is git-ignored).

## Plan
Implementation note with diagrams: [`sandboxes-implementation.md`](../architecture/sandboxes-implementation.md)
(what is built and what is planned); detail of phases 4 to 9: [`docs/plans/sandbox-control.md`](../plans/sandbox-control.md).

0. **Move fallout (before new code).** Fix what moving `scout-lab/` to
   `sandboxes/catalog/templates/analytics/scout-lab/` broke: `justfile` Python recipes, `mise.toml`
   comment, the default work directory in `internal/scout/domain/sandbox.go`, and the component names in
   `internal/knowledge/domain/{taxonomy,report_mermaid,report_git}.go`. Proof: `just gate` green.
   *Done 2026-12-24* (the move itself was still to do on `develop`; the Knowledge component is now
   `sandboxes`).
1. **Documents and contracts first.** This spec, ADR 0035-0037, `docs/architecture/sandboxes.md`, and JSON
   schemas under `contracts/sandboxes/{http,catalog,driver,events}/v1`. *Done 2026-12-24*: 19 schemas plus
   shared `common/v1/defs`, with valid and invalid examples, in the root `contracts` package.
2. **Domain, tests first.** Sandbox, plan, operation, target, policy; `Decide*` and `Apply`; state-machine
   and idempotency properties; `statestore` port with its six operations and an in-memory adapter.
   *Done 2026-12-24*: `internal/sandboxes/domain`, `statestore/memory`, and ten slices (`plansandbox`,
   `createsandbox`, `start|stop|suspend|resume|renewsandbox`, `deletesandbox`, `getsandbox`,
   `listsandboxes`); `execute`, `registertarget` and `publishcatalog` wait for phases 5 and 8.
3. **Fake driver and conformance suite.** Every scenario in the acceptance tables below runs against `fake`.
   *Done 2026-12-24*: `driver/fake`, `conformance.RunDriver`, `conformance.RunStateStore`, and one
   acceptance test per Gate row; "Database newer than the binary" (phase 6) and the live Scout lab row
   (phase 7) are skipped with their phase. The acceptance tests drive a test-only reconcile pass, not the
   phase-4 controller.
4. **Controller** against the fake: generations, epochs, reconcile after interruption, TTL, quota, adoption
   after restart, `just race`.
5. **Catalog loader.** Schemas, immutable revisions, aliases, intent resolution, `catalog lint`; migrate
   `scout-lab` and its policy fragments.
6. **State store adapters.** SQLite (`modernc.org/sqlite`, WAL, immediate transactions, embedded numbered
   migrations, outbox relay to the event log and SSE) first; then etcd (`go.etcd.io/etcd/client/v3`,
   revision-compare transactions, watch from R+1 with re-read after compaction, leases for presence only);
   `--sandbox-store`, `cfg.Validate()`, `agentink-cli sandbox store check`, and a licence entry in
   `ACKNOWLEDGMENTS.md` for each dependency. The draft's store scenarios (interrupt after intent write,
   stale epoch, lost notification, unavailable store, offline runner, compacted watch history) run against
   **both** adapters; the etcd run needs a local etcd and is a separate recipe (`just test-etcd`), not the
   default gate.
7. **`openshell` driver.** Move the command pipeline out of `scout/manage/sandbox_runner.go`; plan one mode
   only (`NativeTemplate` or `InlineWorkload`); compose policy from fragments (delete
   `BuildOpenShellPolicy`); credential bindings to OpenShell providers; map phases and errors; run the
   conformance suite with a command stub, then one live check (`just smoke-sandbox`).
8. **Wire Scout, API, CLI, config, SSE.** `SandboxService` for Scout, façade routes, `agentink-cli sandbox`,
   `--max-active-sandboxes` and friends in `cfg.Validate()`, SSE registration in `sse-worker.js` and
   `realtime.js` (INK-20 rule), `internal/arch` import rules.
9. **Gate.** `just gate`, `just race`, `just e2e`, then a live expedition on OpenShell; qa records output.

## Gate rows
| Case | Expected |
|---|---|
| Two identical creates | One sandbox, one operation, one reservation |
| Stop that must keep data, on an engine without `power.stopStart` | 422, sandbox stays active |
| Agent needs output streams, driver lacks `exec.streams` | Rejected at planning, before allocation |
| Native OpenShell template plus a resource override | Rejected, or another explicitly allowed variant |
| Create when the gateway does not answer | Existing allocation reconciled, no second instance |
| Delete accepted by the gateway, resource still visible | `Deleting`, reservation held |
| A different instance already holds the name | Never deleted; operator signalled |
| Hub restarts with a sandbox running | Adopted by label and proof; not recreated |
| Crash between intent commit and the engine call | Pending row found at start; one allocation |
| Database newer than the binary | Refused at boot with a loud error |
| Stale epoch or generation write | Rejected |
| Secret value anywhere in events, logs, API, plans | None (redaction test over a full lifecycle) |
| Scout lab starts and serves Marimo | Live check on OpenShell |

## Log
- 2026-12-23 — opened from the owner's request: universal sandbox manager, engine-independent controller,
  OpenShell as the first engine, Scout as an example template; ADR 0035-0037 and the architecture note
  drafted; the owner's architecture draft read and adopted with the differences recorded in ADR 0035;
  Clarify unanswered.
- 2026-12-24 — implementation documentation written before code: `docs/architecture/sandboxes-implementation.md`
  (package map, ports, numbers, fake driver, conformance; four diagrams as Mermaid and as Excalidraw
  drawings with PNGs under `docs/architecture/diagrams/`) and
  `docs/plans/sandbox-control.md` (phases 4 to 9); `sandboxes.md` links them, adds the `Starting` phase and
  the claim lease. Documents re-read against ADR 0035-0037 and the draft; coding of phases 0 to 3 starts.
- 2026-12-24 — phases 0 to 3 built test-first on `feat/sandbox-control` (uncommitted, for the owner's
  review); `just gate` and `just race` green. Clarify still unanswered, so the recommended answers are
  assumed: Q1 `modernc.org/sqlite`, installers do not set up etcd; Q2 remote runners later over the INK-19
  host link; Q3 running sandboxes are adopted at the next start; Q4 limit 2 per hub; Q5 Scout façade kept
  one release; Q6 the draft stays outside the repository and is not linked. Choices the code made: the
  draft's "ClaimWork returns an epoch" is the claim `Lease` (a fencing token), `runtimeEpoch` keeps ADR
  0035's meaning; shared schema definitions live in `contracts/sandboxes/common/v1`; the `Starting` phase is
  added; allocations carry `agentink.dev/sandbox` and `agentink.dev/ownership-proof` labels; a repeated
  foreign answer signals review once. No new dependency.
