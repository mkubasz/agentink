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
[ADR 0067](../adr/0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md).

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
| F10 | **Claude Code's source is not public.** `anthropics/claude-code` holds plugins, examples and a changelog, no CLI source. The changelog shows a `claude remote-control` mode: a terminal session served to the Claude mobile apps, prompts that reach "your other devices", sessions that survive or fail after the computer sleeps, replies streamed as written. That is evidence of the behaviour, not of the design. | `claude-code/CHANGELOG.md` |
| F11 | **Codex is one authoritative runtime with typed JSON-RPC over three transports.** `codex-app-server` speaks stdio, WebSocket and a Unix socket; the CLI, TUI and exec share one in-process client. A non-loopback WebSocket listener **refuses to start without auth** (`--ws-auth capability-token` or `signed-bearer-token`, token stored as a SHA-256). A "remote control" module makes the host enrol itself and dial out to a service, with pairing, a list of paired clients and revoke. After `thread/resume` the server replays the unfinished items of the turn (best effort, latest 20,000 characters of command output); pending approvals are replayed to a reconnecting client. | `codex-rs/app-server*`, `app-server-transport`, `websocket-auth`, `README.md` of app-server |
| F12 | **Orca is one runtime, many views.** `OrcaRuntimeService` owns projects, terminals and agents; it runs inside Electron or as the headless `orcad`. The desktop, the web client and the CLI call it over WebSocket, and the web client is the same UI with `window.api` reimplemented over the runtime connection, as our shell proxies `/v1`. The recommended remote path is a private network (Tailscale or LAN); a relay with end-to-end encryption (`mobile-relay-e2ee`) pairs a phone with a host through outbound sockets. | `orca/docs/ARCHITECTURE.md`, `remote-servers.mdx`, `src/main/runtime/mobile-cloud-relay` |
| F13 | **Neither product uses a distributed actor framework.** Both keep one authoritative process per machine, address work by id (thread, session), order commands through that process, and give each client a replay of what it missed. This is the actor idea without the framework. | F11, F12 |
| F14 | **Other Go frameworks (documentation only, nothing built).** GoAkt: actors with protobuf messages, cluster mode, TLS between nodes with a shared CA, pub/sub topics, supervision; whether it has virtual actors was not confirmed. Hollywood: a fast in-process engine for game servers, with an event stream and supervision; remoting and cluster were not confirmed. | Context7 docs of both |
| F16 | **No WebSocket exists in our repository yet.** `go.mod` has no WebSocket library and the hub has no upgrade handler; the UI uses `EventSource` through a SharedWorker (`sse-worker.js`, `realtime.js`). The candidate library `github.com/coder/websocket` offers `Accept` with `OriginPatterns` and subprotocols, `Dial` with a custom `HTTPClient`, `SetReadLimit` (default 32768 bytes), `Ping`; its licence is not checked yet. | `go.mod`, grep of `internal`, `cmd`, `desktop`; Context7 docs of the library |
| F15 | **The need is several devices on one profile at once** (owner, 2026-12-28). With one home per profile, always its hub (ADR 0065, superseded by ADR 0071) this means several clients attached to one authoritative activation, not several writers. Two devices editing offline and merging later is a different, harder problem (merge of two event logs) and is not covered here. | owner message; ADR 0065 |

## Options

| Option | What it is | Fit |
|---|---|---|
| A. HTTP/JSON + SSE (today) | Per-device tokens, TLS, SSE event ids and a replay window (INK-55 Q3, Q4) | Fits the web UI and ADR 0008; no new dependency; one-way stream makes ordered commands and acknowledgements awkward for several devices |
| E. WebSocket session channel + HTTP for REST (chosen) | `/v1/session`, subprotocol `agentink.v1`, hello with resume cursor, commands with expected version, events with ids; token on upgrade, Origin check, TLS off loopback | What Codex and Orca do for live traffic; fits activations (D); one new dependency; the UI keeps SSE through the shell at first |
| B. gRPC streams, typed protobuf | One bidirectional stream between client core and hub, no actor framework | Better typing and resume, but a second description language, 234 routes to translate and gRPC-web for the UI; benefit small while the shell proxies HTTP anyway |
| D. Own minimal activations (recommended) | Per-profile and per-mission activation in the hub: one mailbox, ordered commands with an expected version, fan-out to N devices with per-device replay from `events.jsonl` | Fits the single writer, the decider and the event log; no dependency; same shape as Codex and Orca; swappable for a framework later |
| C. Proto.Actor cluster, virtual actors | Profiles, missions and sessions as grains; clients join as cluster clients | Strong server-side idea, weak fit: shared secret gives full authority (F3), state is pinned (F6), no Kotlin cluster (F1), conflicts with ADR 0065 (F7) |

