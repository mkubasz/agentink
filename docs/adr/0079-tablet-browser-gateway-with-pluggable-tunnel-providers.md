---
status: proposed
date: 2026-12-30
---

# 0079 — A browser gateway for tablets, published by tunnels the user defines

- **Spec:** [INK-75](../specs/INK-75-tablet-browser-access-through-pluggable-tunnels.md) · **Amends:** [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md) ("never the open internet") · **Builds on:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0068](0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md) · **Decided by:** the owner, 2026-12-30 (Tailscale and Cloudflare; then: the user creates the tunnels, nothing is fixed in the code)

## Context
A tablet's browser has to reach the hub on the owner's workstation. The remote listener of ADR 0068 authenticates a header
that a browser does not send, and serves no pages. The local panel needs no sign-in and counts as a local caller, so a tunnel
pointed at it would let anyone who reaches it start agents on the workstation.
Which tunnel program publishes the gateway is the user's choice, and the vendors' flags change without us.

## Decision
1. **A separate gateway, never the local panel.** `agentink-web --tunnel <id>` serves the shared UI on its own loopback port
   and proxies `/v1/*` and `/healthz/*` only to the hub's remote listener. ADR 0068 then applies unchanged: requests are marked
   remote, launch, host-file and spec-writing routes are `403`, the token's profile is bound, revocation cuts streams. At start the
   gateway refuses a hub address that answers without a token. It does not carry `/v1/session`, the device channel, which the panel
   does not use.
2. **Sign-in with a client token, once.** The gateway checks the token with the hub, keeps it in memory and gives the browser a
   random session id in a `__Host-` cookie (`Secure`, `HttpOnly`, `SameSite=Lax`, so that coming back from an Access sign-in still
   finds it). JavaScript never sees the token or the id.
3. **A session that ends takes its open requests with it.** It ends at sign-out, at a new sign-in in the same browser, after 30 days,
   when the hub answers `401`, when a newer session pushes it out (256 at most), or when the gateway stops. Each of these cancels the
   session's requests in flight, the event stream included; a stop closes the gateway's connections before it interrupts the vendor's
   program, which could otherwise hold them for its own grace period. The `401` names the sign-in page in `X-AgentInk-Sign-In`, and
   the panel offers the way back in a place of its own.
4. **The panel reopens a closed event stream.** A browser gives an `EventSource` up for good on any answer but `200`, for example the
   `502` while the hub restarts, so the panel opens a new one after a short pause. This holds for the local panel too.
5. **Everything but the sign-in page needs a session.** `Host` must be loopback or the published name, and mutations must be
   same-origin. Token checks are limited in number at a time, not per minute, and a sign-in waits for its turn: a token has 192 random
   bits, so guessing is no threat, and a counter shared by all callers would let a stranger lock the owner out. Sign-ins, refused ones
   too, are logged with the address the vendor's program reports and without the token.
6. **API answers are `Cache-Control: private, no-store`** unless they already forbid storing. Nothing the remote listener serves today
   ends in an extension a CDN keeps by default (attachments and host files are `403`), so this guards against a later route.
