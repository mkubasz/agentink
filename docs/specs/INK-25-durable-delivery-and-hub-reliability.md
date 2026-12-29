---
id: INK-25
title: Durable delivery and hub reliability
step: analyst
status: todo
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-25-durable-delivery-and-hub-reliability
created: 2026-12-22
updated: 2026-12-22
tags: [spec/INK-25, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-25 — Durable delivery and hub reliability

## Summary
A confirmed answer reaches the agent that asked, or the hub says plainly that it did not and what to
do next. Side effects survive a restart of `inkd`, a mission never leaves an orphaned Rex pane, the
event contract matches the events the code writes, and activity history stops growing without limit.

First of three specs that close the gaps found in
[`marshal-factory-v2-rekonesans.md`](../research/marshal-factory-v2-rekonesans.md) (concepts only,
ADR 0003). Next: [INK-26](INK-26-mission-report-control-and-inbox.md),
[INK-27](INK-27-mission-isolation-change-review-and-verification.md). This is the outbox part of
the planned INK-7 ([`agent-runtime-and-durable-workflows.md`](../architecture/agent-runtime-and-durable-workflows.md) §1);
`APIRuntime` and pause/resume stay in INK-7.

## Why
Measured on the owner's own event log on 2026-12-22 (types, times and ids only, no answer text).
[INK-22](archive/INK-22-inkd-wakes-the-session-that-asked-after-an-answer.md) fixed the main fault on
2026-12-19 at 20:40 UTC: `inkd` looked for the pane only in its own Rex session.

| Wake-ups of Rex agents | delivered | failed |
|---|---|---|
| before the fix | 20 | 109 |
| after the fix | 96 | 2 |

- Wake-ups work again, so this is not an emergency. The spec closes what INK-22 and
  [ADR 0023](../adr/0023-long-lived-steward-sessions-and-mission-delivery-visibility.md) left open.
- Both failures since the fix are questions asked at night (01:36 and 01:55 UTC) and answered the next
  morning (09:11 and 09:20 UTC), when the pane was gone. The panel shows the failure and offers
  "Ponów wybudzenie", but the retry goes to the same pane, so it cannot succeed.
- The queue is in memory (`internal/agents/deliveranswer/worker.go`). A restart between the
  confirmation and the wake-up loses it without an event. This is possible, not observed: the 11
  confirmed answers with no outcome are all from 2026-12-15, before the first outcome was ever logged.
- Reading an answer leaves no event. "Delivered" means only that text was typed into a pane, so nobody
  can say whether the agent got the answer.

## What
1. **Durable delivery.** The pending set is derived from the log: confirmed, asked by a Rex agent,
   not collected, not delivered, not given up. It is rebuilt at start-up and worked through; a full
   queue delays a delivery and never drops it. The effect id comes from the confirmation event and
   the target, so a repeat is recognised.
2. **Two kinds of failure.** Transient (Rex not answering, timeout): retry with growing delays and a
   cap. Permanent (pane gone): no retry, go to item 3.
3. **Follow the mission.** When the pane is gone, look up its mission. If the mission runs in another
   pane, deliver there; the manual retry does the same. If it has ended, the answer becomes
   *undelivered* with a reason. This extends the `DeliveryFailed` projection and badge of ADR 0023;
   INK-26 brings it into "Needs you".
4. **Receipt.** The first time an agent gets a confirmed answer (`ink answer`, `ink ask --wait`), the
   hub records it. A collected answer needs no wake-up. The owner opening it in the panel does not
   count.
5. **No orphaned panes.** A crash between `MissionLaunching` and storing the handle leads to
   "interrupted during hub restart" (`internal/agents/watchmissions/worker.go`, `ReconcileOnce`) with
   no attempt to find the pane. After this change the hub adopts or closes it.
6. **Obsidian backup catches up.** The queue drops work when full
   (`internal/specflow/obsidianbackup/worker.go`). A dropped or interrupted backup is redone later.
7. **Event contract in step with the code.** At least 13 event types are written but missing from
   `contracts/event.schema.json`: `MissionReopened`, nine `Scout*` types, `SpecsRescanned`,
   `VillageLayoutUpdated`, `WorkflowUpdated`. A test keeps the two lists equal, and a rule in
   `internal/arch` names the slice allowed to write each sensitive type (confirmations, deliveries,
   mission end).
8. **Proof under failure.** Named crash points around every durable effect; a test stops at each one,
   restarts, and expects the same final state as a run without a crash. `just e2e` rebuilds the DuckDB
   index from the log and compares it with the live one.
9. **History that does not grow forever.** `activity/` holds 464 MB of the 544 MB data folder after 76
   missions. Activity of long-ended missions is compressed and stays readable. Events are never
   deleted.
10. **Health readings.** Pending and undelivered answers, oldest pending age, Rex reachable, last
    backup, free disk, repaired log bytes; shown in the panel and in `ink status`. They are readings:
    `/healthz/ready` does not start failing because Rex is down.

## Constraints
- `internal/platform/eventlog` is on the owner's list of more important modules. The plan needs no
  change there; if one turns out to be necessary, ask first and write an ADR.
- `inkd` is the only writer (ADR 0005), so no lease between processes is needed. The pattern repo
  uses one because it has many workers.
- A wake-up carries ids and the `ink answer` command only, never answer text. A repeated wake-up is
  therefore harmless, and one after a crash between sending and recording is accepted.
- The first start after the upgrade must not wake agents for old answers.
- Answers for agents on another machine go over the host link, which has its own durable queue (ADR
  0022, INK-19). They get the same states and no second outbox. The start-up pass never touches a host
  mission.
- `bus.React` stays live-only. The start-up pass is a separate step after replay, off on zero-value
  `config.Config{}`.
- Needs an ADR (outbox, receipt, retry policy; it amends 0023) and an update of the architecture note §1.

## Clarify
Drafted for the architect's round, recommended answer first. Not asked yet.

- **Q1. Co zrobić, gdy panel i misja agenta już nie istnieją?**
  - A (zalecane): pokazać odpowiedź jako niedostarczoną, z akcją „wznów misję z tą odpowiedzią”.
  - B: wznawiać misję automatycznie. Szybciej, ale agent startuje bez Twojej wiedzy.
- **Q2. Które stare odpowiedzi obejmuje pierwszy start po wdrożeniu?**
  - A (zalecane): żadnych; liczą się tylko potwierdzone po wdrożeniu.
  - B: potwierdzone w ostatnich 24 godzinach.
- **Q3. Po ilu dniach od końca misji kompresować jej historię?**
  - A (zalecane): po 14 dniach, bez usuwania.
  - B: po 14 dniach kompresja, po 180 usunięcie samej historii aktywności (zdarzenia zostają).

## Out of scope
- `APIRuntime`, pause and resume on Clarify rounds, handoffs (INK-7).
- "Needs you" rows and notifications for undelivered answers (INK-26).
- Deleting events, rotating `events.jsonl`, a second hub process.

## Plan
Draft slices for the architect, in order. Tests first in each.

- [ ] 1. Failure kinds, pending set from the log, retry policy, start-up pass with the cutoff · proved by a table test of the pure decider and a restart test in `deliveranswer`
- [ ] 2. Receipt event on first collection; a collected answer leaves the pending set · proved by CLI and handler tests for `ink answer` and `--wait`
- [ ] 3. Follow the mission to its current pane; the manual retry uses it too; the undelivered state in the API and `ink` · proved by a test with a reopened mission and one with an ended mission
- [ ] 4. Adopt or close the pane of an interrupted launch; first check with `rex api describe` how a pane can be found · proved by a fake-Rex test and `just smoke-rex-rehearsal`
- [ ] 5. Obsidian backup catch-up · proved by a full-queue test and a restart test
- [ ] 6. Event contract test, the 13 missing types, the writer rule in `internal/arch` · proved by the tests failing on today's tree
- [ ] 7. Crash points for slices 1 to 5; rebuild-and-compare in `just e2e` · proved by the test table listing every point
- [ ] 8. Activity compression and health readings · proved by reading a compressed mission through the API and a size check on a copy of the data folder

**Done when:** on a copy of the live data, every confirmed answer is collected, delivered, pending or
undelivered with a reason; `just gate`, `just race` and `just e2e` are green.

## Log
- 2026-12-22 13:17 — spec opened on `develop`
- 2026-12-22 13:17 — level medium — spec: tripwires 1, 2, 5 fire; single-owner local hub, owner lowered high to medium before
- 2026-12-22 13:24 — moved to `main` before the analyst; facts re-checked there and corrected
- 2026-12-26 — from INK-2: `TestRestoreQueue_WithItsOwnDirectory` (INK-27's code) failed twice under a heavy load, a mission `failed` where `running` was expected; cause not proved. Since `96de9e2` the test prints the mission's own reason: read it at the next failure