## What

1. Record the decision of ADR 0067: **E (WebSocket session channel) with D (own activations)**, REST stays HTTP, with revisit triggers for B and C.
2. Build the useful part ourselves, small: identity-addressed **activations** with one mailbox per profile and per mission on the
   per-profile runtime registry (ADR 0064); commands carry an expected version and go through the pure `decide` function;
   events fan out to every attached device with a per-device cursor, and a reconnecting device replays from `events.jsonl`
   (ids as cursors). The code sits behind a port so that GoAkt, Hollywood or Proto.Actor can replace it if the triggers fire.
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
- **A (recommended, chosen by the owner 2026-12-28):** a reliable remote mode with the same profile live on several devices at once (PC and tablet): reconnect, replay, ordered commands.
- B: a typed wire contract between client and hub (B).
- C: several hub nodes with automatic placement (C); only with a multi-node plan, which is not on the roadmap.

### Q2. Revisit triggers for C?
- **A (recommended):** revisit when a second hub node for the same instance is wanted, or when per-profile concurrency on one hub is a measured bottleneck.
- B: revisit at a fixed date.
- C: never.

### Q3. Do we want a time-boxed spike of Proto.Actor in the hub only (no client changes)?
- **A (recommended):** no; the single writer and per-profile registry cover our need.
- B: yes, 2 days: one profile as a grain on `automanaged` with two local nodes, to measure the cost.

### Q4. Where do the session channel's events live? (security-relevant: what replays to a device) *(owner: A, 2026-12-28)*
- **A (recommended, followed):** a log of its own per profile, `<data>/users/<user>/profiles/<profile>/session/events.jsonl`, written with the `eventlog` package (same envelope, ULID ids). Nothing new enters the project logs, the bus replay or `event.schema.json`.
- B: the project logs. Then every channel event type needs an entry in `event.schema.json` and replays into the bus at start.
- C: bridge the domain events (missions, inbox) to the channel now. That needs a per-event authorisation rule (what a `client` device may see) and is the next work item.

