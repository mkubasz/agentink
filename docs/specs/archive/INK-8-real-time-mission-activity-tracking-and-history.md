---
id: INK-8
title: Real-time mission activity tracking and history
step: done
status: done
mode: session
level: medium
branch: feat/inbox-withdraw-and-garrison-profiles
repo: agentink
vault: Tickets/INK-8-real-time-mission-activity-tracking-and-history
created: 2026-12-15
updated: 2026-12-16
tags: [spec/INK-8, step/done, branch/feat-inbox-withdraw-and-garrison-profiles, status/done]
---
<!-- spec-card -->

# INK-8 — Real-time mission activity tracking and history

## Summary
The owner launched agents from the hub and could not see what they were doing or had done: the hub knew only "alive / exited" from Rex every 3 s, and spec-flow wrote specs and Obsidian past the hub, on two clocks.
Hub-launched `claude`/`agy` missions and Scout expeditions now get a live, persistent activity timeline: masked tool input/output up to 256 KB, a working / waiting-for-permission / waiting-for-prompt / ended state with a "czeka" Inbox row, and "Usuń historię". The panel, the expedition panel and `agentink-cli mission show` all show it.
Spec-flow reports moves, levels and new specs through `ink … --origin flow`, agentink-service rescans `docs/specs/` every 2 s, and the hub writes local time. Out of scope: Allow/Deny from the hub, steering a running mission, terminal sessions, cost and tokens, and `APIRuntime` (INK-7).

## Shipped
- `769bd05` feat(agents): real-time mission activity tracking and history (INK-8)
- Local only: the branch `feat/inbox-withdraw-and-garrison-profiles` is not pushed and nothing deploys.
- CI: none yet (hook). Gate run locally at `769bd05` by qa on 2026-12-16; the live rows G2/G3 were run by the owner.

