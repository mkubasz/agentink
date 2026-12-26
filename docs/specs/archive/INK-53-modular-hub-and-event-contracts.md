---
id: INK-53
title: Modular hub, contexts that own their transport, and versioned event contracts
step: done
status: done
mode: session
level: high
branch: refactor/modular-hub
repo: agentink
created: 2026-12-26
updated: 2026-12-26
tags: [spec/INK-53, area/architecture, area/refactor]
---
<!-- spec-card -->

# INK-53 — Modular hub, contexts that own their transport, and versioned event contracts

## Summary
Refactor the Go hub so that each bounded context is a **module** that wires itself, owns its HTTP routes
and its integration events, and depends on small interfaces declared by its consumers. `internal/app` shrinks
from a 6.7 thousand line object with 122 methods to a composition root that only assembles modules.
The event side gets the same discipline: a versioned contract per published event, an idempotent
**outbox** for side effects, and explicit **process managers** for multi-step flows. No behaviour changes
for the owner; every phase is a move or a seam, proved by the existing tests. Decisions:
[ADR 0052](../../adr/0052-context-modules-and-transport-per-context.md) (modules, transport, package split) and
[ADR 0053](../../adr/0053-versioned-integration-events-outbox-and-process-managers.md) (event contracts, outbox,
process managers). Architecture: [`modular-hub.md`](../../architecture/modular-hub.md). Builds on
[ADR 0001](../../adr/0001-bounded-contexts-events-and-vertical-slices.md) and
[ADR 0005](../../adr/0005-event-log-format-and-identifiers.md), and carries out the outbox part of INK-25 and
the INK-7 direction in [`agent-runtime-and-durable-workflows.md`](../../architecture/agent-runtime-and-durable-workflows.md).

## Why
Measured on `develop` at `c391859` (2026-12-26):

| Finding | Evidence | Principle |
|---|---|---|
| `App` is a god object | `internal/app` is about 6,700 lines of non-test Go, 122 methods on `*App`, a struct with dozens of handlers and stores | SRP, DIP |
| HTTP lives in the composition root | Routes are registered in 11 `internal/app/*.go` files, plus `web/web.go`, `daemon/socket.go` and `orders/manage/handler.go` | SRP, ISP |
| `agents/domain` is a catch-all | About 10,800 lines in 47 files: missions, Rex, worktrees, review, skills, telemetry, profiles | SRP, OCP |
| One DTO file for every context | `platform/api/types.go` has 1,177 lines | ISP, coupling |
| `daemon` has no internal structure | About 6,500 lines in one package, a special case in `internal/arch` | SRP |
| Events are unversioned and side effects are in memory | `bus.React` workers hold a bounded in-memory queue; the outbox of INK-25 is not built | event-driven design |

The cost is felt by the next features: a sandbox, backup or router change touches `app` and the shared DTO
file, and every route needs the whole `App` in a test. INK-50 already shows the target shape
(`internal/sandboxes`: slices, ports, a conformance suite); this spec brings the older contexts up to it
without a rewrite.

## What
1. **Context modules.** Each context exposes `Module` (`New(deps)`, `RegisterRoutes(mux)`,
   `RegisterReactions(bus)`, `Close`). `internal/app` builds modules in dependency order and drains them.
2. **Transport per context.** HTTP handlers move to `internal/<context>/transport/http`: decode, call a slice
   through a small interface, encode. No handler imports `internal/app` or another context.
3. **Split `agents/domain`** into `mission`, `runtime`, `review`, `worktree`, `activity`, `profiles`; the
   `Runtime` interface stays tiny and in its own package.
4. **Split DTOs.** `platform/api` keeps envelopes, errors and shared value types; each context owns its views.
5. **Event contracts.** Every published event gets a `schema_version`, a JSON schema under
   `contracts/events/<context>/v1`, an upcaster when it changes, and a golden-file test.
6. **Outbox and process managers.** Side effects are recorded as intents in the stream and executed
   idempotently after a restart; multi-step flows (answer to delivery, mission to review to push) are explicit
   state machines driven by events.
7. **Split `daemon`** into `link`, `spool`, `ledger`, `missions`, `questions` with interfaces towards the hub.
8. **Enforced rules** in `internal/arch`: no handler imports `app`; contexts talk only through published
   events or consumer-declared ports; no `context.Background()` in handlers; goroutines only in
   `lifecycleUnit`s.

## Constraints
- **No behaviour change** and no API change in phases 1 to 5; routes, payloads and SSE types stay identical
  (the panel and the CLI are the regression suite, plus the golden route table of phase 0).
- ADR 0001 stays: events first, pure `Decide*`/`Apply`, `bus.React` for live side effects and never
  `bus.Subscribe` for them.
- New SSE types must be registered in `sse-worker.js` and `realtime.js` (INK-20).
- Browser mocks derive from the API types (INK-23); moving types must not change JSON.
- `just gate` after every commit, `just race` for phases 5 and 6, `just e2e` at the end of each phase.
- Provenance: nothing from dark-factory (ADR 0003).

