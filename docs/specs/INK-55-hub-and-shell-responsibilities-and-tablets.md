---
id: INK-55
title: What else should move from the hub to the shell, and how iPad and Android tablets connect
step: analyst
status: todo
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-27
updated: 2026-12-27
tags: [spec/INK-55, area/desktop, area/hub, area/mobile]
---
<!-- spec-card -->

# INK-55 — What else should move from the hub to the shell, and how iPad and Android tablets connect

## Summary

[INK-54](INK-54-desktop-shell-owns-the-ui.md) moves the UI and its web server into the desktop shell and leaves
the hub with the API and "the remaining functionality". The owner asks whether more should move out of
`agentinkd`, and wants the answer to account for a macOS desktop, an iPad (read here as "Mac tablet") and an
Android tablet. This spec is an analysis with a recommendation, not an implementation: it sorts every
responsibility of the hub into *stays*, *moves to the shell*, or *new in the shell*, gives the reasons, and
defines the one thing tablets need that does not exist yet, an authenticated remote connection to a hub.

**Verdict in one paragraph.** Very little more should move. The hub's work is stateful and needs host tools
(git, Rex, agent CLIs, Typst, DuckDB, the OCR worker); it must remain the single writer, and none of it can run
on iPadOS or Android. What moves is presentation and operating-system integration. What is new in the shell is
a connection layer: it can talk to a local hub (desktop) or to a remote hub (tablet, or desktop to a
workstation or cluster) with the same UI.

## Why

- A tablet application cannot spawn `agentinkd`: iOS and iPadOS do not allow an app to start helper executables,
  and an Android app is a poor host for a long-lived native daemon with DuckDB, Typst and git. Tablets must be
  clients of a remote hub.
- The hub has no login of its own (ADR 0027): it relies on loopback, Unix sockets, device tokens for WebDAV
  and a reverse proxy in Kubernetes. A tablet that crosses a network needs a real, narrow, authenticated API.
- Moving logic that owns state to the client would create two writers. The decision must be explicit so later
  specs do not erode the hub by accident.

## What

### 1. Responsibility map (the analysis)

| Area | Today | Verdict | Reason |
|---|---|---|---|
| Event log, DuckDB index, projections, SSE fan-out | hub | **stays** | Truth and the single writer (ADR 0005, 0012); a second copy on a tablet would diverge |
| Questions, inbox, answers, spec flow, workflow engine | hub | **stays** | Domain decisions and events; the shell only renders and submits |
| Mission launch, Rex panes, worktrees, git, agent CLIs | hub | **stays** | Needs host tools and a filesystem; impossible on tablets |
| Sandboxes, Scout, OpenShell, hosts (gRPC to remote daemons) | hub | **stays** | Network and process control, long-lived controllers |
| Typst rendering, OCR worker, WebDAV for e-ink readers | hub | **stays** | Heavy native tools, per-device tokens, handwriting data handling (security.md) |
| Steward, Orders, Knowledge (spawn CLIs, DuckPGQ) | hub | **stays** | Same host-tool and state reasons |
| Backup, restore, outbox, integrations | hub | **stays** | Durable side effects, `bus.React` workers drained on close |
| Serving the UI, fonts, scenes, CSP | hub | **moves** (INK-54) | Presentation |
| Supervising a private hub (start, health, stop) | shell already | stays in shell | Local mode only |
| Desktop notifications from SSE events | none | **new in shell** | OS integration; the hub only emits the events |
| Opening a path in an editor, file and folder pickers, deep links | partly UI | **shell** | OS integration; the hub must not call `xdg-open` |
| Hub credentials (device token) | n/a | **new in shell** | Stored in the OS keychain (Keychain, Keystore, libsecret), never in the WebView or in JS |
| Connection profiles (local, remote hub URL, token) | profiles are per hub (ADR 0043) | **new in shell** | A shell may know several hubs; the hub knows only itself |
| Offline queue for answers (tablet) | none | **new in shell, later; not part of the thin-client decision (ADR 0071), see INK-63** | A drafted answer survives a lost connection and is sent with an idempotency key; the hub dedupes (already true for readers: `page_id` + `rev` + sha256) |
| Screen-shaped aggregate endpoints (BFF) | none | **hub, only if measured** | A tablet on a slow link may need fewer round trips; build it only after measurement, as read-only views |