7. **A tunnel is a definition the user creates, not code.** `<data>/instance/tunnels/<id>.json` is strict JSON checked against
   `contracts/tunnel.schema.json`. It holds:
   - `program`: a name on PATH or an absolute path;
   - `args`: with the placeholders `{target}` (the gateway's URL), `{port}` and `{host}`, one of the first two required, because a
     definition with a port typed by hand could publish the local panel by a slip;
   - `host`: the public host name, with a port when it is not 443, or the arguments that make the same program print it as JSON and
     the key to read;
   - `require_header`: a header without which the gateway refuses a request;
   - `notice`: an optional note, shown as the file's words at the start and with an error of the program.

   One generic layer reads the definition, asks for the host when needed and keeps the program in the foreground until the context
   ends. It names no vendor, which a test checks, stores no vendor credentials and adds no dependency. The format follows the
   operator's `profiles.json` (ADR 0013), with three differences: there is no built-in default, there is no flag for the path, and it
   is a folder with one file per tunnel, so that a ready one can be copied and a broken one stops only itself. A missing or wrong
   definition ends the start with an error that names the file and the reason. Whether the vendor's program is signed in and ready is
   for that program to say; when it exits, `agentink-web` ends with an error.

   A tunnel cannot be defined when its host name is known only after the start, comes from another program or from a JSON array; when
   the vendor's own configuration alone holds the target; or when an argument needs a literal `{word}`.
8. **A definition runs a program on the owner's account, so only a local file can hold one** (INK-75 Q5). The gateway has no route
   for definitions and the hub has none that edits them. A backup holds the folder, so a later restore route has to refuse remote
   callers. The program is started without a shell; nothing but the three placeholders is expanded, an unknown one is an error, and a
   relative path is refused. Texts with control characters are refused, and the start names the file and the program it runs. The
   program never gets the device token from us.
9. **Something has to check the visitor before the sign-in page** (owner, INK-75 Q1 and Q6).
   `require_header` is required. The gateway answers `403` to every request without that header, the sign-in page included. Names that
   every browser or proxy sends are refused. The gateway checks that the header is there, not its value or signature: this catches a
   forgotten or removed policy, not an attacker who adds the header, and that attacker still meets the sign-in.
10. **Two ready definitions to copy**, `contracts/examples/tunnel/tailscale.json` and `cloudflare.json`; neither is active until
    copied, and a blank left in one is refused.
    - *Tailscale* runs `tailscale serve` on port 443 and requires `Tailscale-User-Login`. Tailscale removes that header from what
      comes in and sets it only for a person's device in the tailnet, so there is no second sign-in, and a request that arrived
      through `funnel` is refused. A device with a tag gets no such header and is refused too. When something else already serves the
      port, tailscaled refuses and `agentink-web` ends with its message.
    - *Cloudflare* runs a named tunnel with an empty configuration file, because an `ingress` section in the owner's `config.yml`
      would win over the gateway's address, and without `cloudflared`'s self-update, which ends the program. It requires
      `Cf-Access-Jwt-Assertion`, the header Cloudflare Access adds. The host name is on the public internet, and Cloudflare ends TLS,
      so it can technically read the traffic, the token at sign-in included. Quick tunnels do not fit: they do not support
      server-sent events.

Alternatives considered:
- *The hub serves the UI and a cookie on its remote listener:* the hub stopped serving UI in ADR 0057, and it would need a second
  kind of authentication.
- *The token itself in the cookie:* survives a restart, but puts the long-lived credential in the browser's cookie store.
- *Trusting `Tailscale-User-Login` or the Access JWT instead of a token:* each works with one vendor only, and a local process
  can forge the first. Here they come on top of the token.
- *Providers compiled in behind a Go interface* (the first draft): a new vendor or a changed flag would need a new version.
- *Go `plugin` or a plugin protocol:* a definition already runs any program; a protocol would add an interface to keep stable.
- *A shell command line in the definition:* shorter, but quoting, variables and `;` become part of the format.
- *A list of checks before the start* (command, key, expected value): both vendors' programs check themselves; it can be added later.
- *All definitions in one `tunnels.json`:* copying an example would mean merging JSON, and one mistake would stop every tunnel.
- *A form in the panel:* needs routes that decide which program runs; it can come later and write the same files.
- *`null` for a tunnel that checks nobody, with a warning or with a confirmation at each start:* any public tunnel would work, and the
  sign-in page would be open to strangers, which the owner refused for Cloudflare.
- *Enforcing Access in `cloudflared`* (`originRequest.access`): verifies the signature, but needs a team name, an audience tag and a
  generated configuration file.
- *Asking the public address at start whether the sign-in page is open:* a network call that has to wait for the tunnel, and it says
  nothing about a policy removed later.

## Consequences
- Easier: a tablet needs only a browser; the hub gets no new route; a new vendor needs a file and no code,
  and all tunnels share one sign-in and one set of tests.
- Harder: the owner keeps the vendor's flags right, and a mistake shows as the vendor's own message. The hub must run
  with `--remote-listen`, and the workstation must be awake; a gateway restart asks for the token again.
  With `--tunnel` the process serves the gateway only, so the local panel needs its own `agentink-web`.
- Narrower than INK-55 Q7 A promised: from a tablet the owner reads, and asks, answers, confirms or withdraws questions; moving a
  spec and every other write stay `403`.
- Accepted: with Cloudflare the content passes through a third party; Tailscale is the recommended tunnel.
- Accepted: a tablet can answer questions, and an answer goes to a waiting agent (INK-55 Q7, A). The token is therefore worth as
  much as the Inbox; a lost tablet is cut off with `agentink-cli device revoke`.
- Accepted: whoever can write to the owner's data folder can define a tunnel, an agent on the owner's account included. The same holds
  for `profiles.json`, and a tunnel starts only when the owner runs the command.
- Accepted: a tunnel without a check of its own cannot be used. A header that the vendor always adds, checked or not, passes our
  check; choosing the right one is up to whoever writes the file.
- Accepted: a flood of junk sign-ins can still delay the owner's own sign-in; it does not touch sessions that are already open.
- Accepted: the check that the hub address is gated runs at start only, so putting an open hub on that port later is not noticed.
