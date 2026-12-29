---
status: proposed
date: 2026-12-28
---

# 0067 — A WebSocket session channel between client and hub, and no Proto.Actor cluster now

> **Scope fixed by [ADR 0073](0073-sse-for-one-way-streams-and-websocket-only-for-the-device-command-channel.md) (2026-12-29):** the WebSocket is used only for the device command channel; every one-way stream (the UI's events, mission activity, the steward chat) stays SSE, with `Last-Event-ID` resume (INK-60).

- **Spec:** [INK-68](../specs/INK-68-client-server-transport-and-virtual-actors-with-proto-actor.md) · **Builds on:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md), [ADR 0008](0008-contracts-validated-not-generated.md)

## Context
The owner proposed virtual actors and a virtual cluster on Proto.Actor (Go and Kotlin) with gRPC, in the way Claude Desktop and
Claude Code work in remote mode, without a cloud mode. The libraries were read and probed (INK-68). The Kotlin library is
unmaintained since 2020 and has no cluster. The Go library has cluster grains and identity lookup, but a cluster client
holds the whole cluster's authority through one shared secret, and our state (event log, index, git worktrees, agent CLIs)
is pinned to one machine, while ADR 0065 already gives each profile one explicit home.

## Decision
1. **Between client core and hub there is a WebSocket session channel** (`/v1/session`, subprotocol `agentink.v1`, JSON messages), as
   Codex and Orca use WebSocket for live traffic (owner decision, 2026-12-28). It carries `hello` (client kind, device, profile,
   resume cursor), `command` (with the expected version), `event` (with an id), `ack`, `ping` and close codes. **The existing
   `/v1` REST routes stay HTTP request and response** and move to the channel only when a route needs ordering or a stream.
   The web UI keeps its loopback HTTP and SSE to the shell for now (no change to `sse-worker.js`, `realtime.js` or the CSP);
   the shell core holds the channel to the hub and feeds the UI. Moving the UI itself to WebSocket is a later step.
   - **Auth:** a per-device token (kind `client`, ADR 0058) in the `Authorization` header or the subprotocol, never in the URL or a
     log. Off loopback the hub refuses to listen without TLS and tokens, as Codex refuses an unauthenticated non-loopback socket.
     The `Origin` is checked (cross-site WebSocket hijacking), the Host guard stays, revoking a device closes its sockets.
   - **Resume:** `hello` carries the last event id; the hub replays from `events.jsonl` within the replay window, otherwise it tells the
     client to refetch projections. This answers INK-55 Q4 over the channel (SSE `Last-Event-ID` stays for the browser path).
   - **Limits:** message size limit, heartbeat ping, bounded send queue; a slow device is dropped and resumes from its cursor.
   - **Library:** `github.com/coder/websocket` (context support, `OriginPatterns`, subprotocols, custom `HTTPClient` for dialling a
     Unix socket, read limit, ping) is the candidate; its licence is checked and an `ACKNOWLEDGMENTS.md` entry added when it is
     first used. This ADR is the decision record for that dependency.
2. **No Proto.Actor cluster, no virtual actors, no Kotlin actor library now.**
3. **We build the actor idea ourselves, small, because the need is several devices on one profile at once** (PC and tablet). Inside the
   hub each profile and each mission is an identity-addressed *activation* with one mailbox, on the per-profile runtime registry
   (ADR 0064). Commands carry an expected version and pass through the pure `decide`; events fan out to every attached device
   with a per-device cursor, and a reconnecting device replays from `events.jsonl`. Codex and Orca work the same way (one
   authoritative runtime, many clients, replay on reconnect) without a distributed actor framework. The code sits behind a port, so
   GoAkt, Hollywood or Proto.Actor can replace it if the triggers of point 5 fire.
4. **JSON Schema stays the contract source** (ADR 0008); gRPC remains limited to the host daemon link (ADR 0022).
5. **Revisit triggers** for a cluster: a second hub node for one instance is wanted, or per-profile concurrency on one hub is a
   measured bottleneck. Any adoption then needs its own ADR, per-user and per-profile authorisation on top of the cluster
   secret, TLS or mTLS on every link, movable state and an `ACKNOWLEDGMENTS.md` entry.

## Evidence from reference products (INK-68 F10 to F13)
- **Codex:** one app-server, JSON-RPC over stdio, WebSocket and a Unix socket; a non-loopback WebSocket refuses to start without token auth; host enrolment with pairing and revoke; replay of unfinished items after `thread/resume`.
- **Orca:** one runtime (in Electron or headless `orcad`), many views over WebSocket; private network recommended; an end-to-end encrypted relay for phones.
- **Claude Code:** source not public; the changelog shows `claude remote-control` serving a session to mobile apps and to several devices.

## Consequences
- One new dependency (a WebSocket library) and no second description language; JSON Schema contracts stay (ADR 0008) and gain a `session` message schema with examples. The web UI path is unchanged at first.
- We write and test the activation layer ourselves (mailbox, expected version, fan-out, replay). Two devices editing offline and merging later is not solved here and needs its own spec.
- The channel replaces the plan of SSE ids for devices only; browsers keep SSE with `Last-Event-ID`, so the hub serves both from one event source.
- Two transports (SSE for the browser, WebSocket for the client core) mean two places to test resume; a shared replay function keeps them equal.
- We give up location transparency and automatic failover, which ADR 0065 already declined for profiles.
- Real-time features that gRPC streaming would ease are met by the WebSocket channel with replay; if that fails in tablet trials, Option B is the next step, not C.
- The two Proto.Actor clones stay outside the repository as read-only references.

## Alternatives considered
- **HTTP and SSE only (the earlier form of this ADR):** no new dependency, but a one-way stream plus POST makes ordered commands, acknowledgements and resume awkward for several devices; replaced by the channel above.
- **Proto.Actor cluster with gRPC (proposal):** deferred, see Context and the revisit triggers.
- **gRPC streams without actors:** typed, but a second description language, 234 routes to translate and gRPC-web for the UI.
- **GoAkt or Hollywood instead of our own layer:** possible behind the same port; not chosen now because the need is one mailbox and a fan-out over our event log, and neither was built or measured here.
- **Kotlin actors on tablets:** the library is dead and JVM-only, and the client core is Go (ADR 0062).
