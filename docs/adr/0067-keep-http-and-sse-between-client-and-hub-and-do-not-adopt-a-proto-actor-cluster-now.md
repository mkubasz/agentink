---
status: proposed
date: 2026-12-28
---

# 0067 — Keep HTTP and SSE between client and hub, and do not adopt a Proto.Actor cluster now

- **Spec:** [INK-68](../specs/INK-68-client-server-transport-and-virtual-actors-with-proto-actor.md) · **Builds on:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md), [ADR 0008](0008-contracts-validated-not-generated.md)

## Context
The owner proposed virtual actors and a virtual cluster on Proto.Actor (Go and Kotlin) with gRPC, in the way Claude Desktop and
Claude Code work in remote mode, without a cloud mode. The libraries were read and probed (INK-68). The Kotlin library is
unmaintained since 2020 and has no cluster. The Go library has cluster grains and identity lookup, but a cluster client
holds the whole cluster's authority through one shared secret, and our state (event log, index, git worktrees, agent CLIs)
is pinned to one machine, while ADR 0065 already gives each profile one explicit home.

## Decision
1. **Between client and hub the transport stays HTTP/JSON with SSE**, hardened as INK-55 plans: per-device tokens, TLS,
   SSE event ids and a replay window. The shell proxies it for the web UI.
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
- No new dependency and no second description language; the web UI path is unchanged.
- We write and test the activation layer ourselves (mailbox, expected version, fan-out, replay). Two devices editing offline and merging later is not solved here and needs its own spec.
- A WebSocket transport, as Codex and Orca use, stays an option if SSE with POST proves too thin for live terminals; not decided here.
- We give up location transparency and automatic failover, which ADR 0065 already declined for profiles.
- Real-time features that gRPC streaming would ease must be met by SSE with replay; if that fails in tablet trials, Option B is the next step, not C.
- The two Proto.Actor clones stay outside the repository as read-only references.

## Alternatives considered
- **Proto.Actor cluster with gRPC (proposal):** deferred, see Context and the revisit triggers.
- **gRPC streams without actors:** typed, but a second description language, 234 routes to translate and gRPC-web for the UI.
- **GoAkt or Hollywood instead of our own layer:** possible behind the same port; not chosen now because the need is one mailbox and a fan-out over our event log, and neither was built or measured here.
- **Kotlin actors on tablets:** the library is dead and JVM-only, and the client core is Go (ADR 0062).
