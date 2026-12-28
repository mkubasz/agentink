---
id: INK-68
title: Client-server transport for tablets and desktop, and whether virtual actors on Proto.Actor fit
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-28
updated: 2026-12-28
tags: [spec/INK-68, area/hub, area/mobile, area/transport]
---
<!-- spec-card -->

# INK-68 — Client-server transport for tablets and desktop, and whether virtual actors on Proto.Actor fit

## Summary

The owner proposes to shape the client (tablet, desktop) and the server (daemon) like Claude Desktop and Claude Code in
their remote mode (no cloud mode planned), using a **virtual actor** model and a **virtual cluster** on **Proto.Actor**
(Go and Kotlin) with **gRPC** as the protocol. This spec weighs that proposal against what we have (ADR 0057, 0058,
0061, 0062, 0064, 0065, INK-55) from the code of both libraries cloned beside the repository (2026-12-28) and a
measured build probe. Result: **do not adopt the Proto.Actor cluster now**; keep HTTP/JSON with SSE and finish INK-55;
take the *ideas* that fit (identity-addressed activations per profile) inside the hub; keep the revisit triggers in
[ADR 0067](../adr/0067-keep-http-and-sse-between-client-and-hub-and-do-not-adopt-a-proto-actor-cluster-now.md).

## Findings

| # | Finding | Evidence |
|---|---|---|
| F1 | **The Kotlin library is not usable.** Last commit 2020-04-01, Kotlin 1.3.41, gRPC 1.22.1, README "experimental"; modules are `proto-actor`, `proto-mailbox`, `proto-remote`, `proto-router` only: **no cluster, no virtual actors**. It is JVM and Gradle (gRPC-netty), so it cannot run in Kotlin/Native on iOS. | `protoactor-kotlin` clone, `README.md`, `build.gradle`, module listing |
| F2 | **The Go library has what the proposal needs on the server side**: cluster with grains (`grain.proto`), identity lookup `disthash`, providers for Consul, etcd, Kubernetes, ZooKeeper and an automanaged one, gossip, gRPC remoting, `StartClient`. It calls itself beta, "the API might change until 1.0". | `protoactor-go/cluster`, `README.md` |
| F3 | **Cluster clients hold cluster authority.** Members and clients must share one secret, sent as a bearer token on the remoting stream; the plaintext transport is the default, TLS is yours to configure, and a stolen token "acquires cluster authority". There is no per-user or per-profile authorisation in that model. | `docs/security/cluster-remoting.md` |
| F4 | **Footprint is moderate and mobile-capable for the Go side.** A probe importing `cluster`, `disthash` and `remote` pulls 283 packages, none from Consul, etcd, Kubernetes, Couchbase or ZooKeeper (providers are separate), builds for `linux/arm64` and `android/arm64` with `CGO_ENABLED=0` (about 19.9 MB for an empty program on linux/arm64, not stripped); `ios/arm64` needs cgo, as every Go program on iOS does. Nothing was run on a device. | probe module in the scratchpad |
| F5 | **Our client core is Go, not Kotlin.** ADR 0062 puts the shell core in Go (Wails); Kotlin holds device bridges and contract tests. A Kotlin actor library therefore has no place to live. | ADR 0061, ADR 0062 |
| F6 | **Our server state is local and pinned.** `events.jsonl`, `index.duckdb`, git worktrees, `rex`, and the Claude CLI all live on one machine. Virtual actors assume state that can follow an activation; ours cannot without a migration. | ADR 0001, 0005, 0012, 0065 |
| F7 | **We already decided the opposite of placement transparency.** ADR 0065 gives a profile one explicit *home* and moves it only by export and import. A cluster's value is to hide where an actor lives. | ADR 0065 |
| F8 | **Protobuf and gRPC were declined for contracts** (ADR 0008, JSON Schema, hand-written types); gRPC is proposed only between host daemon and hub (ADR 0022, INK-19). The web UI speaks HTTP and SSE (234 routes) and a WebView cannot speak native gRPC (needs gRPC-web). | ADR 0008, 0022; `internal/platform/api` |
| F9 | **Wire compatibility Kotlin 2020 to Go today was not checked** (the proto comparison failed on a path glob). It is irrelevant given F1 and F5, but it is not established either way. | not checked |
| F10 | **How Claude Desktop and Claude Code behave in remote mode** is general knowledge here (a thin client; the session runs on the remote machine; an authenticated, resumable stream), not read from their sources in this session. | not verified |

