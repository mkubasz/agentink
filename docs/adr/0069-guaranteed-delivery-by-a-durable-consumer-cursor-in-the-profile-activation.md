---
status: proposed
date: 2026-12-28
---

# 0069 — Guaranteed delivery by a durable consumer cursor in the profile activation

- **Spec:** [INK-69](../specs/INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md) · **Builds on:** [ADR 0005](0005-event-log-format-and-identifiers.md), [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md), [ADR 0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md), [ADR 0068](0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md) · **Considered and not used:** [ADR 0053](0053-versioned-integration-events-outbox-and-process-managers.md)

## Context
INK-68 bridged one domain event onto the session channel: a confirmed inbox answer becomes `answer_recorded`. The bridge is a
`bus.React` reaction (never replayed at start) that feeds a bounded queue of 256 and one worker. Delivery is at most once: a crash
between the confirmation and the channel append, a full queue, or a hub that is already closing loses the event, and a device finds out only
by refetching. Only the default profile has a bridge. The owner decided (2026-12-28) that delivery must be guaranteed and that the
**actor model** is the way: the profile's activation is the one consumer of the profile's domain event stream.

## Decision
1. **The activation of a profile is the single consumer of the domain events of that profile.** The chain is
   domain `events.jsonl` (per project) → the activation's durable **cursor** → the **channel log** (`session/events.jsonl`) → per-device cursors → the device.
2. **Durable cursor.** Per project, the ULID of the last consumed domain event, in `<profile>/session/cursor.json` (`{version, anchors: {project: id},
   channel_head}`), written with `atomicfile.Write` (temp file and rename) after each catch-up pass and at close. The cursor is an **anchor**: catch-up
   locates the line with that id and reads what follows in file order. It never compares ULIDs, so an event written later with an older id (a relayed
   host event, a restored log) is not skipped.
3. **Catch-up** runs on every open of the activation (start, first device, idle reopen) before the first subscriber is attached, so a `hello` replay
   already holds everything, and on every wake. The bus reaction on the allowed event types is a **doorbell**: a non-blocking send on a capacity-one
   channel that coalesces. It cannot fill, so it cannot drop. A doorbell for a profile whose activation is closed is ignored: the next open catches up,
   so the bus path never opens a profile just to deliver an event.
4. **Idempotent writes.** Every channel event has a key derived from its data (`answer_recorded` and `question_asked`: question id and revision). The
   activation holds the keys of channel events appended after the last saved checkpoint (read from the log tail at open) and refuses a second event with a
   known key. Appending to the channel log happens before the cursor is saved. A crash between the two re-derives the same event on restart and drops it.
   Result: at-least-once into the channel log, effectively exactly-once in it; the per-device cursor and `refetch` already give at-least-once to devices, and a
   device dedupes by event id. The old rule "skip answers whose actor starts with `channel:`" is replaced by the key: the command path and the bridge path produce the
   same key, so one confirmation is one event whichever path arrives first.
5. **Ordering.** Cursors are per project, projects are visited in slug order and events in file order. A single cross-project cursor would need a merge of
   all logs at each wake and a global high-water mark would skip a late event with an older ULID; ULIDs are monotonic only inside one process (ADR 0005). Allowed
   types must therefore be meaningful without cross-project order; both first types are keyed by one question that lives in one project.
6. **Back-pressure never drops.** If the mailbox refuses (`ErrMailboxFull`), the pump retries with backoff and leaves the cursor where it was; the log is the queue.
   A slow device is dropped by the existing rule (`bye slow_consumer`) and resumes from its own cursor.
7. **Source log damage.** `eventlog.Read` skips an incomplete last line and the log repairs its tail on open; a torn event is delivered once its line is whole. When the
   anchor is missing (log restored from a backup, rotated, truncated, project removed and re-created) the pump rescans that project from its start; this is safe because writes are
   idempotent, and it is logged at warn level. An optional byte offset beside the anchor makes a wake a tail read; it is trusted only if the line at the offset carries the anchor id.
   Cursor file missing, corrupt or of another version: rescan all projects.
