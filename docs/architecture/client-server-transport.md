# Client-server transport

Status: proposed (INK-68, [ADR 0067](../adr/0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md)).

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
