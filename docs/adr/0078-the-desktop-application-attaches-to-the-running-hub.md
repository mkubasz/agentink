---
status: proposed
date: 2026-12-30
---

# 0078 — The desktop application attaches to the running hub, and starts a private one only when there is none

- **Spec:** [INK-74](../specs/INK-74-desktop-shares-the-running-hub.md) · **Amends:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md) (item 3, *Local*) · **Builds on:** [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md), [ADR 0043](0043-named-profiles-per-os-user.md) · **Decided by:** the owner, 2026-12-30

## Context
`agentink-web` and `agentink-cli` use the user's running `agentinkd`. The Wails shell always supervised a private hub
with its own data directory, so the same build showed other projects, another world and agent launching switched off.
ADR 0043 plans one resolution of the data roots for every client, but its named instances are not built.

## Decision
1. The desktop resolves the hub socket with `config.Resolve`, the function `agentinkd` itself uses, and asks
   `GET /v1/status` there. The socket is `0600` in the user's own directory, so its answer is trusted more than
   whatever happens to listen on a well-known port.
2. When a hub answers, the shell proxies to the loopback web API named in that answer. It does not proxy to the full
   socket, which also serves `/v1/devices*` (ADR 0057). It neither starts nor stops a hub.
3. When no hub listens, the shell supervises its private hub as before, and the window title says so.
4. A hub that listens but cannot be used is an error, not a reason to open the private data.
5. `--private` keeps the old behaviour on request. `--preview` never attaches.

Alternatives considered:
- *Attach only with a flag.* Rejected: the default would still show two different states.
- *Point the private hub at the shared data directory.* Rejected: a second writer when `agentinkd` starts later, and
  the supervised hub runs with rendering, Rex and agent launching off.
- *Always require a running `agentinkd`.* Rejected: the packages ship a desktop that works on its own.

## Consequences
- Desktop, web and CLI show the same state while `agentinkd` runs. Agent launching follows that hub's own settings.
- Data in the private directory is not moved or merged; `--private` still opens it.
- The choice is made once, at start. A hub started later is picked up at the next start of the desktop.
- The shell and an attached hub may be different builds, as is already so for `agentink-web`; the shell logs the hub's
  version.
