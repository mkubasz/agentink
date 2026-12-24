# 0042 — Linux packages and service ownership

- **Status:** proposed
- **Date:** 2026-12-18
- **Amended by:** [0046](0046-agentink-web-is-the-kubernetes-web-application.md) (the local Web edition is removed)
- **Spec:** [INK-40](../specs/INK-40-agentink-desktop-and-kubernetes-distribution.md)

## Context
`cmd/agentinkd/main.go:238` opens the hub before binding its listeners. Installing
the Web edition must not rely on a mounted image or a graphical session.

## Decision
Build Linux amd64 archives, Debian packages and Type 2 AppImages under
`installer/` (grouped by OS and distribution, shared files in
`installer/common/`, see `docs/architecture/installers.md`). Pin the runtime digest and include its license. Install Web as
a systemd service, with user scope for non-root installs and a dynamic
identity for DEB. Use separate profiles and sockets. The Tauri sidecar
uses rustix on Linux to signal its own child via a pidfd before forced exit.
Lock the profile directory before opening DuckDB on Linux and macOS.

## Alternatives
A service pointing into a temporary AppImage mount breaks after unmount.
A common writable profile for multiple identities would weaken isolation.

## Consequences
Web installation methods are alternatives on port 11975. Switching editions
does not migrate data. Desktop packages need compatible host WebKitGTK and
a Linux kernel supporting pidfds. The lock only coordinates cooperating writers.
