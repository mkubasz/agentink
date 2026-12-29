---
id: INK-70
title: Align main features to develop architecture and audit for bugs and improvements
step: done
status: done
mode: subagents
level: high
branch: feat/ink-70-align-main-to-develop-architecture
repo: agentink
vault: Tickets/INK-70-align-main-to-develop-architecture
created: 2026-12-29
updated: 2026-12-29
tags: [spec/INK-70, step/done, branch/feat-ink-70-align-main-to-develop-architecture, status/done]
---
<!-- spec-card -->

# INK-70 — Align main features to develop architecture and audit for bugs and improvements

## Summary
Adopted `gitlab/develop` (`9f8471f`) as the canonical modular, API-only, multi-profile architecture and adapted all unmerged `main` (`23c365d`) features (`INK-2` evidence-backed spec flow and Orders writer/judge improvement runs, `INK-2`/`INK-27` post-mortems, `INK-56` closure metadata) plus `4a435e6` (`INK-71` Inbox permission prompt queue & Rex keys) onto it. Fixed 5 baseline macOS failures (`B1`–`B5`) and 19 reachable correctness, security, and concurrency bugs (`A2`–`A20`, including `eventlog` safety, narrowed `RemoteHandler` guards, preview-only Wails `--steward-offline`, `A19` permission-queue serialization/key bounds/external UI hint, and `A20` macOS `filelock` `LOCK_UN`), and catalogued deferred `A1` Rust shells and Category B improvements in [`docs/architecture/develop-alignment-audit.md`](../../architecture/develop-alignment-audit.md).

## Shipped
- `1e2737e` docs(spec): add INK-70 architect plan, ADR 0076, and parallel build coordination
- `9129209` feat(platform): fix baseline macOS tests, eventlog safety, improve layout and INK-70 contracts (T1)
- `1b982a2` feat(hub): align INK-2, INK-71, UI, E2E and Category A fixes to develop architecture (T2-T10)
- `1a324c4` fix(filelock): issue LOCK_UN before closing fd to prevent macOS fork flock race (A20)
- `0007a84` docs(spec): record INK-70 QA gate G1-G17 green results on 1a324c4
- Local merge (Q1 A): `git merge -s ours main` recorded `main` (`23c365d`) as second parent, fast-forwarding local `main` and `develop` without pushing.
- CI: none configured yet; verified locally via `G1`–`G17` on `1a324c4` (2026-12-29).