Rejected moves, so they are not proposed again: running projections or the workflow engine in the shell
(two writers); embedding the hub as a library in the shell process (kills crash isolation, cannot work on iOS
where cgo DuckDB and Typst are not shippable, and a mission would die with the window); a "thin hub" that only
stores events and leaves rules to clients (rules must be identical for every client, and handwriting is
untrusted data checked in one place).

### 2. Platforms and topologies

| Platform | Shell | Hub | Notes |
|---|---|---|---|
| Linux desktop | Wails (default) | private local hub over Unix sockets | as in INK-54 |
| macOS desktop | Wails | private local hub, or remote | allowed to spawn helpers; same as Linux |
| Windows | later | the hub has no Windows IPC yet | unchanged (roadmap) |
| iPad (iPadOS) | tablet shell, spike | **remote only** | no helper processes; builds need a macOS host and Xcode; signing and distribution through Apple |
| Android tablet | tablet shell, spike | **remote only** | WebView version varies by device; an e-ink tablet (Boox) is a special case, see Q5 |

Remote hub reachability: the owner's workstation over Tailscale (`tailscale serve` for HTTPS, as security.md
already advises), or the Kubernetes hub behind an ingress. Never the open internet.
(Amended 2026-12-30 by [ADR 0079](../adr/0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md): a Cloudflare
tunnel is allowed for the browser gateway, which has its own sign-in.)

**What a tablet shell is.** The same three parts as desktop: the UI bundle (`desktop/ui`), the shell web server
(INK-54) and a proxy. Only the proxy target differs: not `web.sock` but `https://<hub>/` with
`Authorization: Bearer <device token>`. The token is added in Go, in the proxy; it never reaches JavaScript, so
a compromised page cannot leak it. The UI is unchanged, which is the reason INK-54 chose same-origin proxying.

### 3. What the hub needs for remote shells (new API work, scheduled by this spec)

1. **An authenticated API listener.** A TCP listener (off by default) that requires a bearer token on every
   request and serves the same restricted route set as `web.sock`, never the socket-only routes. Tokens are the
   existing device tokens (24 random bytes, sha256 at rest, revocable by `DeviceRevoked`), with a scope that
   says *client* rather than *reader*. Pairing is `agentink-cli device add --kind client`, shown once.
2. **TLS** from `tailscale serve` or the ingress (declared with `--remote-tls-proxy`) as the main path; the hub can also terminate TLS itself with `--remote-tls-cert` and `--remote-tls-key` (Round 2 Q8, standard library only).
3. **SSE resume.** `GET /v1/events` has no `Last-Event-ID` support today. (ADR 0073, 2026-12-29: SSE stays for the browser UI and every one-way stream, and gains this resume; the WebSocket is only the device command channel.) A tablet's app is suspended and its
   connection dropped by the OS; on resume it must receive what it missed. The hub needs event ids on SSE
   frames and a bounded replay window; otherwise the shell refetches projections on resume (works, but
   costs round trips). Decide in the ADR (Q4).
4. **Browser contracts.** Today the guards assume a same-origin browser (Host and Origin checks). The remote
   listener checks the token, not the origin, and ignores `Origin` from the proxy.
5. **SharedWorker.** `core/sse-worker.js` is only used when `SharedWorker` exists; `realtime.js` already
   falls back to a direct `EventSource`. The tablet WebViews must be tested for that fallback (not assumed).

### 4. Shell options for tablets (decision deferred to a spike)