### Q5. Which command is wired first? (the spec named none) *(owner, 2026-12-28: a real domain command, answering an inbox question)*
- **Followed (owner):** `inbox.answer` with payload `{"question_id", "question_rev", "words"}` (the data of `POST /v1/questions/{id}/answer`). The pure decider checks the shape and makes the event `answer_recorded` (`question_id`, `question_rev`, `seq`; **not the words**, which stay in the project's own log and the inbox, so a replay to a device never carries the answer text). After the decider accepts, and after the expected-version check, an activation *effect* calls the inbox's own `confirmanswer` slice through a port (`session.Answerer`, adapter in `internal/app`); the slice's refusals (unknown, already answered, stale revision, critical question that needs a stamp) become a `rejected` ack and append nothing. The answer text travels as data only (brief section 7).
- **Permissions (ADR 0068 Q7):** only `inbox.answer` exists over the channel; every other name (mission launch or control, host files, anything unknown) is `rejected` with `command_not_allowed` and never reaches a slice. A critical question needs the owner's stamp: the payload may carry `"stamp": true` (owner decision, 2026-12-28), which becomes exactly the field the REST panel sends (`{kind: stamp, value: true}`) and nothing else; absent or false stays absent, the token is never a stamp, a non-boolean is `bad_payload`, and a critical question without it is refused with `stamp_required`. A stamp on a question that needs none is harmless.
- `note.add` is removed: nothing needs it any more; the tests use `inbox.answer` with a fake answerer, and `internal/app` tests use the real slice.

### Q6. On which route sets is `/v1/session` served? *(owner: A, 2026-12-28)*
- **A (recommended, followed):** the remote listener (bearer required) and `web.sock` (private Unix socket, mode 0600, the shell's own channel). Never on the loopback TCP `web` listener, which has no per-device token.
- B: remote listener only.

### Q7. How is an oversize frame answered? *(owner: A, 2026-12-28)*
- **A (recommended, followed):** the application limit is 64 KiB: a larger frame gets `bye too_large`. The library limit is 256 KiB; a frame beyond it cannot be read, so the library closes with WebSocket status 1009 (reason `too_large`) and no `bye` frame.
- B: only the library limit and close 1009 for all sizes (no `bye`).

### Q8. A command whose connection ends before the ack: what does the client do? *(answered A by the owner, 2026-12-28; the hub side is built)*
- **A (recommended):** `Send` returns `ErrDisconnected` and never resends by itself; the caller resends with the same command `id` after the reconnect (or refetches and looks). This needs the hub to treat a repeated command `id` as the same command and answer with its first ack (see Q9).
- B: the client queues the command and resends it after the reconnect on its own (at-least-once). Only safe once the hub deduplicates by `id`; a second `inbox.answer` would otherwise be a surprise.
- C: fail and never resend (the owner presses the button again).

### Q9. Does the hub deduplicate commands by `id` and send `head` in `welcome`? *(answered A by the owner, 2026-12-28; built)*
- **A (recommended):** yes to both. The activation remembers the acks of recent command ids per device (bounded) and returns the first ack for a repeat; `welcome` carries `head` (the schema already allows it), so after `none` or `refetch` the client can start its cursor at the head instead of an empty one and a later reconnect replays what it missed. Today the hub sends no `head`, so the client clears its cursor on `none`/`refetch` and refetches again on the next reconnect.
- B: only `head`. Commands stay at-most-once from the client's point of view (Q8 A or C).
- C: neither; the client refetches whenever it has no cursor.

### Q10. Does a protocol error stop the client for good? *(answered A by the owner, 2026-12-28; already built in the client)*
- **A (recommended, built):** yes: `bye protocol_error` / `too_large`, a wrong subprotocol, or an unreadable frame end the client in `closed` with `Err()` set; a loop against a hub that cannot parse us helps nobody.
- B: reconnect with the maximum backoff and keep trying (a hub upgrade may fix it).

### Q11. Czy okno deduplikacji komend ma przetrwać restart huba? *(odpowiedź właściciela: A, 2026-12-28)*
Okno (1024 ostatnie przyjęte komendy na profil) jest w pamięci procesu. Po restarcie ponowione `id` komendy nie zwraca pierwszego potwierdzenia, tylko trafia w odmowę slice'a skrzynki (`already_answered`), a klient widzi `rejected` zamiast `accepted`.
- **A (zalecane):** zostawić w pamięci i opisać w protokole; klient po `rejected already_answered` na ponowionej komendzie robi `refetch` i widzi odpowiedź.
- B: zapisywać `command_id` (i urządzenie) w danych zdarzenia kanału i odbudowywać okno z dziennika przy otwarciu; wymaga wyjątku, by to pole nie trafiało do innych urządzeń.

### Answers (owner, in chat, 2026-12-28)

Q1: several devices on one profile at once (A). Q2 A: revisit the cluster when a second hub node for one instance is wanted or when per-profile concurrency on one hub is a measured bottleneck. Q3 A: no Proto.Actor spike in the hub; the own activation layer and the WebSocket channel are enough for now.

Q4 to Q7 (2026-12-28, agent, endpoint work): the recommended option was followed in each case and awaits the owner's confirmation.

## Plan

1. Write ADR 0067 and the architecture note `client-server-transport.md`; add the two diagrams to the canvas.
2. INK-55 carries the real work for Option A (tokens, TLS, SSE ids and replay).
3. In the INK-66 plan step for the per-profile runtime registry, state the activation and mailbox rule from What 2.
4. Write the session protocol: message envelope, `hello` and resume cursor, `command` with expected version, `event`, `ack`, `ping`, close codes, error model; add `contracts/session.schema.json` with valid and invalid examples (ADR 0008).
5. Hub endpoint `/v1/session` on `web.sock` and the remote listener; token on upgrade, Origin check, TLS off loopback, size limit, heartbeat, bounded queue; tests with `httptest`.
6. Client core: a channel client with reconnect, backoff and resume; the shell feeds the UI over the existing SSE path. **Client built (2026-12-28), package `desktop/shell/sessionclient`; the wiring into the shell's SSE path is not done (a follow-up, with the first UI consumer).**
7. Design the activation layer (port, mailbox, expected version, fan-out, replay) in its own plan step; test with two simulated devices and a reconnect.
8. Q3 is answered A (no spike), so this spec closes as a decision record once steps 4 to 7 are specified as their own work items.

## Gate rows

| Row | Check |
|---|---|
| G1 | Findings cite the clones or the probe; F9 stays marked as not checked |
| G2 | The footprint probe is reproducible from the Log (module, commands, numbers) |
| G3 | ADR 0067 states the decision, the alternatives and the revisit triggers |
| G4 | The three diagrams exist as `.mmd` and `.excalidraw` and are merged into `docs/summary/Agentink-Diagrams.excalidraw` |
| G6 | The channel refuses an upgrade without a token off loopback, with a wrong Origin, and closes when the device is revoked; no token appears in a URL or a log |
| G5 | A test with two simulated devices on one profile shows ordered commands, a conflict on a stale expected version, and replay after reconnect |

## Log

- 2026-12-28 — opened with ADR 0067 (docs only). The two Proto.Actor repositories were cloned shallowly beside the
  repository (`../protoactor-go`, `../protoactor-kotlin`, read only). Probe: a scratch module importing
  `cluster`, `cluster/identitylookup/disthash` and `remote` with a `replace` to the clone; `go list -deps` gave 283 packages, none
  from Consul, etcd, Kubernetes, Couchbase or ZooKeeper; `GOOS=linux GOARCH=arm64`, `GOOS=android GOARCH=arm64` built with `CGO_ENABLED=0`
  (linux/arm64 about 19.9 MB, empty program); `GOOS=ios` needs cgo. No code of the clones was copied or run.
- 2026-12-28 — the owner added: a profile may run in parallel on a PC and a tablet, so an actor model (as in games) is wanted; an own
  implementation or another framework are both acceptable. Cloned read-only beside the repository: `../codex` (openai/codex, Apache-2.0),
  `../orca` (stablyai/orca, MIT), `../claude-code` (anthropics/claude-code, no licence, no CLI source: read for its changelog only,
  nothing copied). Findings F10 to F15 added; Option D (own minimal activations) is the recommendation.
- 2026-12-28 — the owner decided to use WebSocket from the start ("od razu użyj WebSocket"). ADR 0067 was renamed to "A WebSocket session channel between client and hub, and no Proto.Actor cluster now"; Option E added; REST stays HTTP; the UI keeps SSE through the shell at first. INK-55 Q4 (resume) is now answered over the channel as well.
- 2026-12-28 — the owner answered Q2 and Q3 in chat as recommended (revisit triggers as in ADR 0067; no Proto.Actor spike). All three Clarify questions are answered.
- 2026-12-28 — implementation started on branch `feat/ink-68-session-channel` (worktree `agentink-ink68`). Plan step 4 done: `contracts/session/v1/message.schema.json` with 8 valid and 6 invalid examples (`378da77`, `e0b16c6`). Plan step 7 core done: `internal/platform/activation` (mailbox, expected version, fan-out, replay, slow-consumer drop) with tests under `-race`. Still open: hub endpoint `/v1/session` (needs INK-55 device tokens), client channel, wiring the decider and the event log to the activation.
- 2026-12-28 — endpoint work started on branch `feat/ink-68-session-endpoint` (worktree `agentink-ink68-endpoint`). Plan: new package
  `internal/platform/session` holds the hub side of the channel: `Hub` (registry of one activation per scope through
  `tenancy.Registry`, an `eventlog`-backed `activation.Log` with a replay window, the pure `note.add` decider, the WebSocket
  handler, shutdown), mounted by `App` on `RemoteHandler` (behind `Bearer` and `tenancy.Middleware`) and on `ShellHandler`, and run as
  a managed `lifecycleUnit` in `cmd/agentinkd`. Dependency `github.com/coder/websocket` v1.8.14 (ISC licence, already named in ADR 0067).
  Clarify Q4 to Q7 recorded. `httpapi`'s response wrapper gains `Hijack` so an upgrade can pass through `LogAccess` and `RecoverPanic`.
- 2026-12-28 — hub endpoint done (plan steps 5 and 7 on the hub side; gate rows G5 and G6 hub side). Commits on `feat/ink-68-session-endpoint`:
  `fix(tenancy)` (a data race in `Registry.Acquire` found by the first `-race` run of the channel: a caller that gave up read the opener's
  error), `feat(httpapi)` (the response wrappers now pass `Hijack`; `IsLocalSocket`), `feat(session)` (the package), and the wiring in
  `App` (`RemoteHandler` and `ShellHandler` serve `GET /v1/session`, `App.SessionHub`, hub closed in `App.Close`) and `cmd/agentinkd`
  (`sessionHubUnit`, a managed lifecycle unit). Tests: two devices on one profile (ordered commands, conflict on a stale version, replay
  after reconnect, refetch for a cursor outside the window or unknown), upgrade refused without a token, with a wrong, revoked or reader
  token, with the token only in the URL, and with an unlisted Origin; an open socket gets `bye revoked` when its device is revoked
  (also through the real device registry in `internal/app`); `bye too_large`, close 1009, `bye slow_consumer`, `bye shutdown`,
  heartbeat; the token never appears in the log. Not done: the client core (plan step 6), a bridge from domain events (missions,
  inbox) to the channel (Clarify Q4 C), an idle sweeper for activations (`Registry.CloseIdle` is not called yet), a per-user token
  (ADR 0064 says later), and mounting on the loopback `web` listener (refused on purpose, Clarify Q6).
- 2026-12-28 — the owner answered Clarify Q4 to Q7 in chat: Q4, Q6, Q7 as recommended; **Q5 differs**: the first wired command is a real domain command, not `note.add` (the owner's example was answering an inbox question). That needs a rule for what a `client` token may do over the channel (ADR 0068 Q7: no mission launch or control, no host files) and a decision on the command itself; 
- 2026-12-28 — Q5 built: `inbox.answer` replaces `note.add`. New `activation.WithEffect` (side effect after the decider accepts and before the append; a refusal appends nothing); `session.Answerer` port and `Refusal`; `confirmanswer` reached from `internal/app` (`channelAnswerer`, actor `channel:<device>`); `Module.Confirm()`. Tests: two devices, one answers, the other gets `answer_recorded` and the replay after a reconnect holds it; a stale version is a conflict that never calls the slice; unknown or already answered question is `rejected` with the slice's code and the version stays; `mission.launch`, `host.read_file` and other names are `command_not_allowed` and never reach the slice; the event never contains the words; in `internal/app` the real slice confirms the question.
- 2026-12-28 — `inbox.answer` gained the optional boolean `stamp` (owner: yes). Tests: critical with `stamp:true` accepted, without or with `false` rejected `stamp_required`, non-critical with `true` harmless, a string or number `bad_payload`, and the slice receives the stamp only when the command said true. Example `command-inbox-answer-stamp.json` added.
- 2026-12-28 — first domain bridge (owner: option B). Whenever an inbox question is confirmed by any source other than the channel (browser panel, `agentink-cli answer`, e-ink reader, batch), the hub announces `answer_recorded` `{question_id, question_rev, seq}` on the profile's channel log, so a connected tablet gets it live and a reconnecting one by replay. Built as `bus.React` on `AnswerConfirmed` (never replayed at start, so a restart cannot re-emit old confirmations; no cursor is needed) feeding a bounded queue (256) and one worker that `App.Close` drains before it closes the hub; off for a zero-value `config.Config{}`, on by default from the environment (`AGENTINK_SESSION_BRIDGE=off` disables it). New `activation.Emit` appends hub-made events in order with the commands. No double event: an answer made through the channel reaches the slice with the actor `channel:<device>`, and the bridge skips those (the command already made its event). The event never holds the words: a `client` token sees question ids and revisions only. Delivery is at most once: a confirmation that finds the hub already closed, or a full queue, is logged and dropped, and a device refetches its inbox on reconnect. Only this one event type is bridged (mission and other events remain Clarify Q4 C, not built). Tests in `internal/app`: a REST answer reaches a connected device, an answer through the channel makes exactly one event, off by default, and a restart on the same data holds one event not two.
- 2026-12-28 — the at-most-once bridge and the single-profile hub are the two limits the owner named. [INK-69](INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md) replaces the bridge by a durable cursor in the profile activation (ADR 0069), widens the feed to an allow-list (`QuestionAsked`, `AnswerConfirmed`; Clarify Q4 C and the "first domain bridge" above), and takes over the idle sweeper, the per-user token and the per-profile channel (ADR 0070). The bridge text above describes what is built at this commit.
- 2026-12-28 — plan step 6, the client core, built on branch `feat/ink-68-client-channel` (worktree `agentink-client`), package `desktop/shell/sessionclient` (the shell core of ADR 0061/0062, beside `hubclient`; it needs no platform code and imports nothing from the hub in non-test code). It dials with the token only in `Authorization: Bearer` (the config refuses a URL with a query or user info and plain `ws` off loopback), sends `hello` first with the profile and the stored cursor, applies the welcome (`none` and `refetch` clear the cursor and call `Refetch`, `from_cursor` resumes), exposes `Send` (ack `accepted`/`rejected`/`conflict`, `expected_version`, command timeout, bounded queue, `ErrDisconnected` if the connection ends first), `Subscribe` (ordered, bounded, a laggard gets `ErrLagged`), a file cursor store written atomically, heartbeat pings and pongs, a dead-peer drop after three silent intervals, backoff with equal jitter and a cap that restarts after a welcome, `bye revoked`/`unauthorized` or a 401 on the upgrade as the final state `revoked` (no retry), `slow_consumer`/`shutdown` and network loss as reconnect, a state machine (`idle`, `connecting`, `ready`, `backoff`, `revoked`, `closed`) with `OnState`, and a `Close` that is idempotent. Tests run against the real hub session handler through `httptest` plus a scripted double for silence, bye codes and a non-reading peer; the gate row G5/G6 client side is covered. Open: Q8 to Q10 above; the shell does not use the client yet (the web UI keeps SSE, ADR 0067).
- 2026-12-28 — client Clarify Q8 to Q10 answered A by the owner (recommended). Built on `feat/ink-69-followups`: (Q9) the activation remembers the ack of every accepted command by `(device, id)` in a bounded in-process ring (1024 entries per profile activation, oldest forgotten first, `WithDedupWindow`); a resend inside the window returns the first ack (same status and version) and runs no `decide`, no effect and no append. Rejections and conflicts are not remembered (they changed nothing, so a rerun is harmless and may now succeed); an id reused for another command name is rejected `command_id_reused`; a command without a device or id is never deduplicated. The memory is not persisted: after a hub restart the window is empty and a resend falls back on the slice's own refusal of a second answer (`already_answered`). `welcome` now carries `head`, the id of the newest event of the channel log at the moment the device attached (omitted for an empty log), read on the mailbox goroutine so no event falls between the head and the live stream; the client already adopts it after `none`/`refetch`. `contracts/examples/session/v1/message/` gained `welcome-empty-log.json` and the invalid `welcome-bad-head.json` and `welcome-extra-field.json`. The client tests (`desktop/shell/sessionclient`) pass against the changed hub.
- 2026-12-28 — the owner answered Clarify Q11: A (command-id deduplication stays in memory; after a hub restart a resent id is stopped by the inbox's own `already_answered` refusal; the id never enters the channel log).
- 2026-12-29 — the owner asked to use WebSocket wherever possible, then decided after a comparison by function: **WebSocket only where needed**, SSE for every one-way stream. [ADR 0073](../adr/0073-sse-for-one-way-streams-and-websocket-only-for-the-device-command-channel.md): `/v1/session` stays the only WebSocket; `/v1/events`, `/v1/missions/{id}/activity/stream` and the steward chat stay SSE; SSE gains `Last-Event-ID` resume (INK-60). No built code changes.
