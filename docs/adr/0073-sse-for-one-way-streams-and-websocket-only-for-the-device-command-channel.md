---
status: proposed
date: 2026-12-29
---

# 0073 — SSE for one-way streams, and WebSocket only for the device command channel

- **Specs:** [INK-68](../specs/INK-68-client-server-transport-and-virtual-actors-with-proto-actor.md), [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md) (SSE resume, INK-60) · **Builds on:** [ADR 0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md), [ADR 0069](0069-guaranteed-delivery-by-a-durable-consumer-cursor-in-the-profile-activation.md), [ADR 0071](0071-clients-are-thin-and-keep-no-duckdb-only-a-minimal-sqlite-store.md)

## Context
ADR 0067 chose a WebSocket channel for devices and kept loopback HTTP and SSE for the browser UI. The owner asked on 2026-12-29 to
use WebSocket wherever it is possible. The routes were inventoried and the two transports compared by function. The owner then decided
the same day: **WebSocket only where it is needed**, SSE everywhere else.

What each transport is for:
- SSE is one way (hub to client), plain HTTP, and the browser's `EventSource` reconnects by itself and sends `Last-Event-ID`.
  It passes proxies and the existing HTTP middleware (`RecoverPanic`, `LogAccess`, the launch guard), and the credential travels
  in the usual request header. LLM providers use it for the same reason: one request, a streamed answer, no session.
- WebSocket is two way. A browser cannot set `Authorization` on it, reconnect and resume are written by hand, and a gateway has to
  upgrade the connection. In return the client can send commands with acknowledgements, idempotency keys, a heartbeat and a cursor,
  and the hub can close the socket when a token is revoked.

## Decision
1. **WebSocket is used only for the device command channel** `GET /v1/session` (ADR 0067): a client that sends commands and needs
   acknowledgements, idempotency, a cursor, a heartbeat or immediate revocation. Those are the thin clients on tablets and phones and the
   Go client core (`desktop/shell/sessionclient`) on a remote host. No other route is a WebSocket.
2. **SSE stays for every one-way stream:**
   - `GET /v1/events` (the UI's event stream, one `EventSource` in the SharedWorker, `sse-worker.js` and `realtime.js`);
   - `GET /v1/missions/{id}/activity/stream`;
   - the response of `POST /v1/steward/chat` (one request, a streamed answer);
   - the LLM providers' own streaming, which is their protocol and not ours to change.
3. **One event source, two views.** Both transports read the same per-profile event source and use one shared replay function, so a
   client resumed over SSE and one resumed over the channel see the same events in the same order (ADR 0067 consequence, kept).
4. **SSE gets resume (INK-60).** `GET /v1/events` frames carry the event id as the SSE `id`, the hub honours `Last-Event-ID` from a
   replay window, and answers a `reset` frame when the id is older than the window so the client refetches projections. This does
   not change the route pattern, so `routes.golden` is untouched. The browser's `EventSource` needs no code for it.
5. **A new WebSocket route needs an ADR.** The test is the one in decision 1: the route must carry client-to-hub messages that need an
   acknowledgement, an idempotency key or revocation. A stream that only flows to the client is SSE.
6. **A native Kotlin client** (ADR 0071) uses the channel for its commands and the channel's events. It reads the mission activity
   stream over SSE (a second, one-way connection) until a spec adds activity topics to the channel; that is a later decision, not
   assumed here.
7. **Nothing changes in the built code.** The CSP, `sse-worker.js`, `realtime.js`, the shell proxy and the route patterns stay as they
   are. The rule "every new SSE event type is registered in `sse-worker.js` and `realtime.js`" stays.

## Consequences
- The UI keeps its single `EventSource`, its automatic reconnect and its CSP; no rewrite and no `ws:` entry in `connect-src`.
- Two transports mean two places to test resume; the shared replay function and one test table (SSE and channel against the same
  fixtures) keep them equal.
- A Kotlin client holds two connections (channel and activity SSE) until activity topics are added; accepted for now.
- `Last-Event-ID` (INK-60) becomes a small hub change, not a transport change. It is still to be built.

## Alternatives considered
- **WebSocket wherever possible (the owner's first request):** one transport, but it rewrites the UI worker, the CSP and the shell proxy,
  gives up `EventSource`'s reconnect, and the UI sends nothing through the stream. Rejected on function, not on cost alone.
- **SSE for devices as well (the earlier form of ADR 0067):** one-way, so commands, acknowledgements and revocation need a second path;
  replaced by the channel for exactly those clients.
- **Activity topics on the channel now:** removes the Kotlin client's second connection, but needs a topic model and quotas on the
  channel before any consumer exists; deferred.
