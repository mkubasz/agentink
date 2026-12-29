# Client-server transport

Status: hub endpoint implemented, client core open (INK-68, [ADR 0067](../adr/0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md)).

Between the client core (Go in the Wails shell; Kotlin only for device bridges) and the hub there is a **WebSocket session channel** (`/v1/session`); the REST routes stay HTTP, and the web UI keeps loopback HTTP and SSE to the shell at first.
The two diagrams in `diagrams/` show the options (`client-server-transport-options`) and how virtual actors would map onto AgentInk
and where the mapping stops (`virtual-actors-mapped-onto-agentink`).

| Rule | Why |
|---|---|
| Per-device token on the upgrade (never in a URL or log), Origin check, TLS off loopback, revoke closes sockets | a remote client needs authorisation per device and per profile |
| `hello` carries the resume cursor; replay from `events.jsonl` within a window | a suspended tablet must catch up (INK-55 Q4) |
| Size limit, heartbeat, bounded queue; a slow device is dropped and resumes | one slow device must not stall the profile |
| Identity-addressed activations with one mailbox per profile and mission, inside the hub | gives the actor ordering without a framework; the single writer enforces it |
| A cluster secret is never the only boundary | a Proto.Actor cluster client holds the whole cluster's authority |
| State stays on the profile's home (ADR 0065) | event log, index, git and agent CLIs cannot follow an activation |
| Revisit when a second hub node or a measured bottleneck appears | the only cases where a cluster pays for itself |

See also the diagram `profile-activation-with-several-devices` (INK-68): PC, tablet and further devices send commands to one profile activation, and receive events with a per-device cursor.

| Reference product | What it shows |
|---|---|
| Codex | one app-server, JSON-RPC over stdio, WebSocket and Unix socket; auth required off loopback; replay after resume; pairing and revoke |
| Orca | one runtime, many views; private network first; an end-to-end encrypted relay for phones |
| Claude Code | `claude remote-control` serves a session to mobile apps and other devices (changelog only; source not public) |

## Hub endpoint (INK-68, hub side)

`GET /v1/session` is served by `internal/platform/session` and mounted by `App` on the remote listener (behind the `Bearer`
middleware and `tenancy.Middleware`) and on `web.sock`; never on the loopback TCP `web` listener.

