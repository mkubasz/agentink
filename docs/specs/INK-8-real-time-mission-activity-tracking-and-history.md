---
id: INK-8
title: Real-time mission activity tracking and history
step: done
status: doing
mode: session
level: medium
branch: feat/inbox-withdraw-and-garrison-profiles
repo: agentink
vault: Tickets/INK-8-real-time-mission-activity-tracking-and-history
created: 2026-12-15
updated: 2026-12-16
tags: [spec/INK-8, step/done, branch/feat-inbox-withdraw-and-garrison-profiles, status/doing]
---
<!-- spec-card -->

# INK-8 — Real-time mission activity tracking and history

## Summary
Hub-launched agent missions and scouts get a live, persistent activity timeline (full masked tool I/O ≤ 256 KB, "waiting on you" state with an Inbox entry), and spec-flow keeps the hub in sync through `ink` plus `docs/specs/` polling. Owner answers 2026-12-15: 1B 2B 3A 4C 5A 6A.

## Plan
**Delivers:** none (no plan item; owner brief 2026-12-15) · **Built by:** one implementer, tasks in order (AQ7 A) · **Extra file:** contract — [INK-8-…contract.md](INK-8-real-time-mission-activity-tracking-and-history.contract.md) · **ADR:** [0016](../adr/0016-mission-activity-hooks-and-per-mission-history.md) proposed
**Mechanism:** `ink hook` sends each record once (≤ 800 ms) and never retries; inkd down → the record is lost and `hub_stopped`/`hub_started` markers show the gap (AQ4 A). State that outlives a request: `<data>/activity/<id>/activity.jsonl` (until "Usuń historię") and `MissionStateChanged` in the project log, from which the projection and `inbox_at` rebuild on replay; `watchmissions` stays the only source of the mission lifecycle. `flow.sh` falls back to its local write on exit 2/3/timeout; a hub refusal fails the `bump`.
**Precondition:** the scout work (ADR 0014/0015, `internal/scout/`, its hunks in `app.go`, `app.js`, `index.html`, `cli.go`, `web_test.go`) is committed by its own session; INK-8 branches from that commit. Without it: start from `main` without 6b, G5b, G6b, G8 and tell the owner.

