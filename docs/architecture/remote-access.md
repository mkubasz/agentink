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

Open: scopes per token other than the profile, expiry (INK-55 Q7 to Q9).