| Topic | Rule |
|---|---|
| Auth | the bearer token of a `client` device from the `Authorization` header only; a token in the URL is ignored (401); readers, revoked and unknown tokens get 401 before the upgrade |
| Origin | a browser `Origin` must equal the Host or match `HTTPAllowedHosts`; native clients send none |
| Subprotocol | `agentink.v1` is required, otherwise the hub closes with a protocol error |
| First frame | `hello` within 10 s, validated against `contracts/session/v1/message.schema.json`; its `profile` must equal the profile of the request scope (header `X-AgentInk-Profile`, default profile today) |
| Scope | one activation per `tenancy.Scope` from `tenancy.Registry`; its log is `<data>/users/<user>/profiles/<profile>/session/events.jsonl` |
| Command ids | the activation remembers the ack of each accepted command by `(device, id)` in a bounded in-process ring (1024 per profile); a resend returns the first ack and runs nothing again; rejections and conflicts are not remembered; an id reused for another command name is `rejected command_id_reused`; the window is empty after a restart (spec INK-68 Q11) |
| Replay | `none` (no cursor), `from_cursor` (cursor inside the replay window), `refetch` (cursor unknown or older than the window) |
| Commands | `inbox.answer` (payload `question_id`, `question_rev`, `words`, optional boolean `stamp` that is mapped to the slice's stamp field only when true and never inferred from the token) is the only command (ADR 0068 Q7: no missions, no host files; anything else is `rejected` `command_not_allowed`); ordered by the mailbox, an `expected_version` mismatch is a `conflict` ack; after the pure decider accepts, an activation effect records the answer through the inbox's own `confirmanswer` slice, whose refusals become a `rejected` ack and append nothing |
| Events | `answer_recorded` carries the question id, revision and sequence, never the answer text; other devices refetch the inbox |
| Limits | frame limit 64 KiB (`bye too_large`), library hard limit 256 KiB (close 1009); heartbeat `ping` every 15 s, a silent peer is closed after 45 s; bounded outbound queue, a slow device gets `bye slow_consumer` and resumes from its cursor |
| Revocation | `App.OnDeviceRevoked` closes the device's sockets with `bye revoked`; the request context of `Bearer` is cancelled as well |
| Shutdown | the hub is a managed lifecycle unit: stop sends `bye shutdown` to every socket, waits for them and closes the activations and their logs (`Close` is idempotent) |

### First domain bridge

`AnswerConfirmed` (a question confirmed by the browser panel, the CLI, the e-ink reader or a batch) is announced on the channel as `answer_recorded` (`question_id`, `question_rev`, `seq`). The bridge is a `bus.React` reaction (not replayed at start) on a bounded queue and one worker drained by `App.Close`; it is off for a zero-value config and on by default (`AGENTINK_SESSION_BRIDGE`). Answers made through the channel are skipped (actor `channel:<device>`), so one confirmation is one event. A `client` token sees ids and revisions only, never the words. No other domain event is bridged yet. **This at-most-once bridge is replaced by the guaranteed chain below (INK-69, ADR 0069); the text above describes what is built at HEAD.**

## Delivery chain of domain events (INK-69, [ADR 0069](../adr/0069-guaranteed-delivery-by-a-durable-consumer-cursor-in-the-profile-activation.md))

Diagram: `domain-event-delivery-chain`. The activation of a profile is the single consumer of the profile's domain events; the bus only rings a doorbell.

```
project events.jsonl --(anchor cursor, catch-up)--> activation --(idempotent append, key)--> channel log --(device cursor)--> device
```

| Rule | Why |
|---|---|
| The activation keeps a durable cursor per project (`<profile>/session/cursor.json`, an anchor id, written atomically) and catches up on every open and wake | a crash, a full mailbox or a closed hub loses nothing: the source log is the queue |
| The bus reaction is a coalescing doorbell (capacity one); a doorbell for a closed activation is ignored | it cannot fill and cannot drop; the next open catches up |
| Channel events have a key from their data (question id and revision); a known key is not appended again | a crash between the channel append and the cursor save re-derives the same event: effectively exactly-once in the channel log |
| Per-project cursors, no cross-project order | ULIDs are monotonic only inside a process; allowed types are keyed by one question |
| Devices keep their own cursor, dedupe by event id, and `refetch` outside the replay window | at-least-once to devices stays correct |
| No outbox | the channel append is idempotent and observable (ADR 0053 is for effects that are neither) |

| Crash point | State after the crash | Recovery |
|---|---|---|
| C1 domain event appended, hub dies before the doorbell | cursor behind the log | next open or wake reads it |
| C2 channel event appended, cursor not saved | event in the channel log, cursor old | catch-up re-derives it, the key drops it |
| C3 cursor temp file written, not renamed | old cursor intact (atomic rename) | as C2 |
| C4 channel line torn mid-write | the log repairs its tail on open | event re-derived, cursor never passed it |
| C5 fan-out lost (slow consumer, network) | event in the log | device resumes from its cursor; `refetch` outside the window |
| C6 device processed it, died before saving its cursor | device cursor old | replay again, device dedupes by id |
| C7 mailbox full | cursor unchanged | pump retries with backoff |
| C8 anchor missing (log restored, truncated) | cursor points nowhere | rescan of that project, idempotent |

#### As built (slices D1 to D6)

- **Reader.** `eventlog.Store.ReadAfter(project, anchorID, hint, fn)` streams the envelopes after an anchor (file order, upcast, the torn last line skipped and reported, `ErrAnchorNotFound` when the anchor is not in the file) with the byte offset after each line; `ReadAllAfter` visits the projects in slug order and rescans a project whose anchor is missing. The offset is used only when the line that ends at it holds the anchor. 100k-event log: 0.27 ms with a valid hint, 88 ms without.
- **First start (INK-69 Q14 = A).** With no `cursor.json` and an empty channel log, the first pass moves every project anchor to the end of its log and announces nothing; a device gets the history by `refetch`. The cursor is saved at the end of that pass even if no project exists yet, so the next start is not a first start. A missing file beside a non-empty channel log is a lost cursor and rescans.
- **Cursor.** `session/cursor.json` is `{version, channel_head, projects: {slug: {id, offset}}}`, written with `atomicfile.Write`. A missing, corrupt, wrong-version or invalid file means "rescan every project"; so does a `channel_head` that the channel log does not hold (the log was restored or deleted). The cursor is saved once per pass and at close, after the channel appends of that pass.
- **Where it lives.** The pump is a part of the session runtime of a profile (`internal/platform/session`), not of the generic `activation` package: it needs the project store and the channel log, and the activation stays a mailbox. `Hub.Wake(scope)` is the doorbell: it records the scope in a set and signals a capacity-one channel; one loop owned by the hub opens the runtime (the open itself catches up before the first subscriber) and runs one pass. A failed pass is retried after `RetryAfter`. `Hub.Close` stops the loop first, then closes the runtimes, which save the last checkpoint.
- **Keys.** The channel log keeps the keys of every event it holds (rebuilt from the file at open). The pump's emit closure runs on the mailbox goroutine and returns nothing when the key is known, so a command and the feed for the same answer are ordered and make one event. The key is registered only when the line is appended, so a rejected command cannot hide a later confirmation.
- **Audience.** The channel envelope has no spare field and the project log schema must not change, so the audience rides in the envelope subject: `session/client` (comma-separated kinds). A bare `session` is an INK-68 line and is visible to every kind. `activation.Event.Audience` carries it; `SubscribeAs(kind)` filters live events and the replay. The remote device's kind is its token kind, the local socket is `client`.
- **Projection reads the envelope's `subject` and `rev` only** (`question/<id>`, revision), never `data`, so no word of an answer can reach the channel.
- **Per profile (INK-69 H7, design before the code).** The session hub no longer knows one profile. `Config.Hold(ctx, scope)` asks the app to acquire the scope's `ProfileRuntime` (so an unknown or archived profile is `404` before any session directory exists, Q9 = A); the hub keeps that
  hold for the whole life of the profile's session runtime (activation, log, pump) and for each socket, so a profile with an open channel socket is never idle-closed (the H3 invariant, now for sockets) and the pump never reads a closed store.
  `Config.Feed(scope)` returns the profile's event store from a table the app fills when a profile opens and clears when it closes (a lookup, never an acquire: `Wake` runs inside the profile's own bus and open, where an acquire would wait for itself). Every profile's shell registers the same
  doorbell reaction on its own bus and rings `Wake(its scope)` once when it opens, so a profile that was idle-closed catches up from its durable `cursor.json` as soon as it reopens. `Hub.CloseIdle(ttl)` closes the session runtimes that no socket and no pass use (saving the checkpoint, then releasing the hold), driven by
  the same sweeper as the profile registry and *before* it, so a profile with no open channel can go idle and one with a socket cannot. The command effect is per scope (H6): an answer sent on alpha's channel is confirmed in alpha's inbox.
  `question_asked` end to end for devices (D7) is still open: the feed announces it, the contract example and the device tests come with D7.

