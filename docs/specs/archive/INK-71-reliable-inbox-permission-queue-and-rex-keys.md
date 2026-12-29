---
id: INK-71
title: Reliable Inbox permission queue and Rex key delivery
step: done
status: done
mode: session
level: light
branch: feat/ink-70-align-main-to-develop-architecture
repo: agentink
created: 2026-12-25
updated: 2026-12-29
tags: [spec/INK-71, step/done, status/done]
---
<!-- spec-card -->

# INK-71 — Reliable Inbox permission queue and Rex key delivery

## Summary
Keep `agy` (and other hook-observed agents') interactive terminal permission prompts clickable in Inbox even when multiple `BypassSandbox` commands fire in parallel, when an Inbox key click lands before `agy`'s auto-mode classifier displays the menu, or when a subagent awaits approval via `ctrl+k` / `alt+j`. Originally authored on branch `feat/ink-53-inbox-permissions` (`4a435e6`) and renumbered to `INK-71` (to avoid colliding with `develop`'s `INK-53`) when adapted and closed via [INK-70](../INK-70-align-main-to-develop-architecture.md) with audit fixes (`A19`).

## Shipped
- Original commit: `4a435e6` feat(inbox): keep every open permission prompt clickable (originally `INK-53`)
- Adapted onto `gitlab/develop` modular architecture in `INK-70` with `A19` fixes:
  1. Per-mission `sync.Mutex` serializing `dispatchmission.Handler.SendInput` with `recordactivity.Handler.publishState` so concurrent `PostToolUse` and Inbox clicks never race or resurrect stale `PendingPermissions`.
  2. Multi-modifier terminal-signal rejection (`ctrl+alt+c`, `ctrl+shift+z`, etc.) in `ValidateRexKey` and strict key validation on Scout `sendinput` (`internal/scout/manage/expeditions.go`).
  3. External hook sessions (`runtime_kind === 'external'`) excluded from Inbox quick-reply buttons and inline reply forms, displaying an external-terminal hint instead of `--enable-agent-launch`.
- Architecture: [`docs/architecture/agent-runtime-and-durable-workflows.md`](../../architecture/agent-runtime-and-durable-workflows.md)

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | Parallel permissions queue, `PostToolUse` removal, `SendInput` cooldown/rotation, `SendInput`/`publishState` serialization, clipped `BypassSandbox` | local | `go test -race -count=1 ./internal/agents/...` | ✅ PASS (verified in INK-70 G10) |
| G2 | `RexRuntime.SendKey` accepts `ctrl+k`/`alt+j`, blocks terminal signals (including multi-modifier chords), Scout key bound enforced | local | `go test -race -count=1 ./internal/agents/domain/ ./internal/scout/...` | ✅ PASS (verified in INK-70 G10) |
| G3 | Web Inbox / Missions / Zen rendering, external-session hint, & CSP invariants | local | `go test -race -count=1 ./desktop/ui/... && node --test desktop/ui/tests/*.test.mjs` | ✅ PASS (verified in INK-70 G11) |
| G4 | Full repository gate + binary build | local | `just gate && just build` | ✅ PASS (verified in INK-70 G16) |

## Decisions
- Q1 (`inbox-perm-r1`, 2026-12-25) — A: FIFO `PendingPermissions` queue on `ActivityState` / `MissionStateChanged` with non-destructive `SendInput` cooldown (`5s`).
- Q2 (`inbox-perm-r1`, 2026-12-25) — A: `ValidateRexKey` accepts profile-declared modified keys (`ctrl+k`, `alt+j`) while blocking terminal interrupt signals.
- Q2 (`INK-70`, 2026-12-29) — B: Include `4a435e6` in `INK-70` with `A19` race/key-validation/UI fixes, closed and archived as `INK-71`.

## Open
- None.

## Log
- 2026-12-25 — Spec opened from owner Inbox bug report (`UB-52` `01MAM6E73JDZVJKK8SM35K7FZC`); Q1=A and Q2=A confirmed in round `inbox-perm-r1`.
- 2026-12-25 — Implemented FIFO `PendingPermissions` queue, `DecideInputWaitTransition` + 5 s `PermissionAnswerCooldown`, `ValidateRexKey` (`ctrl+k`/`alt+j`), and web Inbox/Missions/Timeline/Zen hints (`4a435e6`).
- 2026-12-29 — Renumbered from `INK-53` to `INK-71`, adapted onto `gitlab/develop` architecture via `INK-70` with `A19` serialization, multi-modifier signal blocking, Scout key validation, and external-session UI hint fixes, and archived as `done`.
