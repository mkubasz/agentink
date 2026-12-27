---
status: proposed
date: 2026-12-27
---

# 0058 — The hub stays the single writer; shells are clients of a local or a remote hub

- **Spec:** [INK-55](../specs/INK-55-hub-and-shell-responsibilities-and-tablets.md) · **Builds on:** [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md), [ADR 0043](0043-named-profiles-per-os-user.md), [ADR 0055](0055-wails-is-the-default-desktop-application.md) · **Decided by:** pending the owner's Clarify answers

## Context
After ADR 0057 the shell owns the UI and its web server. The owner asked whether more should leave `agentinkd`
and wants macOS, iPad and Android tablets in the picture. The hub's work is stateful and uses host tools (git,
Rex, agent CLIs, Typst, the OCR worker, DuckDB through cgo). iPadOS does not let an app start helper
executables, and an Android tablet is a poor home for such a daemon. The hub has no login of its own
(ADR 0027) and `GET /v1/events` cannot resume after a gap.

## Decision
1. **The hub is the only writer and keeps all domain logic and host-tool work:** event log, projections,
   spec flow and workflows, missions, sandboxes, rendering, OCR, WebDAV, backup, outbox, Steward, Orders,
   Knowledge. Nothing in this list moves to a shell.
2. **A shell holds presentation and operating-system integration only:** UI hosting (ADR 0057), notifications
   from SSE events, file and folder pickers, deep links, connection profiles and credentials in the platform
   keychain. A shell never writes to the event log except through the hub API.
3. **A shell connects to a hub in one of two ways with the same UI:**
   - *Local* (Linux and macOS desktop): a private hub supervised by the shell, reached over `web.sock`.
   - *Remote* (tablets, or a desktop using another hub): `https://<hub>/` with a bearer token added by the
     shell's Go proxy. The token is kept in the keychain and never enters JavaScript.
4. **Tablets are remote-only clients.** No hub on a tablet.
5. **Remote access is narrow and authenticated.** The hub gains an opt-in TCP listener that requires a device
   token of a new `client` kind, serves only the restricted route set, never the socket-only routes, and
   relies on Tailscale or the ingress for TLS. Existing device-token rules apply (sha256 at rest, revocation).
6. **Events resume.** SSE frames get ids and the hub keeps a bounded replay window; clients reconnect with
   `Last-Event-ID`. (If the owner prefers refetch on resume, this item is dropped and the cost is recorded.)
7. **The tablet shell is chosen by a spike.** Wails mobile and the native wrapper in `mobile/` are compared first;
   Tauri mobile is the fallback; native UIs are rejected as a third and fourth UI (ADR 0061). The result of the spike is a new ADR; until then this ADR commits to the
   architecture, not to a framework.

Alternatives considered:
- *Embed the hub in the shell process.* Rejected: no crash isolation, a mission dies with the window,
  impossible on iOS, DuckDB and Typst would ship in every client.
- *A local replica or projections on the tablet.* Rejected: two writers or a replication protocol, for an
  offline use case nobody asked for. An answer outbox (INK-63) covers the real need.
- *A thin hub with client-side rules.* Rejected: rules must be identical for every client, and handwriting is
  untrusted data that is checked in one place.
- *mTLS or OIDC for remote auth.* Kept as options (INK-55 Q3); device tokens reuse what exists.

## Consequences
- Easier: one writer to reason about; the same UI on every platform; a tablet shell is small (UI, server,
  proxy, keychain); the Kubernetes hub gets a real client story after ADR 0046 removed the browser.
- Harder: a remote listener is a new attack surface (security.md gets rows for it before it ships); SSE ids
  touch every event producer's framing; mobile toolchains (Android SDK and NDK; Xcode on a Mac) enter the
  project, each needing its own ADR and acknowledgements entry when a dependency is adopted.
- Not decided: the tablet framework, the offline outbox shape, e-ink readers as clients of the same
  application (INK-55 Q5).
