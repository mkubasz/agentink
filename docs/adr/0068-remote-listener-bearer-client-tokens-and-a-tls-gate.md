---
status: proposed
date: 2026-12-28
---

# 0068 — The remote listener: bearer client tokens, a TLS gate and a narrow route set

- **Spec:** [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md) (Q3 answered A; plan item INK-59) · **Refines:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md) point 5 · **Builds on:** [ADR 0027](0027-kubernetes-deployment.md), [ADR 0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md)

## Context
Tablets and a desktop that uses another hub reach `agentinkd` over a network. The hub has no login (ADR 0027); the readers' device
tokens exist (24 random bytes, sha256 at rest, `DeviceRevoked`) but only for WebDAV. The session channel of ADR 0067 needs the same
tokens on its upgrade, and must learn when one is revoked.

## Decision
1. **Device tokens get a kind:** `reader` (today's default, WebDAV only, needs projects) and `client` (a shell or tablet, bearer only).
   `DeviceAdded` carries `kind`; an event without it is a reader, so the log replays unchanged. A reader token never opens the remote
   listener and a client token never opens WebDAV: each authenticator checks the kind.
2. **One opt-in remote listener** (`--remote-listen host:port`, off by default) serves the restricted route set of `web.sock`
   (`ShellHandler` routes: no `/v1/devices*`, no socket-only routes). **Every request, on every address including loopback, needs
   `Authorization: Bearer <client token>`**; there is no switch that turns that off. Missing, unknown, revoked and reader tokens all
   get the same `401` with `WWW-Authenticate: Bearer`, so the answer is not an oracle. `Origin` and `Host` are not trusted or checked
   (the caller is not a browser); the token is the boundary.
3. **Requests that come in on this listener are marked remote.** The launch guard refuses a remote-marked request even when the peer
   is loopback (a reverse proxy such as `tailscale serve` connects from loopback) and even with `HTTPTrustProxy`. So mission launch and
   control, and the routes that read host files, are `403` for a client token. Widening that is a separate decision (INK-55 Q7).
4. **The hub refuses to start the listener unsafely.** `Validate` and the bind step fail loudly (never a panic) when the address is
   not loopback and either (a) TLS is not assured or (b) no active `client` token exists. TLS is assured by a certificate and key
   (`--remote-tls-cert`, `--remote-tls-key`, standard library `crypto/tls`, TLS 1.2 minimum) or by the explicit declaration
   `--remote-tls-proxy` ("an ingress or `tailscale serve` terminates TLS"). A loopback bind is exempt from (a) and (b): it is how
   `tailscale serve` is used. A cert without a key (or the reverse) is an error.
5. **Tokens appear nowhere but the header.** Never in a URL or query (not read from there), never in a log line (the access log
   records the route pattern only), never in an event (only the sha256 hash), never in an error body. The token is shown once by
   `agentink-cli device add --kind client`. Comparison is constant time over the hashes.
6. **Revocation is observable.** `Devices` offers `OnRevoked(func(name string)) (cancel func())`, called after the projection
   applied `DeviceRevoked` (never while it holds its lock, and the callbacks must not block). The remote listener uses it to cancel
   the context of every in-flight request of that device (an SSE stream ends at once); the session channel (INK-68, next task) uses
   the same hook to close its sockets.
7. **No new dependency:** standard library only.

Alternatives considered:
- *mTLS, OIDC at the ingress:* INK-55 Q3 chose device tokens; both stay possible later in front of the listener.
- *Token in a query string or WebSocket URL:* rejected, it lands in proxies' logs and browser history.
- *Let the hub terminate TLS only:* excludes the Kubernetes ingress and `tailscale serve`, which the spec names; so both a declared
  proxy and own certificates are accepted.
- *A listener that starts without tokens and warns:* simpler to bootstrap, but a mistake exposes a listener that no one can use or
  that a later token addition silently opens; refusing is the safer failure (Q6 asks the owner to confirm).

## Consequences
- Easier: the session channel and the shell proxy have one authenticator and one revocation hook; old event logs replay unchanged.
- Harder: the first remote start needs two steps (create a client token on the running hub, then start with `--remote-listen`);
  the declared-proxy mode trusts the operator's word that TLS exists.
- Not decided: per-token scopes (read-only clients, per-project), token expiry, binding a token to a tenancy profile (ADR 0064)
  before the per-profile registry exists. They are Q7 to Q10 in the spec.