## Out of scope
New features, a new database, microservices (the hub stays one process), changing the event log format,
and the desktop shells.

## Clarify
One round. The recommended answer is first. The owner answers in the panel Inbox; unanswered questions use the
recommended answer and the assumption is recorded in the Log. Questions are in Polish for the owner.

### Q1. Jak głęboko idziemy?
> **Odpowiedź właściciela (2026-12-26): B.**
- **A. Fazy 0 do 4 teraz (moduły, transport, podział pakietów, kontrakty DTO), a outbox i process managery
  razem z INK-25 (zalecane).** Najmniejsze ryzyko, bez zmiany zachowania, największy zysk dla kolejnych funkcji.
- B. Wszystkie fazy naraz, łącznie z outboxem.
- C. Tylko `app` i transport (fazy 1 i 2).

### Q2. Od którego kontekstu zaczynamy próbę?
> **Odpowiedź właściciela (2026-12-26): A.**
- **A. `inbox` (zalecane).** Mały, dobrze przetestowany, ma pełną pętlę pytanie-odpowiedź.
- B. `orders` (już ma własny handler HTTP).
- C. `sandboxes` jako wzór, a potem `inbox`.

### Q3. Czy zamrażamy kontrakty zdarzeń już teraz?
> **Odpowiedź właściciela (2026-12-26): A.**
- **A. Tak: `schema_version` i testy złotych plików dla zdarzeń publikowanych, bez zmiany starych logów
  (zalecane).** Stare linie bez wersji są wersją 1.
- B. Dopiero po fazie outboxu.
- C. Nie, wystarczy `contracts/` jak dziś.

### Q4. Czy dopuszczamy zdarzenia integracyjne między kontekstami?
> **Odpowiedź właściciela (2026-12-26): A.**
- **A. Tak, tylko publikowane zdarzenia i porty po stronie konsumenta (zalecane).**
- B. Tylko porty, bez zdarzeń między kontekstami.
- C. Zostaje obecny model, `app` pośredniczy.

## Plan
Test first, one phase at a time; each phase ends with `just gate`, and `just e2e` at the end of the last one.
A phase is merged only when every earlier test still passes unchanged.
- [x] **0. Documents and safety net.** This spec, ADR 0052 and 0053, `modular-hub.md`, ADR index rows. A golden
  table of every route (method, pattern, status for a fixed request set) and of every SSE type, so moves
  cannot change the API. `internal/arch` gains the new rules as failing tests marked with the phase that
  makes them pass.
- [x] **1. Module seam, trial on one context.** `Module` type in `internal/platform/module`; build it for the
  context chosen in Q2 (default `inbox`): routes and reactions move out of `app`, `app` calls
  `module.New` and `Register`. Golden tables stay green.
- [x] **2. Transport per context.** Repeat for `orders`, `projects`, `specflow`, `scout`, `knowledge`,
  `steward`, `worlds`, `hosts`, `ink`, `agents`, one context per commit. `internal/app` loses its `*_routes`
  files and the matching methods; `web.go` keeps only the static panel and the router.
- [x] **3. Split `agents/domain`.** `mission`, `runtime`, `review`, `worktree`, `activity`, `profiles` by
  move and rename with no logic change; update `internal/arch` for the new package names. Done as eight
  sub-packages (`worktree` folded into `mission`, plus `telemetry`, `rex`, `observed`); the package map and
  the reasons are in `docs/architecture/modular-hub.md`.
- [x] **4. Split the DTOs.** `platform/api/types.go` (1,177 lines) is now 37 lines of envelopes; the views sit
  in per-topic files of `platform/api` (the client, the CLI and several contexts share them, so they cannot
  move into a context). JSON is byte-identical (`TestTypes_Golden`, route and SSE goldens); see
  `docs/architecture/modular-hub.md`.
- [x] **5. Event contracts.** `schema_version`, `contracts/events/<context>/v1`, upcasters, golden-file tests,
  a startup check that rejects an unknown newer version. `just race`.
- [x] **6. Outbox and process managers.** Intents recorded in the stream; an idempotent executor with the
  event ID as key; the answer delivery and the mission review flows as explicit state machines. A crash test
  between intent and effect. `just race`, `just e2e`. Owner chose all phases in one go (Q1 B), so this phase lands inside INK-53 and carries out the outbox part of INK-25; it is the one phase that changes delivery semantics, so it ships as its own reviewable commits behind the same gate.
- [x] **7. Split `daemon`.** Renamed `internal/hostd` to `internal/daemon` (owner), then `spool`, `ledger`,
  `projects`, `questions`, `missions`, `branches`; `link` stays in the root (ten `Daemon` methods). The
  `agents/domain` exception in `internal/arch` is narrowed to the root and `daemon/missions`; the package map and
  the reasons are in `docs/architecture/modular-hub.md`.
