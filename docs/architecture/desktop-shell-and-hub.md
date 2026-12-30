# Desktop shell and hub: who owns what

Design note for [INK-54](../specs/INK-54-desktop-shell-owns-the-ui.md) and
[INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md); decisions in
[ADR 0057](../adr/0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md) and
[ADR 0058](../adr/0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md). Status: proposed,
nothing here is built yet. Today the hub embeds and serves the panel (`internal/web`).

## The rule

The **hub** (`agentinkd`) owns state and everything that needs host tools. The **shell** owns presentation and
operating-system integration. There is one UI (`desktop/ui`), hosted by the shell, and no browser application.

| Hub (`agentinkd`) | Shell (desktop or tablet application) |
|---|---|
| Event log, DuckDB index, projections, SSE | UI assets, fonts, Scout scenes, strict CSP |
| Questions, spec flow, workflows, missions, Rex, git | Window, notifications, pickers, deep links |
| Sandboxes, Scout, hosts, Typst, OCR, WebDAV, backup, outbox | Connection profiles, keychain, hub supervisor (local mode) |
| Steward, Orders, Knowledge | Proxy to the hub; offline answer outbox (later) |
| API only: `hub.sock`, `web.sock`, optional authenticated TCP | Loopback web server for its own window |

## Local mode (Linux, macOS desktop)

```mermaid
flowchart LR
  subgraph shell["Desktop shell (Wails)"]
    win["Window (WebView)"]
    srv["Web server 127.0.0.1:random<br/>UI assets + CSP + Host guard"]
    proxy["Proxy /v1, /healthz"]
    sup["Hub supervisor"]
    win --> srv --> proxy
  end
  subgraph hub["agentinkd (private, per profile)"]
    web["web.sock 0600<br/>restricted route set"]
    full["hub.sock 0600<br/>full API (CLI only)"]
  end
  proxy -->|Unix socket| web
  sup -->|start, probe, stop| hub
  cli["agentink-cli"] --> full
```

The hub's TCP listener is off. `web.sock` serves the routes the TCP panel serves today (no `/v1/devices*`,
launch routes behind the local guard); the full `hub.sock` stays for the CLI.

### Which hub the desktop uses (INK-74, [ADR 0078](../adr/0078-the-desktop-application-attaches-to-the-running-hub.md))

The diagram above is the private hub. The Wails shell looks for a running `agentinkd` first
(`desktop/shell/hubfind`), on the socket `agentink-cli` would use:

| At start | The shell uses | Window title |
|---|---|---|
| A hub answers `GET /v1/status` and has a web API | that hub's loopback web API, the same as `agentink-web`; it never stops the hub | `AgentInk — Wails` |
| Nothing listens on the socket, or `--private` | its own private hub over `web.sock` | `AgentInk — Wails (private hub)` |
| A hub listens but has no web API or fails to answer | nothing: the start fails with the reason | none |
| `--preview` | a disposable private hub, without looking | `AgentInk — Wails (temporary preview)` |

## Remote mode (tablets, or a desktop using another hub)

```mermaid
flowchart LR
  subgraph tablet["Tablet shell (iPad, Android)"]
    twin["WebView"]
    tsrv["Web server in the app"]
    tproxy["Proxy adds Authorization"]
    key[("Keychain / Keystore<br/>device token")]
    twin --> tsrv --> tproxy
    key --> tproxy
  end
  ts["Tailscale serve or ingress<br/>TLS"]
  subgraph hub["agentinkd (workstation or Kubernetes)"]
    rem["Authenticated TCP listener<br/>client token, restricted routes"]
    core["Event log, DuckDB, missions, agents"]
    rem --> core
  end
  tproxy -->|HTTPS + bearer| ts --> rem
```

The token is added in Go, in the proxy; JavaScript and the WebView never see it. The UI code is identical in
both modes because it only calls same-origin relative URLs.

## Request path and guards

| Step | Guard |
|---|---|
| Window to shell server | `Host` must be the loopback name and port; non-GET needs a same-origin `Origin` |
| Shell server to hub (local) | Unix socket mode `0600`; only `web.sock` routes exist |
| Shell proxy to hub (remote) | bearer token of kind `client`; 401 without; 404 for socket-only routes |
| Mission launch and control | `LocalLaunchGuard` (ADR 0013); on `web.sock` it counts as local |

## Open points

- SSE through a Wails custom URL scheme is unproven, so the shell uses a loopback listener (INK-54 Q2).
- `GET /v1/events` has no resume; INK-55 Q4 decides event ids and a replay window.
- The tablet framework is chosen by a spike (INK-55 section 4), not by this note.