## Options

| Option | What it is | Fit |
|---|---|---|
| A. HTTP/JSON + SSE (today) | Per-device tokens, TLS, SSE event ids and a replay window (INK-55 Q3, Q4) | Fits the web UI, ADR 0008, 0058 and 0065; no new dependency; work is already planned |
| B. gRPC streams, typed protobuf | One bidirectional stream between client core and hub, no actor framework | Better typing and resume, but a second description language, 234 routes to translate and gRPC-web for the UI; benefit small while the shell proxies HTTP anyway |
| C. Proto.Actor cluster, virtual actors | Profiles, missions and sessions as grains; clients join as cluster clients | Strong server-side idea, weak fit: shared secret gives full authority (F3), state is pinned (F6), no Kotlin cluster (F1), conflicts with ADR 0065 (F7) |

## What

1. Record the decision of ADR 0067: **A now**, with revisit triggers for B and C.
2. Take the useful part of the proposal into the hub without a framework: identity-addressed **activations** with one mailbox per
   profile and per mission, on the per-profile runtime registry (ADR 0064); order guaranteed by the single writer.
3. Write down what a later Proto.Actor adoption would need: authentication per user and profile on top of the cluster
   secret, TLS or mTLS on every link, state that can move, and a Kotlin or Swift story for tablets (or a Go core there).
4. Keep both libraries' clones as read-only references beside the repository; nothing from them enters this repository.

## Constraints

- ADR 0003: no source from dark-factory enters the repository; Proto.Actor is Apache-2.0 and is only read here; any later dependency needs its own ADR and an `ACKNOWLEDGMENTS.md` entry.
- The hub stays the single writer; a transport must not create a second one.
- Authorisation stays per device and per profile (ADR 0058, 0064); a shared cluster secret is not accepted as the only boundary.
- The strict CSP and loopback guards stay.

## Out of scope

Cloud mode, multi-hub clusters, moving a profile between nodes automatically, a Kotlin actor runtime, replacing JSON Schema contracts.

## Clarify

### Q1. What is the problem the proposal should solve first?
- **A (recommended):** a reliable remote mode for tablets and desktop: reconnect, replay, several devices on one profile (this is A, INK-55).
- B: a typed wire contract between client and hub (B).
- C: several hub nodes with automatic placement (C); only with a multi-node plan, which is not on the roadmap.

### Q2. Revisit triggers for C?
- **A (recommended):** revisit when a second hub node for the same instance is wanted, or when per-profile concurrency on one hub is a measured bottleneck.
- B: revisit at a fixed date.
- C: never.

### Q3. Do we want a time-boxed spike of Proto.Actor in the hub only (no client changes)?
- **A (recommended):** no; the single writer and per-profile registry cover our need.
- B: yes, 2 days: one profile as a grain on `automanaged` with two local nodes, to measure the cost.

## Plan

1. Write ADR 0067 and the architecture note `client-server-transport.md`; add the two diagrams to the canvas.
2. INK-55 carries the real work for Option A (tokens, TLS, SSE ids and replay).
3. In the INK-66 plan step for the per-profile runtime registry, state the activation and mailbox rule from What 2.
4. If the owner chooses Q3-B, add a spike spec with its own gate; otherwise close this spec as a decision record.

## Gate rows

| Row | Check |
|---|---|
| G1 | Findings cite the clones or the probe; F9 and F10 stay marked as not checked |
| G2 | The footprint probe is reproducible from the Log (module, commands, numbers) |
| G3 | ADR 0067 states the decision, the alternatives and the revisit triggers |
| G4 | Both diagrams exist as `.mmd` and `.excalidraw` and are merged into `docs/summary/Agentink-Diagrams.excalidraw` |

## Log

- 2026-12-28 — opened with ADR 0067 (docs only). The two Proto.Actor repositories were cloned shallowly beside the
  repository (`../protoactor-go`, `../protoactor-kotlin`, read only). Probe: a scratch module importing
  `cluster`, `cluster/identitylookup/disthash` and `remote` with a `replace` to the clone; `go list -deps` gave 283 packages, none
  from Consul, etcd, Kubernetes, Couchbase or ZooKeeper; `GOOS=linux GOARCH=arm64`, `GOOS=android GOARCH=arm64` built with `CGO_ENABLED=0`
  (linux/arm64 about 19.9 MB, empty program); `GOOS=ios` needs cgo. No code of the clones was copied or run.
