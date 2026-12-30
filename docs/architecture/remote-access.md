# Remote access: client tokens and the remote listener

Status: built (INK-55 plan item 1; `/v1/session` is the next task, [ADR 0068](../adr/0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md)); builds on
[desktop-shell-and-hub](desktop-shell-and-hub.md) and [client-server-transport](client-server-transport.md).

A tablet shell, or a desktop shell that uses another hub, reaches `agentinkd` through one extra listener. It is off by default.

```mermaid
flowchart LR
  shell["Shell Go proxy<br/>adds Authorization: Bearer"] -->|TLS| tls{"TLS from"}
  tls -->|"tailscale serve / ingress"| remote
  tls -->|"hub cert + key"| remote
  remote["remote listener<br/>--remote-listen"] --> auth["BearerAuth<br/>client tokens only"]
  auth -->|401| deny["same answer for missing, unknown,<br/>revoked, reader tokens"]
  auth --> mark["mark request remote"] --> routes["web.sock route set<br/>no /v1/devices*, launch routes 403"]
  rev["DeviceRevoked"] -->|OnRevoked| auth
  rev -->|OnRevoked| session["session channel (next task)<br/>closes sockets"]
```

| Rule | Why |
|---|---|
| Token kind `reader` or `client`; `DeviceAdded` without `kind` is a reader | old logs replay unchanged; a WebDAV password cannot open the API and the reverse |
| Bearer on every request, loopback included | `tailscale serve` connects from loopback, so loopback is not proof of a local caller |
| Missing, unknown, revoked and reader tokens get one `401` | no oracle for guessing which devices exist |
| Remote-marked requests fail the launch guard, even from a loopback peer and under `HTTPTrustProxy` | a proxy on the same machine must not turn a tablet into a local user |
| Non-loopback bind needs TLS (cert+key, or `--remote-tls-proxy`) and at least one active client token, else the hub refuses to start | Codex does the same for its non-loopback socket (INK-68 F11) |
| Only the sha256 hash is stored or logged; the token is not read from a URL | proxies and histories keep URLs |
| `OnRevoked` runs after the projection changed, outside its lock; the listener cancels that device's in-flight requests | revocation ends an SSE stream at once; the session channel uses the same hook |

Settings: `--remote-listen` (`AGENTINK_REMOTE_LISTEN`), `--remote-tls-cert` / `--remote-tls-key` (`AGENTINK_REMOTE_TLS_CERT`,
`AGENTINK_REMOTE_TLS_KEY`), `--remote-tls-proxy` (`AGENTINK_REMOTE_TLS_PROXY`). Pairing: `agentink-cli device add <name> --kind client`.

### Tokens bound to a user and a profile (INK-69 H6)

A `client` device carries a **scope** (user and profile) recorded in its `DeviceAdded` event (additive field `scope`; an event without it replays as the default scope, so every
token made before this step is bound to `owner/default`). `Bearer` puts the token's scope in the request context **before** `tenancy.Middleware` runs, marked as bound:

| Request | Result |
|---|---|
| no `X-AgentInk-Profile` | the token's profile |
| header equals the token's profile | the same |
| header names another valid profile (or of another user: the user cannot be named) | `403`, the route never runs |
| header is not a slug | `400` |
| session `hello.profile` differs from the token's profile | `bye unauthorized`, socket closed |
| the bound profile does not exist (archived, removed) | `404` as for any request |
| `GET /v1/profiles` | only the token's own profile; `POST /v1/profiles` is refused for remote requests (the launch guard), creating a profile is the owner's act |

`agentink-cli device add <name> --kind client --tenant-profile <p> [--user <u>]` binds a new token (the profile must exist: `404` otherwise). `--profile` keeps its older meaning, the
*device* profile (a label such as `shell` or `supernote-manta`), see Clarify Q28 of INK-69. Revocation stays host-level: the device registry is the instance's, and it closes the device's sockets and in-flight
requests whatever profile they were bound to. Local sockets (the CLI's and the shell's) carry no token and keep choosing the profile with the header: they are the owner's own machine.

## A tablet's browser: the gateway and its tunnel (INK-75, [ADR 0079](../adr/0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md))

A browser cannot send the bearer header by itself, so `agentink-web --tunnel <id>` stands between it and the remote listener. The tunnel is a
file you create; the code knows no vendor.

`tablet browser → HTTPS → tunnel program → gateway 127.0.0.1:8091 → Bearer → remote listener 127.0.0.1:11976`

| Part | Job |
|---|---|
| `desktop/shell/gateway` | serves the shared UI, `/login` and `/logout`; refuses a request without the header the definition names; keeps the token in memory behind a random session id (`__Host-` cookie, `HttpOnly`); adds the bearer; drops the session on the hub's `401`; marks API answers `private, no-store`; gives a request without a session 10 seconds to arrive |
| `desktop/shell/tunnel` | reads a definition and runs its program, in the foreground, until `agentink-web` stops |
| `agentink-web` (without `--tunnel`) | the local panel on `:8090`: no sign-in, counts as local, **never publish it**; with `--tunnel` the process serves the gateway only, so the local panel needs a process of its own |

