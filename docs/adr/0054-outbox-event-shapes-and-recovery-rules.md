---
status: accepted
date: 2026-12-26
---

# 0054 — Outbox event shapes and the recovery rule for an attempted effect

- **Spec:** [INK-53](../specs/archive/INK-53-modular-hub-and-event-contracts.md) · **Builds on:** [ADR 0053](0053-versioned-integration-events-outbox-and-process-managers.md), [ADR 0023](0023-deliver-answer.md) · **Carries out:** the outbox part of INK-25

## Context
ADR 0053 decided that an effect is written down as an intent, run by an idempotent executor and closed with a
result. Phase 6 builds it. Three details are expensive to reverse because they are written into every
project's `events.jsonl`: the names and shapes of the outbox events, what an *attempted* effect becomes after
a crash, and which flows do not use the outbox.

## Decision
1. **Three internal events, stamped `schema_version` 1.** `OutboxIntentRecorded` (`kind`, `key`, `target`,
   `payload`), `OutboxAttempted` (`intent_id`) and `OutboxCompleted` (`intent_id`, `outcome` of `done`,
   `failed` or `unknown`, optional `reason`). The intent's event ID is the intent ID; `key` is the ID of the
   event that caused it (or `retry:<ULID>` for a manual retry, and `<event ID>#<n>` for the n-th group of a
   batch). Schemas live in `contracts/events/platform/v1`, frozen by golden files. They are internal: the
   browser stream drops every type that starts with `Outbox`, and none is listed in `sse-worker.js` or
   `realtime.js`.
2. **The attempt is written before the effect; an attempt without a completion is never repeated.** Typing
   into a pane cannot be made idempotent. After a restart, an intent with no attempt runs once; an intent with
   an attempt and no completion is closed as `unknown`, and its questions get `DeliveryFailed` ("the hub
   stopped while the agent was being woken; send the answer again") so the owner decides, through the retry
   path that already exists. If the result event of the question is already in the log, the intent is only
   closed as `done`.
3. **Old logs stay as they are.** Recovery looks only at intents. A confirmed answer from before the outbox
   has none, so an upgrade wakes nobody; whether it was delivered is still read from `AnswerDelivered` and
   `DeliveryFailed`.
4. **Not every flow uses it.** A machine's answers keep their own resend on start (`resendHostAnswers`, ADR
   0022), because the machine, not the hub, knows whether its agent was woken. The mission review send-back
   keeps its rule that nothing is sent at start-up and the owner sends a `not_sent` review (a reopen starts an
   agent, and the owner chooses `share_folder`); its state machine is already explicit in
   `agents/domain/review`.

## Alternatives
- **Repeat an attempted effect after a restart.** Wakes the agent twice, or types a prompt into a pane that
  has since changed. Rejected.
- **Write the intent in the same append as the fact.** The log appends one event at a time and the bus
  delivers it synchronously; a batch append would change `eventlog` for one flow. Rejected for now: the intent
  is the second event of the same handler. A crash between the two used to lose the wake silently; recovery now scans
  the replay for answers confirmed after the outbox was first used that have no intent and no result, and gives
  them `DeliveryFailed` for the owner's retry button (see the architecture note).
- **Route machine answers and reviews through the outbox too.** Changes behaviour the owner sees. Rejected.

## Consequences
- A wake that was queued, or never started, survives a restart and runs once; the owner sees `DeliveryFailed`
  for one that may or may not have happened, instead of silence.
- The log grows by three small events for each delivery.
- Adding a flow means choosing a `kind`, a payload and a recovery rule; the executor needs no change.
