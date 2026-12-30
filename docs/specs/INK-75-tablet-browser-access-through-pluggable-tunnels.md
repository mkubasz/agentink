---
id: INK-75
title: Tablet browser access through pluggable tunnels
step: qa
status: blocked
mode: subagents
level: high
branch: main
repo: agentink
vault: Tickets/INK-75-tablet-browser-access-through-pluggable-tunnels
created: 2026-12-30
updated: 2026-12-30
tags: [spec/INK-75, step/qa, branch/main, status/blocked, area/remote]
---
<!-- spec-card -->

# INK-75 — Tablet browser access through pluggable tunnels

## Summary
The owner leaves the desk with a tablet and wants to go on with the same hub. The panel listens on loopback only, and the
hub's remote listener ([ADR 0068](../adr/0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md)) serves an API that
wants a bearer header, which a browser cannot send by itself. `agentink-web --tunnel <id>` closes the gap: a gateway on loopback with a sign-in page, and a tunnel program that publishes it.
The owner defines the tunnels in files; ready ones for Tailscale and Cloudflare can be copied. Decision: [ADR 0079](../adr/0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md). Architecture:
[`remote-access.md`](../architecture/remote-access.md).

## What
1. `agentink-web --tunnel <id>` serves the gateway on `--tunnel-listen` (default `127.0.0.1:8091`), starts the program that the
   owner's definition `<id>` names in the foreground and prints the public URL, which works once that program is connected. The local
   panel on `:8090` is unchanged and never published.
2. Without a session every page leads to `/login` and every API call gets `401`. The login takes a client token
   (`agentink-cli device add tablet --kind client`), checks it with the hub and sets an `HttpOnly` cookie with a random session id.
   When a session ends, its open requests end too, and the panel shows a way back to `/login` that other messages do not replace.
   Signing out is on the `/login` page.
3. The gateway talks only to the hub's remote listener (`--tunnel-hub`, default `http://127.0.0.1:11976`) and adds the token there,
   so what ADR 0068 refuses to a remote client stays refused (point 7), and a revoked token ends the session.
