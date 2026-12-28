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

Open: scopes per token, expiry, binding to a tenancy profile (INK-55 Q7 to Q10).