| Behaviour | Where | Command | Result |
|---|---|---|---|
| G1 Branch retains `gitlab/develop` (`9f8471f`), removes `mobile/iosApp/`, leaves `bin/` uncommitted | local | `git merge-base --is-ancestor 9f8471f HEAD && test ! -d mobile/iosApp && test -z "$(git ls-files bin/)"` | ✅ `G1 PASS` |
| G2 Baseline macOS tests & lint pass (`B1`–`B5`) | local | `just test-one ./cmd/agentinkd TestRun_RemoteListenOffLoopbackWithoutAClientTokenRefusesToStart && just test-one ./cmd/agentinkd TestE2E_G11_OldLayoutStartsMigratedAndServesTheSameData && just test-one ./internal/platform/session TestSession_SlowDeviceGetsByeSlowConsumer && just lint` | ✅ 3 tests PASS, `golangci-lint` 0 issues, `ruff`/`mypy`/`web-check` clean |
| G3 Critical `eventlog` safety fixes (`A16`) | local | `go test -race -count=1 ./internal/platform/eventlog/...` | ✅ `ok internal/platform/eventlog (2.904s)` |
| G4 `specguard` runner/plan parser & `gitrepo` tree fingerprint | local | `just test-one ./internal/platform/specguard TestRun_Outcomes && just test-one ./internal/platform/specguard TestCheckPlan_TodaysTable && just test-one ./internal/platform/gitrepo TestReadTree_SameContentSameID` | ✅ all 3 tests & subtests PASS |
| G5 Modular `specflow` checks, plan acceptance, guarded moves & event-log waiver verification | local | `just test-one ./internal/specflow/movespec TestMoveSpec_PlanAccepted && just test-one ./internal/specflow/movespec TestMoveSpec_ChecksGuards && just test-one ./internal/specflow/recordcheck TestWaive_NeedsOwnersAnswer` | ✅ all 3 tests PASS |
| G6 Modular `orders/improve`, `steward/domain/cli` stdin/timeout & `ord-improve-judge` refusal | local | `go test -race -count=1 ./internal/orders/... ./internal/steward/domain/cli/...` | ✅ all 5 packages `ok` under `-race` |
| G7 `agentink-cli check` loop & `mcp` checkout-aware `move` | local | `go test -race -count=1 ./internal/cli/...` | ✅ all CLI packages `ok` under `-race` (5/5 after `A20`) |
| G8 Per-profile `ProfileRuntime` isolation, `busy()`, `ordersMayUseModels` on `web.sock`, restart & route goldens | local | `just test-one ./internal/app TestChecks_SurviveRestart && just test-one ./internal/app TestOwnerRoutes_WebOnly && just test-one ./internal/app TestRoutesScope_Golden && just test-one ./internal/app TestRoutes_Golden && just test-one ./internal/app TestNoHandJoinedDataDir && just test-one ./internal/platform/layout TestAgreesWithMigrationInventory` | ✅ all 6 tests PASS |
| G9 Security boundary: owner-only INK-2 routes & `A2` + 5 agent check `POST` routes guarded on `RemoteHandler` (Q5 A) | local | `just test-one ./internal/app TestOwnerRoutes_WebOnly && just test-one ./internal/app TestRemoteHandler_BlocksHostFSRoutes` | ✅ both tests PASS |
| G10 `4a435e6` (`INK-71`) permission queue + Rex keys, `A19` serialization/signal block/Scout bound under `-race` | local | `go test -race -count=1 ./internal/agents/... ./internal/scout/...` | ✅ all agents & scout packages `ok` under `-race` |
| G11 `desktop/ui` INK-2, `INK-71` external hint, `village.js` `showDirectoriesLeft`, CSP walk & `sse-types.golden` | local | `node --test desktop/ui/tests/*.test.mjs && go test -race -count=1 ./desktop/ui/...` | ✅ `463/463` JS tests PASS, `ok desktop/ui` under `-race` |
| G12 Independent `develop` Category A fixes (`A3`–`A14`, `A17`, Q6 A) under `-race` | local | `go test -race -count=1 ./desktop/shell/mcpdev ./desktop/shell/sessionclient ./desktop/shell/supervisor ./internal/agents/deliveranswer ./internal/platform/outbox ./internal/platform/tenancy ./internal/platform/session ./internal/platform/activation ./internal/platform/duckindex/indexbackup ./internal/backups/restore ./internal/sandboxes/domain` | ✅ all 11 packages `ok` under `-race` |
| G13 Shared JSON schemas & versioned integration events (`contracts/`, ADR 0053 Q4 A) | local | `just contracts` | ✅ Go `contracts` ok + `72 passed` pytest |
| G14 `spec-flow` guarded moves, `.agentink/workflow.json` `exempt`, `agentink-cli check plan INK-70` | local | `just flow-test && just build && ./.bin/cli/agentink-cli check plan INK-70` | ✅ `116 checks` bash & zsh, `10 tasks, 17 gate rows` |
| G15 ADRs (`0074`–`0076`, `README.md`, `0059`/`0060`), archived `INK-2`/`INK-56`/`INK-71`, audit & architecture docs | local | `test -f ... && ! grep -F -e 0035 -e 0036 ...` | ✅ `G15 PASS` |
| G16 Full gate (`test`, `lint`, `provenance`, `shell-crosscheck`, `flow-test`), full `-race`, full `e2e`, free `smoke-improve-rehearsal` | local | `just gate && just race && just e2e && just smoke-improve-rehearsal` | ✅ `just gate`, `just race`, `ok e2e (28.509s)`, stand-in `SHP-22` & judge rehearsal PASS |
| G17 Mobile KMP `HubClient.isLive()` Bearer auth fix (`A15`) | local | `just mobile-shared-test` | ✅ Gradle `BUILD SUCCESSFUL` (Android host + macOS arm64) |