| Setting | Meaning |
|---|---|
| `--tunnel` | the id of a definition, `<data>/instance/tunnels/<id>.json`; off by default |
| `--tunnel-listen` | the gateway's loopback address, default `127.0.0.1:8091` |
| `--tunnel-hub` | the hub's remote listener, default `http://$AGENTINK_REMOTE_LISTEN` (on `127.0.0.1` when the hub listens on every address) or `http://127.0.0.1:11976` |

### First use

1. Start the hub with `--remote-listen 127.0.0.1:11976`.
2. Copy a ready definition and fill in every `<...>`. On macOS, from the repository:

   ```sh
   mkdir -p ~/.agentink/instance/tunnels
   cp contracts/examples/tunnel/tailscale.json ~/.agentink/instance/tunnels/
   ```

   On Linux the folder is `~/.local/share/agentink/instance/tunnels`. If the hub runs with `--data X`, use `X/instance/tunnels` and start
   `agentink-web` with `AGENTINK_DATA=X`.
3. Make a token: `agentink-cli device add tablet --kind client`.
4. Run `just tablet-run tailscale`, open the printed URL on the tablet and paste the token.

To sign out, open `/login`. To cut a lost tablet off: `agentink-cli device revoke tablet`. After a restart of the gateway the tablet needs the
token again.

### A definition

`contracts/tunnel.schema.json` is the contract; an unknown field is an error.

| Field | Meaning |
|---|---|
| `program` | a name on `PATH` or a full path; a relative path is refused |
| `args` | passed as they are, without a shell. `{target}` is the gateway's URL, `{port}` its port on `127.0.0.1` (refused when `--tunnel-listen` is another address, such as `[::1]:8091`), `{host}` the public host name. `{target}` or `{port}` is required, any other `{word}` is an error |
| `host` | the public host name, with `:port` when it is not 443; or `{"args": [...], "json": "Key.Key"}`: arguments that make the same program print JSON and end, and the keys that lead to the name |
| `require_header` | the gateway answers `403` to every request without this header, the sign-in page included |
| `notice` | optional; shown at the start and with an error of the program |

**Choosing `require_header`.** Name a header that only the vendor's own check of the visitor adds, and that the vendor removes when a visitor
sends it. A header that comes with every request, such as one with the visitor's address, protects nothing. Names that browsers and proxies
send by themselves are refused at the start (`Authorization`, `Via`, `X-Request-Id`, `Content-*`, `If-*`, `X-Forwarded-*`, every name that ends
in `-IP`, and more), but the list cannot be complete. It looks for the header only, not at its value. A tunnel that checks
nobody cannot be used.

**What cannot be defined:** a host name that is known only after the start, or that comes from another program or from a JSON array; a tunnel
whose target is only in the vendor's own configuration; an argument that needs a literal `{word}`.

**A definition runs a program on your account.** Any process on the account that can write to the data folder can change one. It runs only when
you start it, and the start prints the file and the program. No route of the hub or the gateway edits definitions.

### Tailscale

Needs `tailscale up`, and MagicDNS and HTTPS certificates switched on in the admin console. Only devices in the tailnet reach the panel.

- With the App Store application, `program` is its full path: `/Applications/Tailscale.app/Contents/MacOS/Tailscale`.
- If port 443 is taken, change it in `--https=` and write `host` as text with the same port, for example `"mac.tail1234.ts.net:8443"`.
- A device with a tag gets `403`, because Tailscale names no person for it. So does a browser on the workstation itself; use the local panel there.

### Cloudflare

The host name is on the public internet, and Cloudflare can read the traffic, the token at sign-in included. Tailscale is the recommended tunnel.

1. `cloudflared tunnel login` (it writes `cert.pem`; keep that file, because every start needs it to find the tunnel by its name),
   `cloudflared tunnel create <name>`, `cloudflared tunnel route dns <name> <host>`.
2. Put a Cloudflare Access policy on the host name. Without one every request gets `403`.
3. Write the tunnel's name and the host name into the definition. On Windows, replace `/dev/null` with `NUL`.

The definition uses an empty configuration file, so `~/.cloudflared/config.yml` does not apply; a line about it at the start is expected. When the
Access sign-in expires, the open panel stops loading data: reload the page to sign in to Access again.

### What a tablet can do

It reads what the remote listener serves, and asks, answers, confirms or withdraws questions; an answer records the device's name. Starting
missions, moving a spec, host files, attachments and every other write are `403`.

### Checking it

`just qa-tablet rehearse` is free: a hub of its own, stand-ins for the programs, `curl` as the tablet. `just qa-tablet <id>` uses your definition,
your tunnel and your tablet, and tells you what to do on it. The evidence is in `.data/qa/INK-75/`, without the token.

Open: scopes per token other than the profile, expiry (INK-55 Q7 to Q9).
