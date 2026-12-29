---
status: proposed
date: 2026-12-29
---

# 0071 — Clients are thin and keep no DuckDB, only a minimal SQLite store

- **Specs:** [INK-66](../specs/INK-66-users-profiles-and-an-offline-local-core.md), [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md), [INK-68](../specs/INK-68-client-server-transport-and-virtual-actors-with-proto-actor.md) · **Supersedes:** [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md) · **Builds on:** [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md), [ADR 0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md), [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md), [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md)

## Context
ADR 0065 let an app run its own "local core": the portable slices in the app's process, a DuckDB index built for Android and iOS, a
profile whose home is a device, and a handoff between device and hub. It was marked experimental, and its spike (`libduckdb` for
`android_arm64` and `ios_arm64`) never ran.

The owner changed the model on 2026-12-29: **every client, mobile and desktop, is a thin client.** It works only through the
`agentinkd` service and its API. The hub is the single place that holds a profile's events, index and workers (ADR 0058, ADR 0070), and
the channel of ADR 0067 and the delivery cursor of ADR 0069 already carry what a client needs to stay current. A client therefore needs no
DuckDB. If it keeps anything about connections, profiles or sessions, that is the bare minimum, and it uses SQLite.

## Decision
1. **A client is a thin client of `agentinkd`.** This covers the Wails desktop shell (Linux, macOS, Windows), the Android and iOS apps, the
   web UI inside them, and the CLI. A client holds no domain logic, no event log, no projections, no profile data and no local `/v1`
   subset. All of that is the hub's.
2. **No DuckDB on any client.** DuckDB stays in the hub as the disposable index of ADR 0012. The arch rule that keeps `agentink-cli` and
   `internal/platform/{api,client,config}` from importing the index extends to every client package, including `desktop/shell` and the
   mobile cores. No `libduckdb` build for Android or iOS exists any more, and no `duckpgq` degradation case is needed for clients.
3. **A client keeps a minimal SQLite store, and only when it needs one.** One file per app install (`client.sqlite`, mode `0600`) holds
   only:
   - the connection list: instance address, user and profile slugs, the last used connection, and a reference to the credential in the
     platform keychain (never the token itself, ADR 0058, ADR 0068);
   - the session channel cursor per connection (`head`, the last seen event id, ADR 0067 and ADR 0069), replacing the cursor file when the
     store exists;
   - UI preferences (theme, language, last open view);
   - optionally a small, bounded cache for fast first paint, such as the last inbox list.

   It never holds events, specs, orders, knowledge, answers' words, attachments or handwriting. Everything in it except the connection
   list and the preferences is rebuilt from the hub, so losing the file loses no data. SQLite is chosen because it is small, has no
   server and has a pure-Go driver, so no cgo and no big engine on a device. The driver is picked in the first slice that needs the store
   (a dependency ADR and an `ACKNOWLEDGMENTS.md` entry, as for every dependency). A slice that needs no store does not create one: the
   existing `FileStore` cursor of `desktop/shell/sessionclient` stays valid until then.
4. **A profile's home is always an instance.** A profile lives on a hub, either the desktop's private hub (ADR 0057) or a hub on a
   server, and nowhere else. There is no device home, no profile bundle handoff between a device and a hub, and no offline profile
   creation on a device. `profile.json` has no `home` field. A profile is created on its hub (`POST /v1/profiles`, INK-69 H5).
5. **Offline means disconnected, not working on its own.** A client without a reachable hub shows its connection state (the channel's
   `idle`, `connecting`, `backoff`, `revoked`, `closed` states) and the bounded cache it holds. It does not write domain data. A drafted
   answer lost to a lost connection is not queued by this ADR; if one is wanted later, it is INK-63's outbox with idempotency keys, behind
   its own decision.
6. **`capabilities` come from the hub.** `GET /v1/status` keeps reporting what this hub can do (`missions`, `sandboxes`, `hosts`,
   `render`); the web UI hides what is `false`. Nothing is reported by a client-side core.
7. **A thin client has the whole functionality of the web UI** (owner, 2026-12-29). Thin means no data and no domain logic on the
   client, not fewer features. On Wails (desktop, and tablets through the Wails wrapper) the client is the shared web UI (`desktop/ui`) in a
   web view, and nothing in it is cut. Where the client is Kotlin, it is a **native** UI that offers the same functionality against the same
   `/v1` API and session channel. Every feature is a hub capability first; a client only renders it and sends commands. A feature the web UI
   has and a native client lacks is a gap to close, tracked per spec, not a design choice. This sits beside ADR 0061, which has tablets host
   the shared web UI, and ADR 0062, which keeps the Kotlin core thin: both stay true for Wails, and the Kotlin native UI is the extension
   decided here; the two ADRs get a status note when the first Kotlin screens are specified.
8. **One client core per technology stays (ADR 0062):** the Go client core in the Wails line (`desktop/shell/sessionclient` and the
   shell proxy) and the thin Kotlin `HubClient` with device bridges in `mobile/core`. Both are clients of the same `/v1` API and the
   same session channel.

## Consequences
- The two experimental spikes and the build work they needed are removed: `libduckdb` for `android_arm64` and `ios_arm64`, and the
  local core library for `android/arm64` and `ios/arm64`. Android builds no longer need the NDK for DuckDB and iOS builds no longer need a
  Mac for it. The NDK and Xcode are still needed for the native wrappers themselves (INK-62).
- Mobile binaries are smaller and start faster, and there is one SQL engine to run on devices (SQLite, minimal) and one on the hub
  (DuckDB). The "second SQL dialect" worry of ADR 0065 does not apply, because the client store has no business queries.
- The hub is the only place that must be correct about domain rules, which is the single-writer rule of ADR 0058 for every profile. A
  tablet cannot work without a reachable hub; that is accepted by the owner.
- The tests that need devices shrink: the DuckDB and local-core gates (INK-66 G5, G5b, G6, G7) are dropped, and what remains is the channel,
  the token and the UI on a real device (INK-68, INK-55, INK-67).
- `profile.json` loses `home`. INK-69's layout code does not read it, so nothing in the built code changes.
- The cursor file may later move into the client store; until then both are valid and the client reads the file if the store has no row.
- A user who wanted to keep working on a train now needs the hub reachable (the desktop's private hub, a hub over a VPN, or Tailscale).
  Offline editing is a future decision (INK-63), not a loss of an existing feature: it was never built.

## Alternatives considered
- **Keep ADR 0065 with SQLite as the local core index (INK-66 Q6 option A):** still a second implementation of the domain on a device,
  offline writers and a handoff protocol, none of which the owner wants now.
- **DuckDB on the client for a read cache:** a big cgo engine for a handful of rows; rejected (decision 2).
- **No client store at all, files only:** works for the cursor and the connection list, but a file per concern grows without a schema
  or migration rule; SQLite gives one small, versioned store. It stays optional (decision 3).
- **Client stores events and replays them (an event-sourced client):** duplicates the hub's projections and the cursor logic of ADR 0069.