| # | Behaviour | Where | Command | Result |
| G1 | D1: payload Claude przez `agentink-cli hook` → wiersz osi czasu i powiadomienie ≤ 2 s | local | `go test ./cmd/agentink-cli/ -run '^TestHookClaudeProbeFixturesBuildTimeline$' -count=1` | ✅ 2026-12-16 @769bd05: PASS TestHookClaudeProbeFixturesBuildTimeline |
| G2 | D1/D3: misja `claude` z huba: start, prompt, narzędzie z wejściem i wynikiem, koniec tury z odpowiedzią, stan „czeka na prompt", koniec sesji | paid (owner) | `just smoke-mission-activity claude` (najpierw `just smoke-mission-activity fake`) | ✅ owner 10:45Z, misja 01M9Z73V…: state after the turn `awaiting_prompt`; `claude: 7 records, state ended: session_start prompt tool_start tool_end turn_end notification session_end` |
| G3 | D2: misja `agy`: start, prompt, narzędzie z wejściem i wynikiem, koniec tury (wg DP3) | paid (owner) | `just smoke-mission-activity agy` | ✅ owner 10:46Z, misja 01M9Z76M…: `agy: 5 records, state awaiting_prompt: session_start prompt tool_start tool_end turn_end` |
| G4 | D3: 4 stany, sygnały ustawiające i czyszczące, rekordy spóźnione bez wpływu; „czeka na zgodę" z payloadu `PermissionRequest` (stand-in: w trybie auto zgoda nie wystąpiła, 5a) | local | `go test ./internal/agents/domain/ -run '^TestActivityStateDecider' -count=1` | ✅ 3 PASS: TestActivityStateDeciderFollowsTheTable, …IgnoresLateRecords, …FoldAndTerminalOverride |
| G5b | D0b/D4: oś czasu wyprawy czytana przez `agentink-cli mission show <exp-id>` | local | `go test ./cmd/agentink-cli/ ./internal/agents/recordactivity/ -run 'TestMissionShowUnknownToMissionsReadsActivity|TestExpeditionTimelineReadable' -count=1` | ✅ 2 PASS: TestMissionShowUnknownToMissionsReadsActivity, TestExpeditionTimelineReadable |
| G5c | C6: ID z `../` albo spoza wzorca → 400, nic poza `<data>/activity` | local | `go test ./internal/agents/recordactivity/ -run '^TestActivityIDContainment$' -count=1` | ✅ PASS TestActivityIDContainment |
| G5 | D4: oś czasu po restarcie agentink-service, wynik 600 KB jako początek+koniec z rozmiarem, misja sprzed INK-8 = sam cykl życia, „Usuń historię" | local | `go test ./internal/agents/recordactivity/ ./internal/agents/deleteactivity/ -count=1` | ✅ 10 PASS, 0 FAIL (recordactivity + deleteactivity, m.in. TestMissionWithoutActivityReadsEmpty, TestDeleteRemovesFileAndLogsMilestone) |
| G6 | D4/DP4: przerwa „hub nie działał” widoczna na osi; hook przy leżącym agentink-service kończy się 0 bez zapisu | local | `go test ./internal/agents/recordactivity/ ./cmd/agentink-cli/ -run 'TestTimelineShowsHubDownGap|TestHookInkdDownExitsZero' -count=1` | ✅ 2 PASS: TestTimelineShowsHubDownGap, TestHookInkdDownExitsZero |
| G6b | D0b/DP6 B: panel wyprawy pokazuje oś czasu wyprawy, stan „zakończona” po `stopped` | local (qa, przeglądarka) | `go test ./internal/web/ -run '^TestScoutPanelLoadsMissionTimeline$' -count=1` (sprawdza tylko wpięcie zasobu) + `just e2e`, potem panel w przeglądarce (`agent-browser`), zrzut do `.data/qa/INK-8/` | ✅ test PASS; `just e2e` 3/3 PASS; przeglądarka (tymczasowy agentink-service :18091): wyprawa po `stop` → przycisk „Oś czasu”, stan `ended`, 4 wpisy; „Delete history” → plik usunięty, notka pustej osi; zrzuty `.data/qa/INK-8/G6b-*.png` |
| G7 | D0a: sesja bez ID misji nic nie wysyła | local | `go test ./cmd/agentink-cli/ -run '^TestHookWithoutMissionEnvSendsNothing$' -count=1` | ✅ PASS TestHookWithoutMissionEnvSendsNothing |
| G8 | D0b: start wyprawy przez scout launcher dostaje hook i ID | local | `go test ./internal/app/ -run '^TestScoutLaunchGetsActivityHooks$' -count=1` | ✅ PASS TestScoutLaunchGetsActivityHooks |
| G9 | Must not 1: zerowy `Config` — bez wstrzyknięcia, bez plików | local | `go test ./internal/app/ -run '^TestZeroConfigInjectsNoHooks$' -count=1` | ✅ PASS TestZeroConfigInjectsNoHooks |
| G10 | Must not 2: exit 0 ≤ 1 s przy agentink-service leżącym/zawieszonym, złym JSON, 5 MB, starej binarce | local | `go test ./cmd/agentink-cli/ ./internal/app/ -run 'TestHookAlwaysExitsZero' -count=1` | ✅ 2 PASS: TestHookAlwaysExitsZeroWithinOneSecond, …WithOldOrMissingBinary |
| G11 | Must not 4: każda klasa sekretu zamaskowana; brak sekretu w `events.jsonl`, `slog`, SSE | local | `go test ./internal/platform/redact/ ./internal/app/ -run 'TestRedactEachSecretClass|TestActivitySecretsNeverInEventLogOrSlog' -count=1` | ✅ 2 PASS: TestRedactEachSecretClass, TestActivitySecretsNeverInEventLogOrSlog |
| G12 | Must not 5: prompt wybudzenia bez historii | local | `go test ./internal/agents/deliveranswer/ -run '^TestWakePromptCarriesNoActivity$' -count=1` | ✅ PASS TestWakePromptCarriesNoActivity |
| G13 | Must not 6: 1000 rekordów → log rośnie tylko o zmiany stanu; główne SSE zachowuje `QuestionAsked`; panel bez `refreshAll` | local | `go test ./internal/app/ ./internal/web/ -run 'TestActivityStaysOutOfEventLogAndMainSSE|TestActivityDoesNotTriggerRefreshAll' -count=1` | ✅ 2 PASS: TestActivityStaysOutOfEventLogAndMainSSE, TestActivityDoesNotTriggerRefreshAll |
| G14b | DP5: `inbox_at` = `since`+60 s dla `awaiting_prompt`, `since` dla zgody, puste inaczej; panel ma timer na `inbox_at` (sprawdzenie w przeglądarce jak G6b) | local | `go test ./internal/agents/domain/ -run '^TestMissionInboxAt$' -count=1` | ✅ PASS TestMissionInboxAt; przeglądarka: misja probe w `awaiting_prompt`, `inbox_at` 10:38:25Z → o 10:38:33 „Inbox 1” bez przeładowania, wiersz „Agents waiting on you” z Focus/Timeline, bez Withdraw; po `mission stop` → „Inbox 0”; nowy rekord dopisany do otwartej osi na żywo; zrzut `G14b-inbox-waiting.png` |
| G14 | Must not 7: wpis „czeka" bez strony e-ink, bez Withdraw, znika przy końcu misji i po restarcie | local | `go test ./internal/web/ ./internal/agents/domain/ ./internal/pages/renderpage/ -run 'TestWaitingInboxRow|TestAwaitingClearedOnTerminalAndReplay|TestMissionStateChangedRendersNoPage' -count=1` | ✅ 3 PASS: TestWaitingInboxRow, TestAwaitingClearedOnTerminalAndReplay, TestMissionStateChangedRendersNoPage |
| G15 | D5: nowy plik specu na `GET /v1/specs` ≤ 5 s bez refreshu | local | `go test ./internal/specflow/watchspecs/ -run '^TestNewSpecListedWithinFiveSeconds$' -count=1` | ✅ PASS TestNewSpecListedWithinFiveSeconds |
| G16 | Must not 3: `agentink-cli` zwraca 1, 2, 3 albo przekracza termin po zapisie → zapis lokalny bez drugiej linii logu; `bump done doing` → lokalnie, `status: doing` zostaje; odmowa 409 → błąd bez zapisu | local | `bash .agents/skills/spec-flow/scripts/flow.test.sh && zsh .agents/skills/spec-flow/scripts/flow.test.sh` | ✅ bash i zsh: „flow.sh: all checks passed” ×2 |
| G16b | D6: prawdziwy `bin/agentink-service` na tymczasowym katalogu danych, zarejestrowana kopia repo: `bump` → `agentink-cli spec ls` od razu nowa kolumna, zdarzenie z `origin: flow`, kopista nic nie pisze; agentink-service z kopistą włączonym i nagrywającym stubem `AGENTINK_OBSIDIAN_BIN`, `flow.sh` z stubem `obsidian` na PATH i `SPEC_VAULT_DIR` w katalogu tymczasowym — prawdziwy vault `Manager` nietknięty (P6) | local | `just flow-ink-e2e` | ✅ `flow-ink-e2e: ZZ-1 in qa at once, origin flow in the event log, copier silent, vault written by flow.sh` |
| G17 | AQ2 A: zdarzenia `move`, `created`, `level` z `origin: flow` nie wywołują zapisu kopisty; z panelu — wywołują | local | `go test ./internal/specflow/obsidianbackup/ -run '^TestSkipsFlowOriginChanges$' -count=1` | ✅ PASS TestSkipsFlowOriginChanges |
| G15b | P9: odczyt zarchiwizowanego specu w trakcie skanu `watchspecs` bez zakleszczenia | local | `go test ./internal/specflow/watchspecs/ -run '^TestScanDoesNotDeadlockRefreshSpec$' -count=1 -timeout 30s` | ✅ PASS TestScanDoesNotDeadlockRefreshSpec |
| G11b | P8: `GET …/activity` i strumień na TCP z `--http-allow-any` → 403; na sockecie → 200 | local | `go test ./internal/app/ -run '^TestActivityReadGuardedOnTCP$' -count=1` | ✅ PASS TestActivityReadGuardedOnTCP |
| G18 | D7: linie logu specu i `_index` z huba w czasie lokalnym | local | `go test ./internal/specflow/... -run 'LocalClock' -count=1` | ✅ 2 PASS: TestLogLineUsesLocalClock, TestMoveLineUsesLocalClock |
| G19 | całość + schemat zdarzeń | local | `just contracts && just gate && just race && just e2e` | ✅ contracts 44 passed; gate rc=0 („provenance: clean”); race rc=0; e2e 3/3 PASS (z `TMPDIR=/private/tmp/…`; z `TMPDIR=/tmp/…` 2 FAIL także na `fa73390` — symlink `/tmp`, nie INK-8) |
| G20 | start misji przez Rex po zmianie komendy (darmowa próba) | live Rex | `just smoke-rex-rehearsal` | ✅ rc=0: misja probe `finished`, `exit_code: 0`, blok zamknięty |