- [x] 1. **Przebieg Claude end-to-end** (R1–R5, R7, R18, DP2 A) — `create` `cmd/ink/hook.go`, `cmd/ink/hook_test.go`, `cmd/ink/testdata/hooks/claude/*.json` (payloady z 5a po zamaskowaniu), `internal/agents/domain/observed_runtime.go`, `internal/agents/domain/observed_runtime_test.go`, `internal/agents/domain/activity.go`, `internal/agents/recordactivity/{command.go,handler.go,events.go,handler_test.go}`, `internal/platform/activitylog/{store.go,store_test.go}`, `internal/app/hooks.go`; `modify` `cmd/ink/cli.go`, `cmd/ink/mission.go`, `internal/app/app.go`, `internal/platform/api/types.go`, `internal/platform/client/client.go` — proved by `go test ./cmd/ink/ -run '^TestHookClaudeProbeFixturesBuildTimeline$' -count=1`.
- [x] 2. **Gwarancje adaptera** (R5, R6, R7, R9; Must not 2, D0a) — `modify` `cmd/ink/hook.go`, `cmd/ink/hook_test.go`, `internal/app/hooks.go`; `create` `internal/platform/textclip/{clip.go,clip_test.go}` — proved by `go test ./cmd/ink/ -run '^TestHookAlwaysExitsZeroWithinOneSecond$' -count=1`.
- [x] 3. **Maskowanie** (R8; Must not 4) — `create` `internal/platform/redact/{redact.go,redact_test.go}`; `modify` `cmd/ink/hook.go`, `internal/agents/recordactivity/handler.go`, `internal/agents/domain/observed_runtime.go`, `docs/architecture/security.md` — proved by `go test ./internal/platform/redact/ -run '^TestRedactEachSecretClass$' -count=1`.
- [x] 4. **Stan misji** (R10; D3) — `create` `internal/agents/domain/activity_decider.go`, `…_test.go`; `modify` `internal/agents/domain/missions.go`, `internal/agents/domain/observed_runtime.go` (jedna czysta funkcja doklejania flag dla `mission preview` i `Launch`, także bez `--` przy pustym prompcie, `profiles.go:317-329`, C14), `internal/platform/api/types.go`, `internal/platform/duckindex/duckindex.go`, `contracts/event.schema.json`, `contracts/examples/event/` (nowe pliki), `internal/agents/recordactivity/handler.go` — proved by `go test ./internal/agents/domain/ -run '^TestActivityStateDecider' -count=1`.
- [x] 5. **Wioska, lista, Inbox „czeka"** (R11, DP5; Q3 A, Must not 7) — `modify` `internal/agents/domain/missions.go` (`inbox_at`), `internal/platform/api/types.go`, `internal/web/assets/app.js`, `internal/web/assets/styles.css`, `internal/web/web_test.go` — proved by `go test ./internal/agents/domain/ -run '^TestMissionInboxAt' -count=1`.
- [x] 6. **Oś czasu w panelu + SSE osi + „Usuń historię"** (R12, R18; D4, Must not 6) — `create` `internal/web/assets/mission-timeline.js`, `internal/agents/deleteactivity/{command.go,handler.go,events.go,handler_test.go}`; `modify` `internal/web/assets/index.html`, `internal/web/assets/app.js`, `internal/app/app.go`, `internal/agents/recordactivity/handler.go` — proved by `go test ./internal/agents/deleteactivity/ -run '^TestDeleteRemovesFileAndLogsMilestone$' -count=1` (i G11b: odczyt za `LocalLaunchGuard`).
- [x] 6b. **Oś czasu w panelu wyprawy** (DP6 B; D0b) — warunek: scout zacommitowany; `modify` `internal/web/assets/scout.js`, `internal/web/assets/mission-timeline.js`, `internal/web/web_test.go` — proved by `go test ./internal/web/ -run '^TestScoutPanelLoadsMissionTimeline$' -count=1`.
- [x] 7. **inkd leży — przerwa** (AQ4 A) — `modify` `internal/agents/recordactivity/handler.go`, `internal/agents/domain/activity.go` (znaczniki `hub_stopped`/`hub_started`, R18), `internal/app/app.go` (`Close` i start), `internal/web/assets/mission-timeline.js` — proved by `go test ./internal/agents/recordactivity/ -run '^TestTimelineShowsHubDownGap$' -count=1`.
- [x] 8. **agy** (DP3; D2) — `modify` `internal/agents/domain/observed_runtime.go`, `internal/app/hooks.go`, `cmd/ink/hook.go`; `create` `cmd/ink/testdata/hooks/agy/*.json` — proved by `go test ./cmd/ink/ -run '^TestHookAgyProbeFixturesBuildTimeline$' -count=1`.
- [x] 9. **Spec-flow przez `ink`** (R13, R16, DP1; D6, Must not 3) — `create` `internal/specflow/registerspec/…`, `internal/specflow/setlevel/…`; `modify` `cmd/ink/spec.go`, `cmd/ink/cli.go`, `internal/specflow/movespec/handler.go`, `internal/specflow/domain/columns.go`, `internal/specflow/obsidianbackup/worker.go`, `internal/platform/api/types.go`, `internal/platform/client/client.go`, `internal/app/app.go`, `.agents/skills/spec-flow/scripts/flow.sh`, `.agents/skills/spec-flow/scripts/flow.test.sh`, `.agents/skills/spec-flow/commands/spec-new.md`, `.agents/skills/ink/SKILL.md` — proved by `bash .agents/skills/spec-flow/scripts/flow.test.sh && zsh .agents/skills/spec-flow/scripts/flow.test.sh`.
- [x] 10. **Polling `docs/specs/`** (R14; D5) — `create` `internal/specflow/watchspecs/{worker.go,worker_test.go}`; `modify` `internal/app/app.go`, `cmd/inkd/main.go`, `internal/web/assets/app.js` — proved by `go test ./internal/specflow/watchspecs/ -run '^TestNewSpecListedWithinFiveSeconds$' -count=1`.
- [x] 11. **Jeden zegar** (R15; D7) — `modify` `internal/specflow/movespec/handler.go`, `internal/specflow/logspec/handler.go`, `internal/specflow/obsidianbackup/worker.go` — proved by `go test ./internal/specflow/... -run 'LocalClock' -count=1`.
- [x] 12. **ADR i dokumenty** — `create` `docs/adr/0016-mission-activity-hooks-and-per-mission-history.md`; `modify` `docs/adr/README.md`, `docs/architecture/security.md`, `docs/architecture/agent-runtime-and-durable-workflows.md`, `.agents/skills/ink/SKILL.md` — proved by `just gate`.
- [x] 13. **Przepisy bramki** — `modify` `justfile` (`flow-ink-e2e`: tymczasowy inkd + kopia repo, jak `smoke-rex-agy` :207; `smoke-mission-activity <fake|claude|agy>`; `fake` = darmowa próba: fałszywy agent odtwarza payloady z testdata przez prawdziwe `ink hook`) — proved by `just smoke-mission-activity fake`.

