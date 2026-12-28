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
| Replay | `none` (no cursor), `from_cursor` (cursor inside the replay window), `refetch` (cursor unknown or older than the window) |
| Commands | `inbox.answer` (payload `question_id`, `question_rev`, `words`, optional boolean `stamp` that is mapped to the slice's stamp field only when true and never inferred from the token) is the only command (ADR 0068 Q7: no missions, no host files; anything else is `rejected` `command_not_allowed`); ordered by the mailbox, an `expected_version` mismatch is a `conflict` ack; after the pure decider accepts, an activation effect records the answer through the inbox's own `confirmanswer` slice, whose refusals become a `rejected` ack and append nothing |
| Events | `answer_recorded` carries the question id, revision and sequence, never the answer text; other devices refetch the inbox |
| Limits | frame limit 64 KiB (`bye too_large`), library hard limit 256 KiB (close 1009); heartbeat `ping` every 15 s, a silent peer is closed after 45 s; bounded outbound queue, a slow device gets `bye slow_consumer` and resumes from its cursor |
| Revocation | `App.OnDeviceRevoked` closes the device's sockets with `bye revoked`; the request context of `Bearer` is cancelled as well |
| Shutdown | the hub is a managed lifecycle unit: stop sends `bye shutdown` to every socket, waits for them and closes the activations and their logs (`Close` is idempotent) |

### First domain bridge

`AnswerConfirmed` (a question confirmed by the browser panel, the CLI, the e-ink reader or a batch) is announced on the channel as `answer_recorded` (`question_id`, `question_rev`, `seq`). The bridge is a `bus.React` reaction (not replayed at start) on a bounded queue and one worker drained by `App.Close`; it is off for a zero-value config and on by default (`AGENTINK_SESSION_BRIDGE`). Answers made through the channel are skipped (actor `channel:<device>`), so one confirmation is one event. A `client` token sees ids and revisions only, never the words. Delivery is at most once; a device refetches the inbox on reconnect. No other domain event is bridged yet.
