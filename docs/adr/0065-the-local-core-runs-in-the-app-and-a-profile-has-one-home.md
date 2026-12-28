---
status: proposed
date: 2026-12-28
---

# 0065 — The local core runs in the app, and a profile has one home

- **Spec:** [INK-66](../specs/INK-66-users-profiles-and-an-offline-local-core.md) · **Refines:** [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md) (single writer per profile, not per instance) · **Builds on:** [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md)

## Context
The apps must work offline on a profile of their own, without `agentinkd` and without sandboxes. The hub cannot run on iOS or
Android: it starts programs (`git`, `rex`, the Claude CLI, `typst`), is a background daemon, and its DuckDB bindings ship only for
Linux, macOS and Windows. But DuckDB is a disposable index (ADR 0012); a profile's truth is `events.jsonl` plus markdown, and many
slices are files plus rules.

## Decision
1. **The local core is a Go library that runs in the app's process.** It contains the portable slices (event log, bus, inbox,
   questions and answers, orders, knowledge, worlds, the specflow domain, accounts and tenancy) behind small ports (index, git,
   clock, process runner). It serves the same `/v1` subset through an in-process handler; the web UI and the shell proxy do not know
   the difference.
2. **No daemon, no subprocess, no cgo, no DuckDB in the local core.** The index is SQLite or in-memory projections behind the index
   port (DuckDB stays in the hub and the desktop). A `go list -deps` gate keeps process-spawning packages out.
3. **Capabilities, not forks.** `GET /v1/status` reports `capabilities` (`missions`, `sandboxes`, `hosts`, `render`); the local core
   reports `false` for what it cannot do and the UI hides it. Missions on a device wait for a future API runtime.
4. **A profile has one home** (`profile.json: home`): an instance or a device. Only the home writes. The desktop's private hub and
   a hub on a server are homes of their profiles in the same way.
5. **Moving a home is an explicit handoff:** export a profile bundle (events, markdown, attachments, `profile.json`), import it at
   the target, mark the source read-only with a pointer, then flip `home`. No merging of two live writers; ULIDs make an
   interrupted handoff detectable and resumable.
6. **A connection is (instance or local core, user, profile).** The shell proxy routes a connection to a remote instance (adds the
   credential and the profile header) or to the local core. Offline profile creation on a device is allowed; a profile created
   offline keeps its ULID when it later moves to a hub.
7. **One implementation:** the Wails line (Go) reuses the hub's packages; the Kotlin `mobile/core` keeps only the thin `HubClient`
   and device bridges (ADR 0062), not the domain logic.

## Consequences
- The same domain code and tests cover hub and device; fewer Kotlin lines, more Go build targets (Android, iOS) to maintain.
- Portable slices must stop using `git` and DuckDB directly; each needs a port and a fake in tests (a real refactor, scheduled in the spec).
- Offline editing needs no conflict resolution because the device is the only writer until a handoff.
- A user cannot edit the same profile on a tablet and on the hub at once; the UI shows the home and offers the handoff.
- Go on iOS and Android needs the gomobile or Wails mobile toolchain (NDK on this host, a Mac for iOS); INK-62 and INK-65 own that spike and the emulation ladder.

## Alternatives considered
- **Multi-writer merge by event id:** attractive for sync, but needs conflict rules for each event type and subject revision, and breaks the single-writer guarantees that missions rely on.
- **Reimplement the domain in Kotlin:** duplicates logic against ADR 0062 and doubles every future change.
- **A local daemon on Android:** impossible on iOS, and fragile under background limits on Android.
- **Port DuckDB to mobile:** Android support is experimental and the Go bindings ship no mobile libraries; the index is disposable, so the cost buys nothing.
- **Local-only offline profiles with no way back:** simplest, but loses the tablet user's work when they move to a hub.
