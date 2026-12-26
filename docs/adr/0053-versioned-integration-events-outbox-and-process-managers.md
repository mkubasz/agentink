---
status: accepted
date: 2026-12-26
---

# 0053 — Versioned integration events, an idempotent outbox and process managers

- **Spec:** [INK-53](../specs/archive/INK-53-modular-hub-and-event-contracts.md) · **Builds on:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0005](0005-event-log-format-and-identifiers.md), [ADR 0008](0008-contracts-validated-not-generated.md) · **Carries out:** the outbox part of INK-25 and the INK-7 direction

## Context
Events are the truth (ADR 0001, 0005), but three things are missing for an event-driven hub that can grow.
First, a published event has no version, so a payload change risks old logs. Second, live side effects
(answer delivery, Obsidian backup) run through `bus.React` workers with a bounded in-memory queue; a restart
can lose an intent, and INK-25 measured undelivered answers. Third, multi-step flows (an answer is confirmed,
the spec's Clarify section is written, the agent is told) are spread over handlers that call each other
through `app`, so their state is implicit.

## Decision
1. **Two kinds of event.** *Internal* events belong to one context's `Apply`. *Integration* events are the
   ones other contexts or the panel may consume; they are listed in the context's `events.go`, described by
   `contracts/events/<context>/v1`, and frozen by golden-file tests.
2. **Every envelope carries `schema_version`.** A line without it is version 1. A change that is not purely
   additive adds a new version and an **upcaster** (a pure function from version n to n+1) applied on read;
   logs are never rewritten. A newer version than the binary knows is refused at start with a clear error.
3. **Cross-context talk is by integration event or by a consumer-declared port**, never by one context
   calling another's slice through `app`.
4. **Outbox.** `Decide*` records an *intent* as an event (for example `AnswerDeliveryRequested`) in the same
   append as the fact that caused it. An executor registered with `bus.React` performs the effect and appends
   a result event (`AnswerDelivered` or `AnswerDeliveryFailed`). On start, after replay, the executor scans
   intents without a result and runs them. The key is the intent's event ID; a repeated run is a no-op.
5. **Process managers.** A multi-step flow is a small pure state machine (`evolve` on its own events,
   `decide` for its next intent) in the owning context's domain, driven by events and by timers owned by a
   managed lifecycle unit. A waiting state holds no goroutine. Candidates: answer delivery, mission
   review and push, sandbox operations.
6. **Handlers are idempotent.** Every reaction states its idempotency key; effects that cannot be made
   idempotent (typing into a pane) record the attempt first and treat an unknown outcome as `needs review`,
   as ADR 0035 does for sandboxes.
7. **`bus.Subscribe` stays for replay-safe projections; `bus.React` for effects** (unchanged).

## Alternatives
- **An external broker (NATS, Kafka).** Adds a service to a local-first single-process hub. Rejected.
- **Exactly-once through transactions on the event log.** The log is an append-only file; an idempotent
  executor with a result event gives the same outcome with less machinery. Rejected.
- **Event versioning by rewriting old logs.** Breaks the rule that files are the truth and backups. Rejected.
- **Orchestrate flows in `app` code.** What exists today; the state is invisible and untestable. Rejected.

## Consequences
- A restart no longer loses a pending side effect; INK-25's gate rows become testable.
- Event payload changes cost a version and an upcaster, which is the point.
- The event log grows by intent and result events; retention of activity history (INK-25) is unaffected.
- Process managers are testable without I/O (feed events, read intents), like `decide` today.
- `just race` and `just e2e` become mandatory gates for the phases that change delivery.