## Decisions
- D1 (Q1) Whose sessions are tracked → B, only those the hub launches · [ADR 0016](../../adr/0016-mission-activity-hooks-and-per-mission-history.md)
- D2 (Q2, Q5) How much tool content → full input and output, masked, 256 KB per field, larger fields cut head+tail · ADR 0016 §1
- D3 (Q3, AQ5) State and Inbox → a state plus a "czeka" Inbox row: a prompt wait after 60 s, a permission wait at once · ADR 0016 §4–5
- D4 (Q4, AQ2) Spec-flow and the hub → skills go through `agentink-cli` and the hub rescans `docs/specs/`; `flow.sh` still writes the board, and the copier skips `origin: flow` · ADR 0016 §7
- D5 (Q6, AQ1) Where history lives → one file per mission until deleted by hand; only state changes go into `events.jsonl` · ADR 0016 §3
- D6 (AQ3) agy hooks → the hub writes `<cwd>/.agents/hooks.json`, excluded from git · ADR 0016 §2
- D7 (AQ4) agentink-service down → the record is lost and the timeline shows a gap; no spool (ADR 0005 stands) · ADR 0016 §6
- D8 (AQ6) Scout → the timeline is in the expedition panel as well, in this spec
- D9 (DQ2–DQ4) Redaction rules and the older-agentink-service fallback → ADR 0016 §1 and *Surfaces*