| Option | For | Against |
|---|---|---|
| Wails 3 mobile (iOS and Android) | Same Go code and frontend as the default desktop shell; no second toolchain | Documented as experimental and outside the stable contract (checked 2026-12-27) |
| Native wrapper in `mobile/` hosting the UI in a WebView | Reuses the foundation that already builds and passes its gates: typed `HubClient`, Apple privacy guards, the BOOX bridge; a native layer can reach Onyx refresh modes | A native HTTP proxy to write in Kotlin and Swift (a third implementation of the proxy); the token must still be kept out of JavaScript |
| Tauri 2 mobile | Mobile targets are part of Tauri 2; the Tauri shell is already in the tree | Rust and Cargo toolchain; the shell then needs its own proxy in Rust or a Go sidecar (impossible on iOS), so the proxy would be written twice |
| Native apps (SwiftUI, Compose) | Best platform feel | Two more UIs, against the owner's intent of one UI |

The `mobile/` workspace (ADR 0059, 0060, imported from the upstream branch as INK-56 and INK-57) is a native
client. [ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md)
keeps it for the client contract and the device bridges (BOOX, privacy) and makes the web UI the tablet UI.

Recommendation: spike Wails mobile first, because the proxy and the web server are Go and are shared with
desktop, compare it with the native wrapper in `mobile/` on the same criteria, and fall back to Tauri only if
both fail them: the UI renders, SSE stays up for 30
minutes with screen on, resume after suspend refreshes state, the token is in the platform keystore, an answer
round-trips to a real hub.

## Constraints

- ADR 0001 and 0002; ADR 0003 provenance; handwriting is data, never an instruction.
- One live writer (ADR 0012). No feature in this spec lets a client write to the event log except by calling
  the hub's API.
- No new dependency without an ADR and an `ACKNOWLEDGMENTS.md` entry (mobile toolchains included).
- Not in this spec: implementing any of it. It ends in ADR 0058 and follow-up specs.

## Out of scope

Windows shell; replacing WebDAV for e-ink readers with the tablet application (a later decision, see Q5);
push notifications through a cloud service (would need a relay and is a privacy decision of its own);
end-to-end encryption of the event log.

## Clarify

One round. The recommended answer is first.

### Q1. Does a tablet ever run its own hub?
- **A. No: tablets are remote-only clients (recommended).** Matches what iPadOS allows, keeps one writer, keeps
  the tablet small.
- B. Yes, an embedded read-only replica for offline use. Large work (replication, conflict rules) for a use the
  owner has not asked for.

### Q2. Which shell do we spike for tablets first?
- **A. Wails 3 mobile (recommended).** One Go codebase for the proxy, the server and the OS bridge; the cost is
  that the framework marks mobile as experimental.
- B. The native wrapper in `mobile/` hosting the UI in a WebView. Reuses the working foundation and the BOOX
  bridge, but needs a native proxy (a third one). Compared with A in the same spike, not chosen up front.
- Tauri 2 mobile is the fallback if both fail. Supported mobile targets, but the shell code path is Rust and
  duplicates the proxy.
- C. Defer tablets; only prepare the hub side now. Cheapest, no risk learned early.

### Q3. How does a remote shell authenticate?
- **A. The existing device tokens with a new `client` kind, bearer on a hub TCP listener, TLS from Tailscale or
  the ingress (recommended).** Reuses sha256 at rest, revocation and `agentink-cli device add`.
- B. mTLS between shell and hub. Strong, but certificate handling on tablets is heavy.
- C. OIDC at the ingress only. Fine for Kubernetes, no answer for a workstation reached over Tailscale.

### Q4. How do clients catch up after the OS suspended them?
- **A. Event ids on SSE and a bounded replay window in the hub (recommended).** Small, makes every client
  correct after any network gap, and the Kubernetes web deployment gains it too.
- B. The shell refetches all projections on resume. No hub change, more traffic and visible flicker.

### Q5. Is the Android tablet a Boox e-ink reader that today uses WebDAV? (partly answered: the owner's imported specs target BOOX and iPad, tablets of 7 inches and more only)
- **A. Treat e-ink readers as a separate client class: WebDAV stays as it is, the tablet application comes
  first for colour Android tablets and iPad (recommended).** E-ink needs the "Leśny zielnik" e-ink rules
  (DESIGN.md) and a different input model (handwriting).
- B. One application for both, e-ink included, from the start. Bigger spike, more UI rules to prove.