**Verification (qa, 2026-12-16, @769bd05):** `just gate` rc=0, `just race` rc=0, `just e2e` 3/3 PASS; wyjścia w `.data/qa/INK-8/`.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | D1: payload Claude przez `ink hook` → wiersz osi czasu i powiadomienie ≤ 2 s | local | `go test ./cmd/ink/ -run '^TestHookClaudeProbeFixturesBuildTimeline$' -count=1` | ✅ 2026-12-16 @769bd05: PASS TestHookClaudeProbeFixturesBuildTimeline |
| G2 | D1/D3: misja `claude` z huba: start, prompt, narzędzie z wejściem i wynikiem, koniec tury z odpowiedzią, stan „czeka na prompt", koniec sesji | paid (owner) | `just smoke-mission-activity claude` (najpierw `just smoke-mission-activity fake`) | ✅ owner 10:45Z, misja 01M9Z73V…: state after the turn `awaiting_prompt`; `claude: 7 records, state ended: session_start prompt tool_start tool_end turn_end notification session_end` |
| G3 | D2: misja `agy`: start, prompt, narzędzie z wejściem i wynikiem, koniec tury (wg DP3) | paid (owner) | `just smoke-mission-activity agy` | ✅ owner 10:46Z, misja 01M9Z76M…: `agy: 5 records, state awaiting_prompt: session_start prompt tool_start tool_end turn_end` |
| G4 | D3: 4 stany, sygnały ustawiające i czyszczące, rekordy spóźnione bez wpływu; „czeka na zgodę" z payloadu `PermissionRequest` (stand-in: w trybie auto zgoda nie wystąpiła, 5a) | local | `go test ./internal/agents/domain/ -run '^TestActivityStateDecider' -count=1` | ✅ 3 PASS: TestActivityStateDeciderFollowsTheTable, …IgnoresLateRecords, …FoldAndTerminalOverride |
| G5b | D0b/D4: oś czasu wyprawy czytana przez `ink mission show <exp-id>` | local | `go test ./cmd/ink/ ./internal/agents/recordactivity/ -run 'TestMissionShowUnknownToMissionsReadsActivity|TestExpeditionTimelineReadable' -count=1` | ✅ 2 PASS: TestMissionShowUnknownToMissionsReadsActivity, TestExpeditionTimelineReadable |
| G5c | C6: ID z `../` albo spoza wzorca → 400, nic poza `<data>/activity` | local | `go test ./internal/agents/recordactivity/ -run '^TestActivityIDContainment$' -count=1` | ✅ PASS TestActivityIDContainment |
| G5 | D4: oś czasu po restarcie inkd, wynik 600 KB jako początek+koniec z rozmiarem, misja sprzed INK-8 = sam cykl życia, „Usuń historię" | local | `go test ./internal/agents/recordactivity/ ./internal/agents/deleteactivity/ -count=1` | ✅ 10 PASS, 0 FAIL (recordactivity + deleteactivity, m.in. TestMissionWithoutActivityReadsEmpty, TestDeleteRemovesFileAndLogsMilestone) |
| G6 | D4/DP4: przerwa „hub nie działał” widoczna na osi; hook przy leżącym inkd kończy się 0 bez zapisu | local | `go test ./internal/agents/recordactivity/ ./cmd/ink/ -run 'TestTimelineShowsHubDownGap|TestHookInkdDownExitsZero' -count=1` | ✅ 2 PASS: TestTimelineShowsHubDownGap, TestHookInkdDownExitsZero |
| G6b | D0b/DP6 B: panel wyprawy pokazuje oś czasu wyprawy, stan „zakończona” po `stopped` | local (qa, przeglądarka) | `go test ./internal/web/ -run '^TestScoutPanelLoadsMissionTimeline$' -count=1` (sprawdza tylko wpięcie zasobu) + `just e2e`, potem panel w przeglądarce (`agent-browser`), zrzut do `.data/qa/INK-8/` | ✅ test PASS; `just e2e` 3/3 PASS; przeglądarka (tymczasowy inkd :18091): wyprawa po `stop` → przycisk „Oś czasu”, stan `ended`, 4 wpisy; „Delete history” → plik usunięty, notka pustej osi; zrzuty `.data/qa/INK-8/G6b-*.png` |
| G7 | D0a: sesja bez ID misji nic nie wysyła | local | `go test ./cmd/ink/ -run '^TestHookWithoutMissionEnvSendsNothing$' -count=1` | ✅ PASS TestHookWithoutMissionEnvSendsNothing |
| G8 | D0b: start wyprawy przez scout launcher dostaje hook i ID | local | `go test ./internal/app/ -run '^TestScoutLaunchGetsActivityHooks$' -count=1` | ✅ PASS TestScoutLaunchGetsActivityHooks |
| G9 | Must not 1: zerowy `Config` — bez wstrzyknięcia, bez plików | local | `go test ./internal/app/ -run '^TestZeroConfigInjectsNoHooks$' -count=1` | ✅ PASS TestZeroConfigInjectsNoHooks |
| G10 | Must not 2: exit 0 ≤ 1 s przy inkd leżącym/zawieszonym, złym JSON, 5 MB, starej binarce | local | `go test ./cmd/ink/ ./internal/app/ -run 'TestHookAlwaysExitsZero' -count=1` | ✅ 2 PASS: TestHookAlwaysExitsZeroWithinOneSecond, …WithOldOrMissingBinary |
| G11 | Must not 4: każda klasa sekretu zamaskowana; brak sekretu w `events.jsonl`, `slog`, SSE | local | `go test ./internal/platform/redact/ ./internal/app/ -run 'TestRedactEachSecretClass|TestActivitySecretsNeverInEventLogOrSlog' -count=1` | ✅ 2 PASS: TestRedactEachSecretClass, TestActivitySecretsNeverInEventLogOrSlog |
| G12 | Must not 5: prompt wybudzenia bez historii | local | `go test ./internal/agents/deliveranswer/ -run '^TestWakePromptCarriesNoActivity$' -count=1` | ✅ PASS TestWakePromptCarriesNoActivity |
| G13 | Must not 6: 1000 rekordów → log rośnie tylko o zmiany stanu; główne SSE zachowuje `QuestionAsked`; panel bez `refreshAll` | local | `go test ./internal/app/ ./internal/web/ -run 'TestActivityStaysOutOfEventLogAndMainSSE|TestActivityDoesNotTriggerRefreshAll' -count=1` | ✅ 2 PASS: TestActivityStaysOutOfEventLogAndMainSSE, TestActivityDoesNotTriggerRefreshAll |
| G14b | DP5: `inbox_at` = `since`+60 s dla `awaiting_prompt`, `since` dla zgody, puste inaczej; panel ma timer na `inbox_at` (sprawdzenie w przeglądarce jak G6b) | local | `go test ./internal/agents/domain/ -run '^TestMissionInboxAt$' -count=1` | ✅ PASS TestMissionInboxAt; przeglądarka: misja probe w `awaiting_prompt`, `inbox_at` 10:38:25Z → o 10:38:33 „Inbox 1” bez przeładowania, wiersz „Agents waiting on you” z Focus/Timeline, bez Withdraw; po `mission stop` → „Inbox 0”; nowy rekord dopisany do otwartej osi na żywo; zrzut `G14b-inbox-waiting.png` |
| G14 | Must not 7: wpis „czeka" bez strony e-ink, bez Withdraw, znika przy końcu misji i po restarcie | local | `go test ./internal/web/ ./internal/agents/domain/ ./internal/pages/renderpage/ -run 'TestWaitingInboxRow|TestAwaitingClearedOnTerminalAndReplay|TestMissionStateChangedRendersNoPage' -count=1` | ✅ 3 PASS: TestWaitingInboxRow, TestAwaitingClearedOnTerminalAndReplay, TestMissionStateChangedRendersNoPage |
| G15 | D5: nowy plik specu na `GET /v1/specs` ≤ 5 s bez refreshu | local | `go test ./internal/specflow/watchspecs/ -run '^TestNewSpecListedWithinFiveSeconds$' -count=1` | ✅ PASS TestNewSpecListedWithinFiveSeconds |
| G16 | Must not 3: `ink` zwraca 1, 2, 3 albo przekracza termin po zapisie → zapis lokalny bez drugiej linii logu; `bump done doing` → lokalnie, `status: doing` zostaje; odmowa 409 → błąd bez zapisu | local | `bash .agents/skills/spec-flow/scripts/flow.test.sh && zsh .agents/skills/spec-flow/scripts/flow.test.sh` | ✅ bash i zsh: „flow.sh: all checks passed” ×2 |
| G16b | D6: prawdziwy `bin/inkd` na tymczasowym katalogu danych, zarejestrowana kopia repo: `bump` → `ink spec ls` od razu nowa kolumna, zdarzenie z `origin: flow`, kopista nic nie pisze; inkd z kopistą włączonym i nagrywającym stubem `AGENTINK_OBSIDIAN_BIN`, `flow.sh` z stubem `obsidian` na PATH i `SPEC_VAULT_DIR` w katalogu tymczasowym — prawdziwy vault `Manager` nietknięty (P6) | local | `just flow-ink-e2e` | ✅ `flow-ink-e2e: ZZ-1 in qa at once, origin flow in the event log, copier silent, vault written by flow.sh` |
| G17 | AQ2 A: zdarzenia `move`, `created`, `level` z `origin: flow` nie wywołują zapisu kopisty; z panelu — wywołują | local | `go test ./internal/specflow/obsidianbackup/ -run '^TestSkipsFlowOriginChanges$' -count=1` | ✅ PASS TestSkipsFlowOriginChanges |
| G15b | P9: odczyt zarchiwizowanego specu w trakcie skanu `watchspecs` bez zakleszczenia | local | `go test ./internal/specflow/watchspecs/ -run '^TestScanDoesNotDeadlockRefreshSpec$' -count=1 -timeout 30s` | ✅ PASS TestScanDoesNotDeadlockRefreshSpec |
| G11b | P8: `GET …/activity` i strumień na TCP z `--http-allow-any` → 403; na sockecie → 200 | local | `go test ./internal/app/ -run '^TestActivityReadGuardedOnTCP$' -count=1` | ✅ PASS TestActivityReadGuardedOnTCP |
| G18 | D7: linie logu specu i `_index` z huba w czasie lokalnym | local | `go test ./internal/specflow/... -run 'LocalClock' -count=1` | ✅ 2 PASS: TestLogLineUsesLocalClock, TestMoveLineUsesLocalClock |
| G19 | całość + schemat zdarzeń | local | `just contracts && just gate && just race && just e2e` | ✅ contracts 44 passed; gate rc=0 („provenance: clean”); race rc=0; e2e 3/3 PASS (z `TMPDIR=/private/tmp/…`; z `TMPDIR=/tmp/…` 2 FAIL także na `fa73390` — symlink `/tmp`, nie INK-8) |
| G20 | start misji przez Rex po zmianie komendy (darmowa próba) | live Rex | `just smoke-rex-rehearsal` | ✅ rc=0: misja probe `finished`, `exit_code: 0`, blok zamknięty |