4. A tunnel is a file the owner creates, `<data>/instance/tunnels/<id>.json`: the program, its arguments with `{target}`, `{port}` and
   `{host}`, the public host name (written down, or read from the program's JSON output), the header that the vendor's own check of
   the visitor adds, and an optional note. The code names no vendor. A missing or wrong definition ends the start with an error that
   names the file and the reason. Not every tunnel fits: the host name has to be known before the start, the program has to take the
   gateway's address or port as an argument, and something has to check the visitor first (D7).
5. Two ready definitions to copy: `tailscale` (`tailscale serve`, only for a person's device in the tailnet) and `cloudflare` (a named
   tunnel, an empty configuration file, no self-update, only requests that passed Cloudflare Access). Cloudflare's quick tunnels do
   not fit: Cloudflare documents that they do not carry server-sent events, and the panel lives on them.
6. The tunnel's program stops with `agentink-web`, after the open connections are closed; when it exits by itself, `agentink-web`
   ends with an error.
7. **What the tablet can do is narrower than INK-55 Q7 A said** ("read, answer, spec flow and inbox work"). It reads the inbox,
   missions, plans, specs and their checks, gets live events, and asks, answers, confirms or withdraws questions. Every other
   write is `403` there today, moving a spec included.
8. After a hub or tunnel restart the panel becomes live again by itself.

## Out of scope
- Anything the remote listener refuses today: starting or steering missions; a mission's activity and changes; pictures attached to
  questions; host files; moving or creating specs; new plans; the village and the world; the steward chat; retrying a delivery.
  Opening any of these is a decision of its own.
- The panel's texts that say "start agentinkd with --enable-agent-launch": on a tablet they are wrong and stay (D8).
- Installing or signing in to a tunnel program; Cloudflare tunnels managed from the dashboard; checking the signature of the
  Access token (D7); native tablet apps (INK-55, INK-58).
- A form in the panel for tunnel definitions (D10), checks before the start other than the program's own, and starting a tunnel by itself.

## Clarify
Inbox round `tablet-access-r1`, 2026-12-30: **A**, the web panel in the tablet's browser over Tailscale, sign-in with a token,
no agent launching; the owner added Cloudflare as well, as a plugin system, and gave the go-ahead.

Inbox round `ink75-architect-r1`, 2026-12-30, all as recommended: **Q1 A** the gateway refuses what did not pass Cloudflare Access
(D7) · **Q2 A** the hub tells a remote client that launching is off (D8) · **Q3 A** an answer records the device's name (D9) ·
**Q4 A** the plan stands, one implementer and a fresh reviewer.

Owner, 2026-12-30, after the answers: the user creates the tunnels, Tailscale and Cloudflare included; the code has one generic layer
and no fixed choice. This replaces D5 and D6 and restates D7.

Inbox round `ink75-architect-r2`, 2026-12-30: **Q5 A** a definition is a file the owner copies and edits (D10) · **Q6 A** a tunnel that
does not check the visitor before the sign-in page does not start (D7).

## Decisions
D1 to D4 are the architect's proposals, accepted with the plan (Clarify Q4 A, 2026-12-30). D5 and D7 to D10 are the owner's answers;
D6 is the architect's proposal that follows from D5.

- **D1 — Where is the browser let in?** → **A, a separate gateway in front of the remote listener** — architect's proposal, 2026-12-30
  - for: the remote listener already refuses launches and host files · against: one more process, and the hub needs `--remote-listen`
  - lost: B, publish the local panel — it counts as local and may start agents; C, the hub serves the UI — undoes ADR 0057
- **D2 — What does the browser hold?** → **A, a random session id; the token stays in the gateway's memory** — architect's proposal, 2026-12-30
  - for: no lasting credential in the browser or on disk · against: a gateway restart signs everybody out
  - lost: B, the token in the cookie, and C, sessions on disk — a token at rest, which ADR 0068 avoids
- **D3 — What happens when a session or the hub's connection ends?** → **A, open requests are cut, and the panel offers the sign-in page or reconnects** — architect's proposal, 2026-12-30
  - for: a signed-out tablet stops receiving events at once · against: a small change in the shared panel
  - lost: B, only forget the id — the open event stream went on delivering (probe, 3 of 3)
- **D4 — What does the gateway log?** → **A, access, sign-ins and panics like every other HTTP surface, never the token** — architect's proposal, 2026-12-30
  - for: attempts to sign in are visible · against: `RecoverPanic` and `LogAccess` need a small fix each
  - lost: B, failures to reach the hub only — somebody trying tokens would leave no trace
- **D5 — Who says which tunnels there are?** → **A, the user, in definitions; the code has one generic layer** — owner, 2026-12-30
  - for: another vendor, or a changed flag, needs no new version · against: the vendor's details are the owner's to keep right
  - lost: B, providers compiled in with neutral flags — the choice would be fixed in the code
- **D6 — What does a definition hold?** → **A, program, arguments, host, required header, and a note** — architect's proposal, 2026-12-30
  - for: covers both vendors and one that takes only a port · against: not every tunnel fits (*What*, point 4)
  - lost: B, also a list of checks before the start — both vendors check themselves; C, a shell command line — quoting and expansion
- **D7 — What if nothing checks the visitor before the sign-in page?** → **A, such a tunnel does not start: every definition names a header, and the gateway refuses requests without it** — owner, 2026-12-30 (Q1 for Cloudflare, Q6 for every tunnel)
  - for: the sign-in page cannot be published by forgetting; Tailscale has such a header, so no second sign-in there · against: a tunnel without a check of its own cannot be used; the header's value is not checked
  - lost: B, allowed with a confirmation at each start; C, a warning at start only — refused in Q1; D, `cloudflared` checks the signature — two more settings and a generated file
- **D8 — What does a remote client see of launching?** → **A, `GET /v1/status` says it is off** — owner, 2026-12-30 (Q2)
  - for: the buttons are disabled instead of failing with `403` · against: the panel's hint about `--enable-agent-launch` is wrong there
  - lost: B, leave it
- **D9 — Does an answer say which device it came from?** → **A, it records the device's name** — owner, 2026-12-30 (Q3)
  - for: after a lost tablet its answers can be told apart · against: only in the log for now, and not for asked or withdrawn questions
  - lost: B, leave it — older entries could not be completed later
- **D10 — Where does the owner create a definition?** → **A, a file in the data folder, copied from a ready one** — owner, 2026-12-30 (Q5)
  - for: no route says which program runs · against: editing JSON by hand; any process on the owner's account can change the file
  - lost: B, a form in the panel — routes, a page and its QA, possible later over the same files; C, a command that asks — one task more
- ADR: [ADR 0079](../adr/0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md) — proposed

## Plan
**Delivers:** the reading and answering part of INK-55 Q7 A for a browser, without its spec flow (*What*, point 7) · **Built by:** one implementer · **Extra file:** none · **ADR:** [ADR 0079](../adr/0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md) proposed
**Mechanism:** the gateway holds each session in memory (token, 30 days, 256 at most). Sign-out, a new sign-in in the same browser, expiry, eviction and the hub's `401` each cancel the session's open requests; a stop closes the server first and then ends the vendor's program. The hub owns revocation (`httpapi.Bearer` cuts the stream). A browser reconnects an event stream by itself only after a network error: any answer but `200` (`502` while the hub is down, `401` without a session) closes it for good, so the panel opens a new one after 5 s, then less and less often, at most 60 s apart, until it is live. The vendor's program keeps its own connection up; when it exits, `agentink-web` ends with an error and nothing restarts it.

- [x] 1. The flow from sources: `httpapi.SameOriginGuard`, the gateway (sign-in, sessions, proxy to the remote listener only), `tailscale` (a draft that tasks 5 and 6 replace), `agentink-web --tunnel`, `just tablet-run` — D1, D2 · proved by `TestGateway_AgainstARealHub`, `TestTunnel_ServesTheGatewayWhileTheProgramRuns`
- [x] 2. A session's end and a stop cut open streams at once; a sign-in waits for a free token check; the gateway refuses `/v1/session` — D3 · proved by `TestGateway_ASessionEndCutsItsStreams`, `TestTunnel_StopCutsStreamsBeforeTheProgramEnds`, `TestGateway_SignInWaitsForAFreeCheck`, `TestGateway_RefusesTheDeviceChannel`
- [x] 3. The gateway's server recovers, logs access and sign-ins (never the token) with the hub's log settings; `RecoverPanic` lets `http.ErrAbortHandler` through and `LogAccess` still logs that request — D4 · proved by `TestGateway_LogsRoutesAndSignInsWithoutTheToken`, `TestRecoverPanic_LetsAnAbortThrough`, `TestLogAccess_LogsAnAbortedRequest`
- [x] 4. The panel offers the sign-in page when its session has ended, and opens a closed event stream again — D3 · proved by `sign-in-again.test.mjs`, `core.test.mjs`, `TestGateway_WithoutASessionOnlyTheSignInPageIsServed`
- [x] 5. Definitions: the contract `tunnel` with two ready files, and the loader with its errors — D5, D6, D10 · proved by `TestLoad_ReadyDefinitions`, `TestLoad_AThirdProgramNeedsNoCode`, `TestLoad_SaysWhatIsWrong`
- [x] 6. `agentink-web --tunnel <id>` runs a definition, and the gateway answers only requests with its header; the compiled-in providers and their flags go; settings that do not apply are refused — D5, D7 · proved by `TestGateway_RefusesWithoutTheRequiredHeader`, `TestTunnel_RefusesSettingsThatDoNotApply`, `TestArch_NoTunnelVendorInCode`
- [x] 7. `GET /v1/status` tells a remote client that launching is off — D8 · proved by `TestApp_RemoteStatusSaysLaunchIsOff`
- [x] 8. An answer from a remote client records the device's name — D9 · proved by `TestConfirmAnswer_RecordsTheRemoteDevice`
- [x] 9. `just qa-tablet rehearse|<id>`: one recipe for G2, G7 and G8, on binaries of its own; the rehearsal uses the ready definitions and a third one with stand-ins that serve; evidence in `.data/qa/INK-75/` — D1 to D10 · proved by `just qa-tablet rehearse`
- [x] 10. `security.md` threat row 35, `remote-access.md`, the data folder's list in `users-profiles-and-local-core.md`, the README's `agentink-web` row — D1 to D10 · proved by `just gate`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | Without a session: pages lead to `/login`, the API answers `401`; a bad token is refused; the token is in no response, URL or log | local | `go test -race ./desktop/shell/gateway` | ✅ 2026-12-30, `72c90e6`: confirmed by `agentink-cli check run`, package ok under `-race` |
| G2 | For both ready definitions and a third one, with real binaries, a real hub and a stand-in program: sign-in, an answer, `403` on a launch, `403` without the required header, sign-out; and the same check fails when a clause is left out | local | `just qa-tablet rehearse` | ✅ 2026-12-30, `72c90e6`: 29 PASS, 0 FAIL, "all clauses passed"; both runs with a part left out are noticed |
| G3 | Sign-out, a second sign-in, expiry, eviction and revoking the token each end an open event stream | local | `go test -race -run '^TestGateway_A' ./desktop/shell/gateway ./cmd/agentink-web` | ✅ 2026-12-30, `72c90e6`: confirmed, both packages ok under `-race` |
| G4 | A definition gives the right command and host, a third program works without a code change, a wrong or missing one is refused with the reason, and no vendor is named in the code; the program stops with the context and an early exit is reported; a stop cuts an open stream first | local | `go test -race ./desktop/shell/tunnel ./cmd/agentink-web ./internal/arch` | ✅ 2026-12-30, `72c90e6`: confirmed, all three packages ok under `-race` |
| G5 | The panel keeps showing the way back after a `401`, and is live again after a `502` and then a `200` | local | `just web-test` | ✅ 2026-12-30, `72c90e6`: confirmed |
| G6 | The repository gate passes, and the race run | local | `just gate race` | ✅ 2026-12-30, `72c90e6`: confirmed, the gate and the race run |
| G7 | The owner's tablet opens the panel through the owner's `tailscale` definition, answers a question, sees and answers a second one without a reload, signs out; the stream ends then; `tailscale serve status` is the same before and after; the definition differs from the ready one only in `program` and, for another port, in the port and the host | devices, the owner's tablet and tailnet; needs Tailscale installed, signed in, with HTTPS on, and the definition copied; the owner starts it | `just qa-tablet tailscale` | — |
| G8 | The same through the owner's `cloudflare` definition, with Access in front; it differs from the ready one only in `program`, the host and the tunnel's name | devices, the owner's tablet and Cloudflare account; needs `cloudflared` signed in, a named tunnel, a DNS route, an Access policy, and the definition filled in; the owner starts it | `just qa-tablet cloudflare` | — |

G7 and G8 run on a temporary hub that the recipe starts with `--remote-listen` and its own token, so the owner's hub is neither
restarted nor touched. Daily use does need the owner's hub started with `--remote-listen 127.0.0.1:11976` and a token.

## Log
- 2026-12-30 — opened from the owner's Inbox answer; level medium: a new network surface, no new hub route.
- 2026-12-30 17:14 — level high — spec: tripwires 1, 3 and 8 (a new surface, sign-in, amends INK-55)
- 2026-12-30 17:14 — entered at the architect: the owner asked for agents for architecture and review; the working tree holds a draft of the code
- 2026-12-30 17:35 — 4 questions waiting on the user
- 2026-12-30 17:56 — answered: 1A 2A 3A 4A
- 2026-12-30 17:56 — architect done: plan accepted, one implementer
- 2026-12-30 18:02 — owner: tunnel providers are defined by the user, not fixed in code (reopens D5); tasks 2-4, 7, 8 go on
- 2026-12-30 18:25 — 2 questions waiting on the user
- 2026-12-30 18:42 — answered: 5A 6A
- 2026-12-30 18:42 — architect done: tunnels are the user's definitions; tasks 5, 6, 9, 10 left
- 2026-12-30 19:35 — developer done: 72c90e6 tablet panel through a user-defined tunnel
- 2026-12-30 19:35 — gate started
- 2026-12-30 19:43 — G7 and G8 waiting on the user: just qa-tablet tailscale, just qa-tablet cloudflare