### Answers (owner, in chat, 2026-12-28)

Q1 **changed**: a tablet is a remote client **or** runs a local core inside the app (INK-66, ADR 0065) for its own offline profile; it never runs a hub daemon. **Superseded 2026-12-29 (ADR 0071):** a tablet is only a thin remote client of `agentinkd` with the whole web UI functionality (Wails page, or native Kotlin UI); no local core, no DuckDB, at most a minimal SQLite store. Q2 A (Wails 3 mobile first), Q3 A (device tokens, kind `client`, bearer, TLS), Q4 A (SSE event ids and a replay window), Q5 A (e-ink readers are a separate client class, WebDAV stays).

### Round 2 (implementation of the remote listener, 2026-12-28)

Questions that came up while building plan item 1 (INK-59, [ADR 0068](../adr/0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md)).
The recommended answer is first and is what the code does until the owner answers.

#### Q6. May the remote listener start with no client token yet? *(owner: A, 2026-12-28)*
- **A. Not off loopback (recommended, implemented).** A non-loopback bind needs TLS and at least one active `client` token, or the hub
  refuses to start; loopback is exempt (it is how `tailscale serve` is used). Authentication itself is never optional.
- B. Always start and answer `401` until a token exists. Easier first start, but a listener nobody can use is easy to leave open.

#### Q7. What may a `client` token do? *(owner: A, 2026-12-28)*
- **A. The whole restricted route set of `web.sock`, minus mission launch and control and the host-file routes, which are `403`
  remotely (recommended, implemented).** Read, answer, spec flow and inbox work from a tablet; starting agents stays on the hub's machine.
- B. Also launch and control missions from a tablet (the launch guard would accept an authenticated remote client).
- C. Per-token scopes (read-only, per project). More code and a scope model to design first.

#### Q8. Who terminates TLS? *(owner: A, 2026-12-28)*
- **A. Either: an ingress or `tailscale serve` (declared with `--remote-tls-proxy`) or the hub itself with `--remote-tls-cert` and
  `--remote-tls-key` (recommended, implemented; standard library only).** The spec said the hub does not terminate TLS; this keeps that
  as the main path and adds a small fallback.
- B. Only a declared proxy; no certificate handling in the hub.

#### Q9. Do client tokens expire? *(owner: A, 2026-12-28)*
- **A. No, revoke only, as for readers (recommended, implemented).**
- B. A maximum age (for example 90 days) with renewal by `agentink-cli device add`.

#### Q10. Is a client token bound to a user and profile (ADR 0064)? *(owner: A, 2026-12-28)*
- **A. Not yet (recommended).** The hub serves one default scope today; the binding is added with the per-profile registry (INK-66),
  and the token record gains the scope then (events are additive).
- B. Add `user` and `profile` to `DeviceAdded` now and reject a token for another scope.

## Plan

Phase 0 is design (this spec, ADR 0058 and 0061, the architecture note). Follow-up specs, each opened after the owner's
answers, each small enough to build alone:

1. **INK-59 Remote connection** (hub): authenticated TCP listener, `client` device kind, route set, TLS notes,
   tests for 401 without token, 404 for socket-only routes, revocation. *Gate:* `go test`, `just gate`.
2. **INK-60 SSE resume** (hub): ids on frames, replay window, `Last-Event-ID`, a UI test that survives a
   dropped stream. *Gate:* `just race`.
3. **INK-61 Connections in the shell**: connection profiles, keychain storage, a proxy that targets either
   `web.sock` or a remote URL, a "which hub" indicator in the UI. Works on desktop first (remote workstation).
   *Gate:* desktop run against a remote hub over Tailscale.
4. **INK-62 Tablet spike**: Wails mobile and the native wrapper in `mobile/` on one iPad and one Android tablet,
   with the exit criteria in section 4, plus the WebView privacy test and the allow-listed BOOX bridge.
   *Gate (devices):* started by the owner on real devices, never green from a simulator alone.
5. **INK-63 Offline answers** (only after INK-62): outbox in the shell, idempotency keys end to end.