## Log
- 2026-12-15 23:06 — spec opened on `feat/inbox-withdraw-and-garrison-profiles`
- 2026-12-15 23:06 — level medium — owner: accepted the proposed medium level (new ADR, new event stream, UI + two agent CLIs)
- 2026-12-15 22:09 — scope: spec-flow skills through ink only (wrapper or hook), owner 2026-12-15
- 2026-12-15 23:10 — analyst started
- 2026-12-15 23:11 — level high — analyst: tripwires 1,3,5,6,8 fire (new ink hook/spec surfaces, mission token + tool payload secrets, durable activity log, 4+ areas, amends ADR 0012/0013)
- 2026-12-15 23:21 — note: the 22:09 line above is UTC from `ink spec log` (23:09 local); two clocks, see analyst Work › D7
- 2026-12-15 23:21 — 4 questions waiting on the user (ink round ink8-analyst-r1)
- 2026-12-15 23:25 — answered
- 2026-12-15 23:32 — 2 questions waiting on the user (ink round ink8-analyst-r2)
- 2026-12-15 23:33 — answered
- 2026-12-15 23:33 — analyst done: why/what written, level high, owner answered 1B 2B 3A 4C 5A 6A
- 2026-12-15 23:33 — analyst done: live timeline for hub-launched missions + spec-flow via ink; level high
- 2026-12-15 23:36 — researcher started
- 2026-12-15 23:51 — 2 questions waiting on the user (RQ1 vault writer vs INK-2 contract, RQ2 live hook check)
- 2026-12-15 23:55 — RQ2 B: waiting on owner's live hook probe (claude + agy)
- 2026-12-16 00:04 — answered: RQ1 A, RQ2 B probe done
- 2026-12-16 00:11 — researcher done: RQ1 A, RQ2 B probe (claude --settings/--plugin-dir hooks fire; agy only .agents/hooks.json, no permission/end signal); B1 INK-2 lock/verification to the architect
- 2026-12-16 00:13 — architect started
- 2026-12-16 00:34 — 7 questions waiting on the user (inkd down: asked in chat, ## Clarify)
- 2026-12-16 00:39 — answered
- 2026-12-16 00:51 — architect done: ADR 0016 proposed, contract, 14 tasks/27 gate rows; AQ1–AQ7 answered (AQ6 B); precondition: scout committed first
- 2026-12-16 00:54 — 1 question waiting on the user: DQ1 build base (scout uncommitted)
- 2026-12-16 00:56 — answered: DQ1 C, scout committed c3cf6ed
- 2026-12-16 02:04 — 1 question waiting on the user (DQ2 redaction)
- 2026-12-16 08:09 — answered
- 2026-12-16 08:51 — 1 question waiting on the user (DQ3 closing redaction)
- 2026-12-16 09:06 — answered
- 2026-12-16 09:45 — 1 question waiting on the user (DQ4 closing the older-inkd line)
- 2026-12-16 09:46 — answered
- 2026-12-16 09:51 — developer done: 769bd05 feat(agents): real-time mission activity tracking and history (INK-8)
- 2026-12-16 10:31 — gate started
- 2026-12-16 10:40 — G2,G3 waiting on the user: just smoke-mission-activity claude / agy
- 2026-12-16 11:41 — level medium — owner: ustaw teraz na medium level bo za duzo jest
- 2026-12-16 11:47 — qa done: gate green
