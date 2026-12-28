# Client-server transport

Status: proposed (INK-68, [ADR 0067](../adr/0067-keep-http-and-sse-between-client-and-hub-and-do-not-adopt-a-proto-actor-cluster-now.md)).

Between the client core (Go in the Wails shell; Kotlin only for device bridges) and the hub, the transport stays HTTP/JSON with SSE.
The two diagrams in `diagrams/` show the options (`client-server-transport-options`) and how virtual actors would map onto AgentInk
and where the mapping stops (`virtual-actors-mapped-onto-agentink`).

| Rule | Why |
|---|---|
| Per-device tokens, TLS, SSE event ids and replay (INK-55) | a remote client needs authorisation per device and per profile |
| Identity-addressed activations with one mailbox per profile and mission, inside the hub | gives the actor ordering without a framework; the single writer enforces it |
| A cluster secret is never the only boundary | a Proto.Actor cluster client holds the whole cluster's authority |
| State stays on the profile's home (ADR 0065) | event log, index, git and agent CLIs cannot follow an activation |
| Revisit when a second hub node or a measured bottleneck appears | the only cases where a cluster pays for itself |