## Open
- Live smoke `turn_end` wait: it greps compact JSON and always waits 180 s → `docs/plans/dogfooding-hub.md` (INK-8 entry)
- `just e2e` with `TMPDIR=/tmp/…` on macOS: 2 FAIL (symlink, predates INK-8) → hook *Verification* already says to use `/private/tmp`
- Scout status does not refresh after a stop through the API until Refresh; timeline state labels are English beside a Polish header; Post House shows "clear" beside a waiting row → plan INK-8 entry
- Developer follow-ups: activitylog offset index / cached fold, foreign agy hooks-file warning, MarkHub orphans, delete nudge to other tabs, badge limit=50, redaction over-masking cases → plan INK-8 entry

Working notes: `git show 14bd314:docs/specs/INK-8-real-time-mission-activity-tracking-and-history.md` · vault `Tickets/INK-8-real-time-mission-activity-tracking-and-history/`

## Log
- 2026-12-15 23:06 — spec opened on `feat/inbox-withdraw-and-garrison-profiles`
- 2026-12-15 23:06 — level medium — owner: accepted the proposed medium level (new ADR, new event stream, UI + two agent CLIs)
- 2026-12-15 22:09 — scope: spec-flow skills through ink only (wrapper or hook), owner 2026-12-15
- 2026-12-15 23:10 — analyst started
- 2026-12-15 23:11 — level high — analyst: tripwires 1,3,5,6,8 fire (new agentink-cli hook/spec surfaces, mission token + tool payload secrets, durable activity log, 4+ areas, amends ADR 0012/0013)
- 2026-12-15 23:21 — note: the 22:09 line above is UTC from `agentink-cli spec log` (23:09 local); two clocks, see analyst Work › D7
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
- 2026-12-16 00:34 — 7 questions waiting on the user (agentink-service down: asked in chat, ## Clarify)
- 2026-12-16 00:39 — answered
- 2026-12-16 00:51 — architect done: ADR 0016 proposed, contract, 14 tasks/27 gate rows; AQ1–AQ7 answered (AQ6 B); precondition: scout committed first
- 2026-12-16 00:54 — 1 question waiting on the user: DQ1 build base (scout uncommitted)
- 2026-12-16 00:56 — answered: DQ1 C, scout committed c3cf6ed
- 2026-12-16 02:04 — 1 question waiting on the user (DQ2 redaction)
- 2026-12-16 08:09 — answered
- 2026-12-16 08:51 — 1 question waiting on the user (DQ3 closing redaction)
- 2026-12-16 09:06 — answered
- 2026-12-16 09:45 — 1 question waiting on the user (DQ4 closing the older-agentink-service line)
- 2026-12-16 09:46 — answered
- 2026-12-16 09:51 — developer done: 769bd05 feat(agents): real-time mission activity tracking and history (INK-8)
- 2026-12-16 10:31 — gate started
- 2026-12-16 10:40 — G2,G3 waiting on the user: just smoke-mission-activity claude / agy
- 2026-12-16 11:41 — level medium — owner: ustaw teraz na medium level bo za duzo jest
- 2026-12-16 11:47 — qa done: gate green
- 2026-12-16 11:48 — closed
