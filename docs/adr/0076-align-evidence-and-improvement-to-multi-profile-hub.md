# 0076 — Align INK-2 evidence, improvement runs, and remote/desktop boundaries to the multi-profile hub

- **Status:** accepted (2026-12-29, verified by INK-70 gate G1–G17 on `1a324c4`)
- **Date:** 2026-12-29
- **Spec:** [INK-70](../specs/archive/INK-70-align-main-to-develop-architecture.md) · **Decision points:** Q4, Q5, Q6
- **Builds on:** [ADR 0052](0052-context-modules-and-transport-per-context.md), [ADR 0053](0053-versioned-integration-events-outbox-and-process-managers.md), [ADR 0055](0055-wails-is-the-default-desktop-application.md), [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md), [ADR 0068](0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md), [ADR 0070](0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md), [ADR 0074](0074-checks-run-in-the-checkout-results-live-in-the-hub.md), [ADR 0075](0075-improvement-runs-with-a-writer-and-a-judge.md)

## Context
Reconciling `main` (`23c365d`, shipping `INK-2` evidence-backed spec flow and Orders improvement runs) onto `gitlab/develop` (`9f8471f`, modular multi-profile API-only hub) surfaced three architectural choices that are expensive to reverse once stored logs, remote clients, or desktop launches depend on them:
1. `contracts/events/specflow/v1/spec-changed.schema.json:5,18,60-66` freezes `SpecChanged` at v1 with `additionalProperties: false` and `action.enum` without `"edit"`, whereas `INK-2` adds `checked`, `was_done`, `"edit"`, and six new event types (`CheckRecorded`, `CheckWaiverAsked` consumed cross-context by `orders/domain/cases.go`, `SpecPlanAccepted`, `SpecDoneAccepted`, `ReviewRoundRecorded`, `ProposalDecided`).
2. `internal/app/app.go:708,729,732,780-793` mounts 7 existing host-FS mutating / transform routes (`POST /v1/projects`, `/v1/workflows/transform-prompt`, `/v1/projects/{slug}/specs*`, `/v1/workspace/refresh`) on `webMux` without `launchGuard`, exposing them to remote `client` bearer tokens (`RemoteHandler`), and `INK-2` adds 5 agent-facing check/review `POST` routes (`.../checks/{row}/results`, `.../waiver`, `.../checks/plan`, `.../checks/ready`, `.../review-rounds`).
3. `desktop/wails/cmd/agentink/main.go:52-65` invokes `desktop/shell/supervisor/supervisor.go:55-59` unconditionally for both normal and `--preview` launches, and `supervisor.Start` hardcodes `--steward-offline`, leaving Steward AI and `INK-2` Orders improvement runs permanently disabled in the default Wails desktop app.
4. `main`'s accepted ADRs `0035` and `0036` collided with `gitlab/develop`'s sandbox ADRs `0035` and `0036` and are renumbered to `0074` and `0075`.

## Decision
1. **Strict ADR 0053 event versioning (Q4 A):** bump `SpecChanged` to `schema_version: 2` (`contracts/events/specflow/v2/spec-changed.schema.json`) across all five emitters (`movespec`, `editspec`, `logspec`, `setlevel`, `registerspec`), register a pure `v1 -> v2` upcaster on `events.Upcasters()` inside `openProfileStores` (`internal/app/profile.go`) before `events.CheckVersions()`, keep `v1/spec-changed.schema.json` and existing logs untouched, and add frozen `v1` schemas (`contracts/events/specflow/v1/`, `contracts/events/orders/v1/proposal-decided.schema.json`) plus golden-file tests for all six `INK-2` event types.
2. **Narrow `RemoteHandler` boundary (Q5 A):** wrap all 7 existing host-FS/transform routes (`POST /v1/projects`, `POST /v1/workflows/transform-prompt`, `POST /v1/projects/{slug}/specs`, `/move`, `/log`, `/level`, `POST /v1/workspace/refresh`) AND `INK-2`'s 5 agent-facing check/review `POST` routes behind `launchGuard` on `webMux`. All 12 routes remain fully usable on `ShellHandler` (`web.sock`), loopback `WebHandler`, and the local agent Unix socket (`a.mux`), while returning `403 Forbidden` on `RemoteHandler`. Owner-only `INK-2` routes (`POST .../checks/{row}/pass` and all 9 `/v1/improve/*` routes) stay `webMux`-only behind `launchGuard` (`404` on agent socket, `403` on `RemoteHandler`).
3. **Preview-only `--steward-offline` in Wails supervisor (Q6 A):** pass `--steward-offline` from `desktop/shell/supervisor` only when `preview == true`; normal Wails launches start the private `agentinkd` without `--steward-offline`, and `ordersMayUseModels()` / `scoutSandboxRunner()` treat `cfg.WebSocketPath != ""` equivalently to active `HTTPListen`.
4. **ADR renumbering:** `main`'s `INK-2` ADRs live at `0074` (`checks-run-in-the-checkout-results-live-in-the-hub.md`) and `0075` (`improvement-runs-with-a-writer-and-a-judge.md`), superseding `0010` and amending `0020` respectively.

## Alternatives
- **Amend frozen `v1/spec-changed.schema.json` in place (Q4 B)** or split `"edit"` into `SpecEdited` (Q4 C): rejected because B breaks ADR 0053's v1 freeze and C requires rewriting verified `INK-2` check/edit logic.
- **Leave `/specs/*` or all 7 `A2` routes open on `RemoteHandler` (Q5 B/C):** rejected because remote `client` tokens should not register arbitrary host paths or rewrite host repository files without dedicated remote authorization.
- **Keep `--steward-offline` hardcoded in Wails (Q6 B)** or drop it even for `--preview` (Q6 C): rejected because B leaves `INK-2` improvement runs unusable in the default desktop app while C breaks preview isolation.

## Consequences
- Existing v1 event logs replay seamlessly into v2 via `openProfileStores` upcasters with zero migration rewrites; `Store.ReplayProject` ensures `improveSources.Cases` also honors upcasters.
- `RemoteHandler` cannot mutate host filesystem paths or forge check/review evidence; future tablet Kanban moves will require explicit scoped remote capability design.
- Normal Wails launches can run Steward AI and Orders improvement runs over `web.sock`, while `--preview` stays safely offline.
- `internal/projects/module`, `internal/specflow/module`, `internal/orders/domain`, `internal/app`, `desktop/shell/supervisor`, and `contracts/` carry regression and golden tests proving every clause above.