## Decisions
- **Q1 — A:** Build on `feat/ink-70-align-main-to-develop-architecture` from `gitlab/develop` (`9f8471f`), record `main` (`23c365d`) via `git merge -s ours main`, fast-forward local `main` and `develop` (no `git push`).
- **Q2 — B:** Adapt `4a435e6` (inbox permission prompt queue + Rex keys) with `A19` fixes and archive as `INK-71`; leave `ead8a67` separate.
- **Q3 — A:** Fix all baseline (`B1`–`B5`) and Category A (`A2`–`A20`) bugs directly; record deferred `A1` and Category B improvements in [`develop-alignment-audit.md`](../../architecture/develop-alignment-audit.md).
- **Q4 — A:** Strict ADR 0053 event versioning (`SpecChanged` v2 across 5 emitters, `v1 -> v2` upcaster in `openProfileStores` before `CheckVersions()`, 6 frozen `v1` schemas) · [ADR 0076](../../adr/0076-align-evidence-and-improvement-to-multi-profile-hub.md).
- **Q5 — A:** Guard all 7 host-FS/transform routes + 5 agent check/review `POST` routes with `launchGuard` on `webMux` (`403` on `RemoteHandler`) · [ADR 0076](../../adr/0076-align-evidence-and-improvement-to-multi-profile-hub.md).
- **Q6 — A:** Pass `--steward-offline` in Wails `supervisor.Start` only when `preview == true` · [ADR 0076](../../adr/0076-align-evidence-and-improvement-to-multi-profile-hub.md).
- **Q7 — A:** Approve 10-task plan with sequential T1 + parallel Track A || Track B subagents + T10 integration.

## Open
- Deferred `A1` Rust desktop shells (`desktop/tauri`, `desktop/gpui` startup mismatch per `INK-54:60` & ADR 0055) → [`docs/architecture/develop-alignment-audit.md`](../../architecture/develop-alignment-audit.md) §4.1.
- `CLAUDE.md:106` remote name (`origin` vs `gitlab`) → [`docs/architecture/develop-alignment-audit.md`](../../architecture/develop-alignment-audit.md) §4.2.
- 8 Category B architectural improvements (declarative route guard registry, shared SSE event catalog, test harness consolidation, eventlog checkpoints, desktop shell convergence, mobile KMP client resilience, remote-host check receipts, package-size splits for the 5 `sizeExceptions` packages) → [`docs/architecture/develop-alignment-audit.md`](../../architecture/develop-alignment-audit.md) §5.
- Separate `~/.agentink` home-templates draft (`ead8a67`) → left untouched on its own branch per Q2 B.

Working notes: `git show 0007a84:docs/specs/INK-70-align-main-to-develop-architecture.md` · vault `Tickets/INK-70-align-main-to-develop-architecture/`

## Log
- 2026-12-29 17:20 — spec opened on `feat/ink-70-align-main-to-develop-architecture`
- 2026-12-29 17:20 — level high — spec: 6 tripwires fire (routes/schemas, eventlog/stores, tenancy scope gate, async improvement worker, >2 areas, ADR renumbering)
- 2026-12-29 17:20 — analyst started
- 2026-12-29 17:30 — 3 questions waiting on the owner
- 2026-12-29 17:38 — answered: Q1 A, Q2 B, Q3 A
- 2026-12-29 17:44 — analyst done: Q1 A, Q2 B, Q3 A settled; 2 critic passes closed
- 2026-12-29 18:06 — researcher done: 5 baseline failures, 19 reachable bugs, full adaptation map; 1 critic pass closed
- 2026-12-29 18:17 — 4 questions waiting on the owner
- 2026-12-29 18:26 — architect done: Q4-Q7 A settled, ADR 0076 proposed, 10-task plan written
- 2026-12-29 21:05 — developer done: 9129209 (T1), 1b982a2 (T2-T10), 1a324c4 (A20 filelock); 3 balanced review rounds clean
- 2026-12-29 21:20 — qa done: gate green (G1-G17 PASS on 1a324c4)
- 2026-12-29 21:22 — closed: ADR 0076 accepted, extra file removed, archived to docs/specs/archive/