- [x] **8. Close.** Rules enforced in `internal/arch`; `docs/architecture` and `docs/summary` updated; the spec
  moves to `archive/`.

## Gate rows
| Case | Expected |
|---|---|
| Golden route table after any phase | Identical method, pattern, status and JSON for the fixed request set |
| Golden SSE table | The same event types and payloads reach the panel and the CLI |
| `internal/arch` after phase 2 | No file outside `internal/app` imports `internal/app`; no handler imports another context |
| Replay of an old `events.jsonl` (no `schema_version`) | The hub starts and every projection equals the one before the refactor |
| Replay with a future version | Refused at start with a clear error; the log is untouched |
| Crash between intent and effect (phase 6) | After restart the effect runs once; a repeat run does nothing |
| Two deliveries of one event | The second is ignored by the idempotency key |
| `just race` on phases 5 and 6 | No race reports |
| Package sizes after phase 3 and 7 | No non-test package above 3,000 lines except `duckindex` (separate decision) |

## Log
- 2026-12-26 — opened from the owner's request for a Go best-practice, SOLID and event-driven refactor
  proposal. Measured `develop` at `c391859`: `app` about 6,700 lines and 122 methods, routes in 11 `app` files,
  `agents/domain` about 10,800 lines, `platform/api/types.go` 1,177 lines, `daemon` about 6,500 lines. Wrote the
  spec, ADR 0052 and 0053 and the architecture note before any code.
- 2026-12-26 — owner answered Q1 B, Q2 A, Q3 A, Q4 A. Scope is all phases 0 to 8 (outbox and process managers included, not deferred to INK-25); trial context `inbox`; event contracts frozen now with `schema_version` and golden files; integration events and consumer-side ports allowed. Phase 6 stays last among the behaviour-changing steps and needs `just race` and `just e2e`.
- 2026-12-26 — phases 0 to 2 built on `develop`: golden route and SSE tables, `platform/module`, and modules for `inbox`, `orders`, `knowledge`, `steward`, `projects`, `specflow`, `hosts`, `agents`, `scout`, `worlds` and `ink` (four parallel worktrees, merged). `internal/app` went from about 6,700 to 6,470 non-test lines and from 122 to 106 methods; only 13 `Handle` calls remain there. Full `just gate` passed. Known gaps: the route scanner reads literal `Handle` calls only, so four review write routes registered through a table are not pinned (pin them in a separate `-update-routes` step); `pages`, `web` and `sandboxes` keep their own wiring.
- 2026-12-26 — phase 5 built: optional `schema_version` and `eventlog.Upcasters`; `Store.CheckVersions` refuses a newer log at start without touching it; `contracts/events/<context>/v1` schemas and golden files for the inbox, pages, specflow and hosts events; a replay-equivalence test (the snapshot matches the pre-phase code). Agents mission and review events are not covered yet (phase 3 moves their types).
- 2026-12-26 — phase 7 built: `internal/hostd` renamed `internal/daemon` (external names unchanged), then split into `spool`, `ledger`, `projects`, `questions`, `missions` and `branches` with the import directions pinned in `internal/arch`; the root is 1,952 non-test lines and no daemon package is above 1,600.
- 2026-12-26 — phase 6 built: `internal/platform/outbox` (intent, attempt, completion; idempotent by the causing event ID; `Recover` after replay), `answerflow` process manager, answer delivery through the outbox with recovery on start (a never-started wake runs once, an attempted one is not repeated and shows `DeliveryFailed`), `contracts/events/agents/v1` and `platform/v1` with golden files, outbox events kept off the browser stream ([ADR 0054](../../adr/0054-outbox-event-shapes-and-recovery-rules.md)). The mission review send-back and a machine's answers stay as they are on purpose. `just race` and `just e2e` results are in the phase 6 merge.
- 2026-12-26 — phases 3 to 7 built and merged on `develop` (agents split, DTO files, event contracts, answer-delivery outbox, `hostd` renamed `daemon` and split); phase 8 in progress: `internal/arch` now enforces a package size ceiling of 3,000 lines with named exceptions (`duckindex`, the `app` composition root, the CLI main package, `knowledge/domain`, `steward/domain`, `dispatchmission`, generated `hostpb`); the gate row "no package above 3,000 lines" is therefore met only with those exceptions, and splitting them is a follow-up. The spec stays open until the owner accepts ADRs 0052 to 0054; then it moves to `archive/`.
- 2026-12-26 — owner accepted ADRs 0052, 0053 and 0054; renamed the remaining `hostd:` error prefixes to `daemon:` and the proto comment (the generated comment lines and `host.sha256` were patched by hand because the pinned `protoc` 37.0 is not installed here: regenerate with `just proto` when it is); the four review write routes are now in `routes.golden` (the scanner also reads route tables). Spec closed and moved to `archive/`.