8. **Start-up cost** is one pass over each project log after its anchor (the hub already replays every log to rebuild projections at start); measured on a 100k-event log in slice D1/D5.
9. **Shutdown.** The pump is owned by the activation, not by `cmd/`; closing it stops the loop, waits for the goroutine, saves a final checkpoint and returns the joined errors. Nothing is
   drained, because nothing is queued in memory; `Close` is idempotent.
10. **The feed is general with an allow-list.** `Project(kind, envelope)` maps a domain event to a channel event for a token kind; an event type with no row is never sent (deny by default).
    The data holds ids and revisions only. The channel log stores the audience of each event and fan-out and replay filter by the subscriber's kind. For `client` tokens the list starts with
    `QuestionAsked` and `AnswerConfirmed`. A new type is one owner decision (INK-69 table "adding a type").
11. **No outbox.** ADR 0053 and ADR 0054 record an attempt before an effect that is not idempotent and not observable (an agent is told, a file is delivered), and need a recovery rule for
    "attempted, outcome unknown". Here the effect is an append to a log we can read, idempotent by key, so the outcome is always knowable. The source log is already the durable intent; an outbox would copy every
    domain event into `outbox.*` events in the project logs, which INK-68 Q4 rules out for channel concerns, and would add a second queue to drain.

## Consequences
- The 256-slot queue, its worker and the drain in `App.Close` go away; the bus reaction becomes a one-line signal. Less code, no lost event.
- A new small API in `eventlog` (read after an anchor) and a cursor file beside the channel log; the dedupe set is bounded by the events since the last checkpoint.
- Duplicate deliveries remain possible to a device (network, crash before it saves its cursor); devices must dedupe by event id, which the channel contract already states.
- Channel log growth is unbounded until compaction exists; a cursor older than the replay window answers `refetch`, which stays correct.
- Wake-time catch-up reads a tail only when the offset hint is valid; otherwise it reads a whole project log (as `Read` does today), a cost recorded and bounded by the log size.
- Per-profile feeds make the multi-profile hub of [ADR 0070](0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md) the place where this runs for every profile.

## Implementation notes (slices D1 to D6)
- The pump is part of the session runtime of a profile (`internal/platform/session`), not of the generic `activation` package: it needs the project store and the channel log, and the activation stays a mailbox. The decision above (the profile's activation side is the single consumer, the bus is a doorbell) holds; only the package differs.
- The dedupe set holds the keys of the whole channel log, rebuilt at open (one pass), not only the tail after the checkpoint: simpler and always correct; the cost is one read of the channel log per open, which `lastID` already paid.
- The cursor is saved once per pass and at close, not per event; a crash re-derives at most one pass, which the keys drop. `channel_head` guards against a channel log that was restored or deleted behind a newer cursor.
- The audience of a channel event is stored in the envelope subject (`session/client`), so neither the project log schema nor the envelope changes.

## Alternatives considered
- **An outbox for the channel (ADR 0053):** durable, but a second copy of every event, in the wrong log, with a recovery rule that is not needed for an observable effect.
- **Keep the bounded queue and add retries:** a crash still loses the queue; a full queue still has to choose between blocking the publisher and dropping.
- **One global cursor by ULID:** simple, but wrong across logs (clock set back, imported events) and requires a merge of all logs at each wake.
- **Byte offsets as the cursor:** fast, but they break with a repaired tail, a restored log or any rotation; the ULID anchor is the truth, the offset only a hint.
- **Make the bus replay at start (`Subscribe`):** replays every event of the project each start, to every subscriber, which ADR 0067's channel log is built to avoid.
- **Exactly-once end to end with a transaction across two logs:** not available on append-only files; idempotence gives the same effect.