### The feed and its allow-list

`Project(kind, envelope)` maps a domain event to a channel event for a token kind; a type with no row is never sent. Data is ids and revisions only, never words or bodies.
The log stores each event's audience and fan-out and replay filter by the subscriber's token kind.

| Domain event | Channel event | Data | `client` | Key |
|---|---|---|---|---|
| `QuestionAsked` | `question_asked` | `question_id`, `question_rev`, `seq` | yes | question id + revision |
| `AnswerConfirmed` | `answer_recorded` | `question_id`, `question_rev`, `seq` | yes | question id + revision |
| anything else | none | none | no | none |

Adding a type: owner decision (INK-69 Clarify), ids-only data, one registry row with its key, a schema entry and example, a visibility and duplicate test, a row here.

### One consumer per profile in a multi-profile hub

With ADR 0070 each `ProfileRuntime` owns its activation and feed; the session hub (host-level) asks the runtime of the request's scope. See `users-profiles-and-local-core`.

## The client side of the channel (INK-68 plan step 6)

Package `desktop/shell/sessionclient` (the shell's Go core, ADR 0061 and 0062; Kotlin stays for device bridges only). It is a client of the contract `session/v1/message` and shares no struct with the hub: the schema is the interface. Placement: it is shell code (like `hubclient`), not `internal/platform`, because only the shell dials a hub; the hub-side package stays `internal/platform/session`.

```
Start -> connecting --welcome--> ready --connection lost / bye shutdown, slow_consumer--> backoff --> connecting
              |                     |
              +-- 401/403 on upgrade, bye revoked|unauthorized --> revoked (final, no retry)
              +-- protocol error, Close ------------------------> closed  (final)
```

| Concern | Rule |
|---|---|
| Token | only in the `Authorization: Bearer` header; the config refuses a URL with a query, fragment or user info and `ws` off loopback; never logged (logs carry the state, the profile and error text, not the header) |
| Hello | first frame, with `profile` and the stored `cursor` (only if it is a ULID) |
| Welcome | the hub sends `head` (the newest channel event id at attach time, omitted for an empty log) beside `replay`. `from_cursor`: the replayed events arrive as ordinary events. `none` and `refetch`: the cursor is cleared (the hub's `head` is adopted when it sends one), `Refetch` is called so the UI loads REST |
| Events | delivered in arrival order to each `Subscribe` channel (bounded; a subscriber that lags is ended with `ErrLagged` and refetches); an event at or before the cursor is dropped as a duplicate; the cursor is saved after delivery (at-least-once, so C6 above stays correct) |
| Cursor store | `CursorStore`; `FileStore` writes a temp file and renames it (mode 0600) |
| Commands | `Send` returns the ack (`accepted`, `rejected`, `conflict` with the current version); it fails fast when not ready or when the bounded queue is full; a timeout is `ErrTimeout`; a connection that ends first is `ErrDisconnected` (the command may have run: resend with the same id, see INK-68 Clarify Q8, Q9) |
| Liveness | a ping every interval, a pong for each hub ping; a hub silent for three intervals is dropped and the client reconnects |
| Backoff | `base * 2^attempt` capped, then half fixed and half random; restarts after a welcome; the sleep and the jitter are injectable for tests |
| Shutdown | one owned loop goroutine; the writer and heartbeat goroutines are joined before a connection ends; `Close` is idempotent, cancels, waits and returns the cursor-save errors it saw |

The web UI is not changed: it keeps SSE through the shell (ADR 0067). A later step feeds the shell's SSE stream from `Subscribe` and calls the UI's refetch from `Refetch`.
