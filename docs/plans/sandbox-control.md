# Sandbox control: the remaining phases of INK-50

The sandbox manager ("sandbox-control") of [INK-50](../specs/INK-50-universal-sandbox-manager.md) is built
in phases. Phases 0 to 3 (move fallout, contracts, domain with slices and the memory store, fake driver and
conformance suite) are described as built in
[`sandboxes-implementation.md`](../architecture/sandboxes-implementation.md). This plan lists what is left,
in order, with the proof each phase needs. The spec's `## Plan` stays the record; this file only adds the
detail per phase.

<!-- spec-queue -->
1. INK-50 — Universal sandbox manager with pluggable engines (phases 4 to 9 below)

## Phase 4 — Controller

- `internal/sandboxes/controller`: a managed `lifecycleUnit` (sync.Once `requested` channel, shared bounded
  `shutdownCtx`, `errors.Join` on close) that drains `ObserveChanges`, scans `ListPending` at start and on a
  timer, and for each sandbox: `ClaimWork`, `Observe`, `NextStep`, `DecideStep`, at most one driver call,
  `DecideObservation`, `CommitObservation` or `ConfirmRemoval`.
- Bounded concurrency per hub, one step at a time per sandbox (the claim lease), retry with backoff
  classified by the driver error (`Retryable`).
- TTL: a timer calls `DecideExpire`; cleanup survives a restart because it is a pending row.
- Quota: the default active limit (Clarify Q4, recommended answer 2) passed to `CommitIntent`.
- Adoption after restart (Clarify Q3, recommended answer a): `Observe` by allocation key and proof.
- Proof: the Gate-row acceptance tests in `internal/sandboxes/conformance` switch from the test-only
  reconcile pass in `harness_test.go` to the controller, and the harness is deleted; `just race`.

## Phase 5 — Catalog loader

- `sandboxes/embed.go` (`go:embed catalog`), YAML files validated against `contracts/sandboxes/catalog/v1`.
- Immutable revisions `id@revision`, aliases resolved at planning (`python314-uv-marimo`), network intents
  to OpenShell fragments, an invalid entry reported and skipped.
- `scout-lab` gets `template.yaml` and `engines/openshell/base-policy.yaml`; `publishcatalog` slice;
  `agentink-cli sandbox catalog lint`.
- A YAML parser is a new dependency unless an existing one is reused: ADR and `ACKNOWLEDGMENTS.md` entry.

## Phase 6 — State store adapters and the outbox relay

- `statestore/sqlite` first (`modernc.org/sqlite`, ADR 0037 items 1 to 8), then `statestore/etcd`
  (`go.etcd.io/etcd/client/v3`, item 9); one licence entry each.
- Both pass `conformance.RunStateStore`; the etcd run is `just test-etcd`, outside `just gate`.
- Store-only scenarios: database newer than the binary refused at boot, unavailable store stops new
  allocations, compacted watch history re-read.
- Outbox relay publishes to the hub event log and SSE; `--sandbox-store`, `cfg.Validate()`,
  `agentink-cli sandbox store check`.

## Phase 7 — `openshell` driver

- Move the command pipeline out of `internal/scout/manage/sandbox_runner.go` into
  `driver/openshell/{gateway,workload,access,status}`; one workload mode per plan; policy from fragments
  (delete `BuildOpenShellPolicy`); credential bindings mapped to OpenShell providers inside the driver only.
- `conformance.RunDriver` against a command stub in `just gate`; one live check, `just smoke-sandbox`.

## Phase 8 — Wiring

- HTTP v1 routes with `Idempotency-Key`, `If-Match`, `application/problem+json`, SSE with `Last-Event-ID`;
  `agentink-cli sandbox ...`; SSE types registered in `sse-worker.js` and `realtime.js` (INK-20 rule).
- Scout calls the manager with `analytics/scout-lab`; the expedition sandbox routes stay as a façade
  (Clarify Q5, recommended answer a).
- `internal/arch`: only `internal/app` imports `internal/sandboxes/driver/*` and `statestore/*` (the rule is
  already tested from phase 3).

## Phase 9 — Gate

- `just gate`, `just race`, `just e2e`, then a live expedition on OpenShell; qa records the output in the
  spec's Gate rows.
