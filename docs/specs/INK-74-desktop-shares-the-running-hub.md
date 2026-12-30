---
id: INK-74
title: The desktop application shares the running hub with the web panel
step: developer
status: doing
mode: session
level: light
branch: main
repo: agentink
created: 2026-12-30
updated: 2026-12-30
tags: [spec/INK-74, step/developer, branch/main, status/doing, area/desktop]
---
<!-- spec-card -->

# INK-74 — The desktop application shares the running hub with the web panel

## Summary
The web panel and the Wails desktop application, built from the same commit, showed different projects, worlds and
settings: `agentink-web` proxies to the running `agentinkd`, while the desktop always started a private hub with its
own data directory. The desktop now finds the running `agentinkd` and uses it, so both show the same state. Decision:
[ADR 0078](../adr/0078-the-desktop-application-attaches-to-the-running-hub.md). Architecture:
[`desktop-shell-and-hub.md`](../architecture/desktop-shell-and-hub.md).

## What
1. At start the desktop resolves the hub socket exactly as `agentink-cli` does (`AGENTINK_SOCKET`, `AGENTINK_DATA`,
   XDG, the OS default) and asks `GET /v1/status` on it.
2. A hub answers: the shell proxies to the loopback web API the hub reports, starts no hub, and never stops that hub.
3. No hub answers: the private hub starts as before and the window title says `(private hub)`.
4. A hub answers without a web API (`--http-listen off`), or fails to answer properly: the start fails with an error
   that names the fix. The desktop does not quietly open other data.
5. `--private` always starts the private hub; `--preview` stays disposable and never looks for a hub.
6. `just desktop-run` builds and starts the desktop application.

## Out of scope
Named instances and a picker ([INK-49](INK-49-named-profiles-per-os-user.md)), importing data from the private hub,
starting a shared `agentinkd` from the desktop, the Tauri and GPUI shells, per-window `localStorage` settings.

## Clarify
The owner decided in the terminal on 2026-12-30: detect the running `agentinkd`, share its hub, add `just desktop-run`.

## Plan
- [x] T1 — `desktop/shell/hubfind`: find the running hub, tests first.
- [x] T2 — `desktop/wails/cmd/agentink`: use the found hub, `--private`, window title.
- [x] T3 — `just desktop-run`, README and architecture notes.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | A running hub is found with its web API; no hub, a stale socket, no web API and a non-loopback address are told apart | local | `go test -race ./desktop/shell/hubfind` | confirmed: 3 tests, 8 cases PASS |
| G2 | The Wails module builds and its tests pass | local | `just wails-test` | confirmed: PASS |
| G3 | The repository gate passes | local | `just gate` | not green: `go-lint` stops on one finding in a file this change does not touch, `internal/specflow/manageplan/handler.go:148` (gosec G301). Tests and every other step pass when run one by one |
| G4 | The built desktop, started beside a running hub, starts no `agentinkd` and shows that hub's projects; closing it leaves the hub running | local, macOS | by hand | confirmed over the API, 2026-12-30: the desktop's own server and `agentink-web` report the same data directory and 3 projects, no private `agentinkd` started; a second instance ended with SIGTERM and the hub stayed up; `--private` starts and stops its own hub. The window was not checked by eye |

## Log
- 2026-12-30 — opened from the owner's request; level light: one shell, existing contracts, no new route
- 2026-12-30 — T1 to T3 built; G1, G2 and G4 confirmed, G3 stops on a finding outside this change; the owner accepted the commit with it.
- 2026-12-30 — the owner asked whether a tablet can continue the work: not with this change, the panel and the hub listen on loopback only. Asked in the Inbox (round `tablet-access-r1`); a separate spec.