Order: INK-54, then INK-59 and INK-60 in parallel, then INK-61, INK-62, INK-63.

### Implementation plan of item 1 (remote connection), built under INK-55

Order of slices, each test first, each its own commit; `just gate` before every commit, `just race` for the listener and the hook.

1. **Device kind** (`internal/ink/domain`, `adddevice`, `api`, `agentink-cli device add --kind`): `reader` default, `client` needs no
   project; `Authenticate` (WebDAV) rejects clients; `AuthenticateBearer` rejects readers; `OnRevoked` hook.
2. **Bearer middleware** (`internal/platform/httpapi`): `401` for missing, unknown, revoked and reader tokens; request context cancelled on
   revocation; remote mark; the launch guard refuses remote-marked requests; no token in logs.
3. **Config and listener** (`internal/platform/config`, `cmd/agentinkd`, `app.RemoteHandler`): flags and env, `Validate` rules, TLS
   listener from certificate and key, the start-time check for a client token, lifecycle unit.
4. **Docs and tests of the whole**: a hub test that the socket-only routes are `404` and a revoked token stops a stream; security row 34.

Not in this plan (next task): `/v1/session`; SSE `Last-Event-ID` (INK-60); the shell's connection profiles (INK-61).

## Gate rows

| Row | Proof | Place |
|---|---|---|
| The map is accepted | the owner's answers in Clarify | owner |
| Remote API is narrow | test: the socket-only routes are 404 on the remote listener | local |
| Token never reaches JS | test: proxy strips and adds `Authorization`; the UI cannot read it | local |
| Resume works | test: kill the stream, reconnect with `Last-Event-ID`, no missed event | local |
| Tablet runs the UI | exit criteria of section 4 on real devices | devices |

## Log

- 2026-12-27 — opened at the analyst step with ADR 0058 (docs only, no code). Assumptions: "Mac tablet" is an
  iPad; "Android tablet" is a colour tablet first (Q5 asks about e-ink readers). Facts checked: Wails v3
  documents iOS and Android as experimental; Tauri 2 documents iOS (macOS host only) and Android targets; the
  hub's `GET /v1/events` has no `Last-Event-ID` handling in the current tree.
- 2026-12-28 — the owner answered Q1–Q5 in chat; Q1 differs from the recommendation because INK-66 adds an offline local core (see ADR 0065).
- 2026-12-28 — INK-68 / ADR 0067: the owner chose a WebSocket session channel between client core and hub. Q4 (catch-up after suspend) is answered over that channel with a resume cursor in `hello`; SSE `Last-Event-ID` stays for the browser path. Q3 (device tokens) applies to the upgrade.
- 2026-12-28 — implementation of plan item 1 started on branch `feat/ink-55-device-tokens` (worktree `agentink-ink55`). Design: ADR 0068 and `docs/architecture/remote-access.md`. Clarify round 2 (Q6 to Q10) records the security choices made with the recommended defaults; none is answered by the owner yet.
- 2026-12-28 — built plan item 1 (slices 1 to 4): device kinds and the revocation hook (`internal/ink/domain`, `agentink-cli device add --kind client`); `httpapi.Bearer`, `RefuseRemote`, `ListenRemote`; `config` remote settings; `App.RemoteHandler`, `ActiveClientTokens`, `OnDeviceRevoked`; `agentinkd --remote-listen`. Security row 34. Not built: `/v1/session` (INK-68 next), SSE ids (INK-60), shell connection profiles (INK-61). The remote listener is not yet started by the desktop shell or any installer. Q6 to Q10 are answered by the code as the recommended answers and wait for the owner.
- 2026-12-28 — the owner answered Round 2 in chat: Q6 to Q10 all A, as implemented (refuse off loopback without TLS and a client token; remote `client` tokens get `403` on mission launch/control and host files; TLS by declared proxy or the hub's own certificate; no token expiry; no user/profile in the token until INK-66's registry). Item 2 above updated to match Q8.
- 2026-12-28 — Q10 (a client token bound to user and profile, answered "later, after the profile registry") is scheduled as slice H6 of [INK-69](INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md), rollout step (d).
