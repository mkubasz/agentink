---
id: INK-2
title: Evidence-backed spec flow
step: qa
status: blocked
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-2-evidence-backed-spec-flow
created: 2026-11-03
updated: 2026-12-25
tags: [spec/INK-2, step/qa, branch/agentink-01MAKPJQDTSX9FTZZHD7103KF6, status/blocked]
---
<!-- spec-card -->

# INK-2 — Evidence-backed spec flow

## Summary
A stage is reported ready only on current results: checks run through `ink`, and the hub keeps each result with a fingerprint of the code. In Orders, an agent that did not write a spec or a prompt judges it on cases from the owner's own decisions and proposes changes with a reason; the owner accepts or rejects each one, and sees before and after. A report after the close says what the review caught and what it missed.

## Plan

**Delivers:** none in the base plans; the owner's direct request of 2026-12-24 · **Built by:** one implementer (D24) and a fresh reviewer · **Extra file:** [contract](INK-2-evidence-backed-spec-flow.contract.md) · **ADR:** [0035](../adr/0035-checks-run-in-the-checkout-results-live-in-the-hub.md) and [0036](../adr/0036-improvement-runs-with-a-writer-and-a-judge.md), proposed

**Mechanism:** the latest result of a row is a projection of the event log, so it survives a restart. Whether it is current is computed when somebody asks, from the content of the checkout; only the plan at Developer and the states at Done are stored as accepted. An improvement run outlives its request, its file is the only record, and a run cut by a restart is marked interrupted.

The plan of November 2026 (P1–P7) was replaced on 2026-12-24 (D12, D23). It is in Git history and in `history.md` of the ticket folder. Files per task are in the architect's note; the parts are drawn in [spec-evidence-and-improvement](../architecture/spec-evidence-and-improvement.md).

### Tasks

Part 1, evidence, goes to `main` first (D23). Part 2, improvement, is built under its guard. Every test is seen red before it is green.

- [x] 1. The loop once, end to end: `ink check run` records a row, `ink check status` says confirmed, a code edit makes it stale — D3, D12 · proved by `just test-one ./cmd/ink TestCheckLoop_RunRecordStale`
- [x] 2. Honest outcomes: no test matched, skipped, missing tool, interrupted, code changed during the run, long output, a secret in it, a row that is not local — D3, D4 · proved by `just test-one ./internal/platform/specguard TestRun_Outcomes`
- [x] 3. The plan check on today's table; a one-row fix passes; the JSON reader goes — D2 · proved by `just test-one ./internal/platform/specguard TestCheckPlan_TodaysTable`
- [x] 4. The guards: accepted plan, what each move asks, the folder, the acceptance at Done, a refusal with changed files and the fix — D2, D3, D5, D17, D18 · proved by `just test-one ./internal/specflow/movespec TestMoveSpec_ChecksGuards`, `just test-one ./internal/specflow/movespec TestMoveSpec_PlanAccepted`, `just test-one ./internal/specflow/movespec TestMoveSpec_FreeAsBefore`, `just test-one ./internal/app TestChecks_SurviveRestart`
- [x] 5. Waiver, what was seen with its evidence, the owner's pass — D4 · proved by `just test-one ./internal/specflow/recordcheck TestWaive_NeedsOwnersAnswer`, `just test-one ./internal/specflow/recordcheck TestSeen_NeedsEvidence`, `just test-one ./internal/app TestOwnerRoutes_WebOnly`
- [x] 6. The flow asks before it moves: `bump`, the briefs with `bump` before `move_card`, the close in its real order, `flow-test` in `just gate` — D3, D12 · proved by `just flow-test`
- [x] 7. The panel shows every row with state, basis and folder, the owner's pass with a reason, *caught* and *unsteady*; `just qa-checks` — D4, D12 · proved by `node --test internal/web/tests/spec-checks.test.mjs`
- [x] 8. Review rounds and the report; part 1 as an e2e scenario — D16, D22 · proved by `just test-one ./internal/specflow/domain TestReviewReport_CaughtAndMissed`, `just e2e`
- [x] 9. Switched on in agentink after the owner restarts `inkd` on part 1; this plan accepted for part 2 — D5, D23 · proved by `just test-one ./internal/specflow/domain TestAgentinkWorkflow_GuardsAndFreeMoves`
- [x] 10. Cases from the owner's decisions, held back by spec; extra rounds per actor — D14 · proved by `just test-one ./internal/orders/domain TestCases_KindsAndHoldBack`, `just test-one ./internal/orders/domain TestRounds_ByActor`
- [x] 11. A run with two models: before, proposals each with its small test, after; interrupted after a restart; dropped proposals named — D13, D15 · proved by `just test-one ./internal/orders/improve TestImprove_RunWithTwoModels`, `just test-one ./internal/orders/improve TestImprove_ProposalsTestedOrDropped`
- [x] 12. Golden tests are run; the old run goes; the judge's Order, its instructions and its check on held-back cases — D13, D14, D25 · proved by `just test-one ./internal/orders/improve TestImprove_GoldenTestsAreRun`, `just test-one ./internal/orders/improve TestImprove_JudgeCarriesInstructions`
- [x] 13. Accept and reject one by one, written only to the text the run read — D15, D20 · proved by `just test-one ./internal/orders/improve TestImprove_DecideAndApply`, `just test-one ./internal/specflow/editspec TestEditSpec_OnlyWhatWasAccepted`
- [x] 14. The panel for it: start dialog, the map with what a change affects and why, the numbers in a line, the strategy in Settings — D15, D19, D21 · proved by `node --test internal/web/tests/orders-improve.test.mjs`, `just test-one ./internal/orders/improve TestImprove_StrategyFromSettings`
- [x] 15. The owner's live recipe with a free rehearsal, `just qa-improve`, and the e2e scenario of part 2 — D13, D14, D15 · proved by `just e2e`, `just smoke-improve-rehearsal`

### Gate

G1–G14, G23–G25 and G27 are part 1's gate. Part 2 runs them again with the rest. What G11 says of runs and the judge's Order, and G25's improvement, comes with part 2. The steps of the rows done by hand are in the contract, section 14.

**Verification:** `just gate` exit 0 at `da1518d` on 2026-12-25, `ink check status INK-2` calls it confirmed at `459e78c` (only `docs/` changed between them). Rows without a date ran at `da1518d` through `ink check run`.

**Left: G26, paid, the owner starts it.** Everything else is ✅.

1. In any terminal: `cd ~/Projects/agentink/.agentink/worktrees/01MAKPJQDTSX9FTZZHD7103KF6 && just smoke-improve-live`. It lists what goes out and asks for `yes`. By the free rehearsal of 2026-12-25 that is this spec with its contract, 59 decisions, and the kept-back questions without their answers; Opus writes and Sonnet judges, both at Anthropic; 8 calls, 16 at most. It accepts nothing and keeps its output in `.data/qa/INK-2/smoke-improve-live-<date>.txt`.
2. It passes when it ends with proposals, their reasons, the counts before and after, and the judge's hits beside "always the recommended". A judge weaker than that rule does not fail the row.
3. In the panel, INK-2's checks, G26: "It works" or "It does not", with a sentence. An agent cannot record this row.
4. In a new session in the same worktree: `/spec INK-2`. qa reads the output, fills G26 and ends; close is the run after it.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | A result is recorded, is current, and goes stale after a code edit | local | `just test-one ./cmd/ink TestCheckLoop_RunRecordStale` | ✅ `TestCheckLoop_RunRecordStale` passes (2.95 s, `cmd/ink`) |
| G2 | No matching test, a skip (through `just test-one` too), a missing tool, an interruption or a change during the run is never a pass; a secret is not stored | local | `just test-one ./internal/platform/specguard TestRun_Outcomes` | ✅ `TestRun_Outcomes` passes (1.5 s, `specguard`) |
| G3 | A plan with a gap is refused by name; a one-row fix passes | local | `just test-one ./internal/platform/specguard TestCheckPlan_TodaysTable` | ✅ `TestCheckPlan_TodaysTable` passes (0.1 s, `specguard`) |
| G4 | INK-2's own plan passes the check | local | `just build && ./bin/ink check plan INK-2` | ✅ "the plan of INK-2 is complete: 15 tasks, 29 gate rows" |
| G5 | A plan with a gap does not enter Developer; a complete one does and is stored; an edited row is not run, a removed one is refused, also by `--accept` | local | `just test-one ./internal/specflow/movespec TestMoveSpec_PlanAccepted` | ✅ `TestMoveSpec_PlanAccepted` passes (1.69 s, `movespec`) |
| G6 | QA asks for ticked tasks and the gate, Done for every row; a refusal names the changed files and the fix | local | `just test-one ./internal/specflow/movespec TestMoveSpec_ChecksGuards` | ✅ `TestMoveSpec_ChecksGuards` passes (5.06 s, `movespec`) |
| G7 | A project without guards, a spec listed as begun before, `qa → developer` and `qa blocked` move as today; any other spec without an accepted plan does not reach QA | local | `just test-one ./internal/specflow/movespec TestMoveSpec_FreeAsBefore` | ✅ `TestMoveSpec_FreeAsBefore` passes (0.68 s, `movespec`) |
| G8 | A waiver needs the owner's waiving answer to a question about that row; "no", or an answer to another question, is refused | local | `just test-one ./internal/specflow/recordcheck TestWaive_NeedsOwnersAnswer` | ✅ `TestWaive_NeedsOwnersAnswer` passes (2.73 s, `recordcheck`) |
| G9 | The flow asks before Developer, QA and Done, stops when `inkd` is silent, from a worktree too, a refused move leaves the card and the summary as they were, and a close in its real order passes, in bash and zsh | local | `just flow-test` | ✅ "flow-test: 116 checks in bash, 116 in zsh" |
| G10 | After a restart the states are the same, and a closed spec keeps the states it closed with | local | `just test-one ./internal/app TestChecks_SurviveRestart` | ✅ `TestChecks_SurviveRestart` passes (2.84 s, `app`) |
| G11 | The owner's pass, a run's start, accept, reject and the strategy do not exist on the socket, and it cannot write the judge's Order | local | `just test-one ./internal/app TestOwnerRoutes_WebOnly` | ✅ `TestOwnerRoutes_WebOnly` passes (2.3 s, `app`) |
| G12 | The panel shows every row's state and basis; the owner passes a stale one with a reason | browser, isolated hub | by hand, steps in the contract | ✅ all 5 steps, 2026-12-25: 4 states with basis and folder; an empty reason refused; the owner's word kept over a reload; refused after `hours.txt` changed |
| G13 | The report says what the review caught, how much of it was right, and what came out after it | local | `just test-one ./internal/specflow/domain TestReviewReport_CaughtAndMissed` | ✅ `TestReviewReport_CaughtAndMissed` passes (0.5 s, `specflow/domain`) |
| G14 | The report is visible on a closed spec | browser, isolated hub | by hand, steps in the contract | ✅ both steps, 2026-12-25: SHP-19 shows 2 rounds, right 3, wrong 1, missed G2 and G3; SHP-20 says that no round was handed over |
| G15 | Cases keep their six kinds, a new answer joins the next run, a held-back spec never reaches the judge | local | `just test-one ./internal/orders/domain TestCases_KindsAndHoldBack` | ✅ `TestCases_KindsAndHoldBack` passes (0.1 s, `orders/domain`) |
| G16 | Extra rounds are counted per actor | local | `just test-one ./internal/orders/domain TestRounds_ByActor` | ✅ `TestRounds_ByActor` passes (0.1 s, `orders/domain`) |
| G17 | One model writes, another judges, before and after; a restart leaves the run interrupted; no model, no score | local | `just test-one ./internal/orders/improve TestImprove_RunWithTwoModels` | ✅ `TestImprove_RunWithTwoModels` passes (0.05 s, `orders/improve`) |
| G18 | Golden tests are run, not declared | local | `just test-one ./internal/orders/improve TestImprove_GoldenTestsAreRun` | ✅ `TestImprove_GoldenTestsAreRun` passes (0.19 s, `orders/improve`) |
| G19 | An accepted instruction is in the judge's next prompt | local | `just test-one ./internal/orders/improve TestImprove_JudgeCarriesInstructions` | ✅ `TestImprove_JudgeCarriesInstructions` passes (0.10 s, `orders/improve`) |
| G20 | Each proposal has its reason and its small test; one with no reason, an unknown case or a text not found once is dropped and named | local | `just test-one ./internal/orders/improve TestImprove_ProposalsTestedOrDropped` | ✅ `TestImprove_ProposalsTestedOrDropped` passes (0.4 s, `orders/improve`) |
| G21 | One accepted and one rejected change give a text with the first only; a changed text is refused | local | `just test-one ./internal/orders/improve TestImprove_DecideAndApply` | ✅ `TestImprove_DecideAndApply` passes (0.06 s, `orders/improve`) |
| G22 | The owner picks a strategy in Settings, starts a run on a spec, sees who writes, who judges, which companies get the text and the extra rounds, reads each reason and the map with what a change affects, accepts one, rejects one | browser, isolated hub with stand-ins for `claude` and `pi` | by hand, steps in the contract | ✅ all 8 steps, 2026-12-25: 3 changes, 0 of 2 before and 2 of 2 after, 1 dropped with its reason; one accepted, one refused, the third refused by the hub after an edit by hand |
| G23 | Everything builds, tests and lints | local | `just gate` | ✅ exit 0: tests, lint, web-check, "provenance: clean", flow-test |
| G24 | No data race | local | `just race` | ✅ exit 0, every package ok |
| G25 | The whole product loop still runs, with evidence, and after part 2 with an improvement | local | `just e2e` | ✅ `e2e` ok in 28.0 s |
| G26 | A real run on INK-2's own spec, and the judge's hits on held-back cases beside "always the recommended" | paid, the owner starts it | `just smoke-improve-live` | — |
| G27 | A browser or by-hand result needs its evidence, and an agent cannot record a row whose place the owner starts | local | `just test-one ./internal/specflow/recordcheck TestSeen_NeedsEvidence` | ✅ `TestSeen_NeedsEvidence` passes (3.33 s, `recordcheck`) |
| G28 | The strategy chosen in Settings survives a restart and is what the next run starts with; without a choice it is Opus and Sonnet | local | `just test-one ./internal/orders/improve TestImprove_StrategyFromSettings` | ✅ `TestImprove_StrategyFromSettings` passes (0.07 s, `orders/improve`) |
| G29 | An accepted change reaches the file only on the text the run read, never the four protected parts, with one log line | local | `just test-one ./internal/specflow/editspec TestEditSpec_OnlyWhatWasAccepted` | ✅ `TestEditSpec_OnlyWhatWasAccepted` passes (0.16 s, `editspec`) |

G26 passes when the run ends with proposals, reasons and both counts on the screen. A judge below "always the recommended" does not fail the row; the panel says so and the owner decides.

## Clarify

Najpierw cel: chcemy, żebyś mógł podejmować decyzje o pracy agentów bez odgadywania ich technicznego języka. Poprawę sposobu wyjaśniania wprowadzamy już na Twoje polecenie. Poniższe wybory dotyczą osobno tego, jakie dodatkowe kontrole warto zbudować. **Wszystkie Q1–Q15 mają odpowiedzi (Q11–Q15 z 2026-12-24 na końcu tej sekcji; Q11 zmienia Q5). Q1–Q4=A; wybory projektowe: Q5=B, Q6=A, Q7=A, Q8=A. Odpowiedzi i daty są przy pytaniach; historyczne alternatywy pozostają dla uzasadnienia decyzji.**

Wspólny przykład to AgentInk: agent ma dodać obsługę notatki z czytnika, a Ty chcesz wiedzieć, co rzeczywiście działa. Scenki poniżej są ilustracjami, nie raportem wykrytych błędów. Nie musisz wybierać plików, narzędzi ani formatu danych.

### Q1. Czy agent ma wykazać, że sprawdził obecną wersję, zanim zgłosi etap jako gotowy?

**Dlaczego pytamy.** Sam komunikat „testy przeszły” nie mówi, czy dotyczy ostatniej zmiany. Jeśli musisz to za każdym razem sprawdzać osobiście, część korzyści z automatyzacji znika.

**Przykład i propozycja.** Wyobraźmy sobie, że test odbioru notatki przeszedł. Agent potem zmienił obsługę pliku, ale nadal powołuje się na wcześniejszy wynik. Proponuję, żeby narzędzie nie pozwoliło zgłosić tej części jako gotowej, dopóki wymagane testy nie zostaną wykonane dla aktualnego kodu. Tak samo po przerwie w pracy.

- A. **Wymagać aktualnych wyników przed zgłoszeniem gotowości** (recommended). Zyskujesz mniej ręcznego sprawdzania takich deklaracji. Koszt: trzeba zbudować i utrzymywać tę kontrolę oraz ponawiać wymagane testy po zmianach. To nie gwarantuje, że same testy wykrywają wszystkie błędy.
- B. **Pozostać przy kontroli agenta i osoby lub agenta sprawdzającego pracę.** Mniej narzędzi do utrzymania; sensowne przy małych zmianach. Ryzyko: aktualność wyników nadal zależy od dyscypliny, a nie od blokady w narzędziu.

Ta kontrola nie uruchamia za Ciebie prób na urządzeniu ani płatnego OCR. Agent może przekazać lokalnie sprawdzoną pracę do odbioru, jasno oznaczając, na co jeszcze czeka.

**Answer:** A — owner, 2026-11-03: "q3 A Q1 A Q4 A".

### Q2. Czy przed rozpoczęciem pracy sprawdzać, czy plan jest kompletny i spójny?

**Dlaczego pytamy.** Nawet gdy cel jest jasny, plan może pomijać sposób sprawdzenia wyniku albo zawierać kroki, których nie da się wykonać w podanej kolejności. Wtedy agent odkrywa problem dopiero po rozpoczęciu pracy.

**Przykład i propozycja.** Wyobraźmy sobie plan odczytu notatki: dwa kroki wzajemnie czekają na swój wynik, a przy odczytanej odpowiedzi nie podano, jak sprawdzimy jej poprawność. Proponuję kontrolę **przed startem**, która wskaże te braki. Agent opisze miejsca zmian, potrzebne wcześniejsze kroki i sprawdzenie rezultatu; narzędzie sprawdzi kompletność oraz zgodność tych zapisów, w tym kolizje plików, jeśli zaplanowano pracę równoległą.

- A. **Dodać sprawdzanie planu przed rozpoczęciem wykonania** (recommended). Część braków i sprzeczności wykryjemy wcześniej. Koszt: przygotowanie dokładniejszych zapisów i utrzymywanie ich walidacji. To nie dowodzi, że plan rozwiązuje właściwy problem — nadal trzeba go ocenić.
- B. **Pozostać przy planie sprawdzanym przez agenta i niezależnego oceniającego.** Mniej narzędzi i formalności; rozsądne przy jednym wykonawcy i małych zadaniach. Braki oraz sprzeczności wychwytujemy ręcznie, nie automatycznie.

**Granica tej decyzji:** sprawdzamy zapisany plan, a nie to, czy agent później zmienił inne pliki. Pilnowanie rzeczywistych edycji byłoby osobnym zabezpieczeniem i nie wchodzi do Q2. Cel planu nadal wynika z potrzeb użytkownika, nie z listy plików; Ty nie musisz wybierać nazw plików.

**Answer:** A — owner, 2026-11-03: "A".

### Q3. Czy odbiór pracy ma pokazywać wynik dla każdej obiecanej funkcji, zamiast jednego „gotowe”?

**Dlaczego pytamy.** Jedna etykieta potrafi ukryć różnicę między „działa”, „sprawdzono i nie działa” oraz „jeszcze nie sprawdzono”. To różne sytuacje i każda wymaga innej decyzji.

**Przykład i propozycja.** W przykładowym odbiorze AgentInk raport mógłby mówić: „PDF powstaje — potwierdzone testem; odczyt Twojego pisma — jeszcze niesprawdzony; odrzucenie starej odpowiedzi — test wykazał błąd”. Proponuję, żeby osoba lub agent odbierający pracę przypisał taki wynik do każdego uzgodnionego wymagania i podał podstawę oceny.

- A. **Rozliczać każde uzgodnione wymaganie osobno** (recommended). Widzisz, co można odebrać, co trzeba poprawić i czego jeszcze nie wiemy. Koszt: dokładniejszy raport i czas jego przygotowania. Nadal trzeba ocenić jakość testów; etykieta nie zastępuje ich wyniku ani Twojej zgody.
- B. **Zachować obecny raport uwag oraz tabelę uruchomionych prób.** Mniej dodatkowego formatu. Informacje pozostają dostępne, ale ich powiązanie z każdą obietnicą trzeba sprawdzić podczas odbioru.

To wybór sposobu przedstawiania i rozliczania wyniku. Nie zatwierdza automatycznej blokady z Q1 ani kontroli planu z Q2.

**Answer:** A — owner, 2026-11-03: "q3 A Q1 A Q4 A".

### Q4. Czy wybrane usprawnienia stosować od następnej części AgentInk, czy dopiero w nowych projektowanych zmianach?

**Dlaczego pytamy.** INK-1 już trwa. Przebudowa całej dotychczasowej dokumentacji opóźniłaby dalszą pracę; odłożenie zasad wyłącznie na nowe specy oznaczałoby, że obecny projekt jeszcze z nich nie skorzysta.

**Przykład i propozycja.** Przy następnej części — rozpoznawaniu pisma — możemy przygotować jej plan i odbiór według wybranych nowych zasad, bez przepisywania zakończonych prac nad PDF i WebDAV.

- A. **Zastosować wybrane zasady do nowych speców i następnych części otwartych prac** (recommended). Korzystamy z usprawnień przy dalszym AgentInk. Koszt: przed kolejną częścią trzeba uzupełnić jej plan i przedstawić go do akceptacji. Zachowujemy historię; nowe zmiany nadal przechodzą wymagane aktualne testy.
- B. **Stosować je tylko do nowych speców.** Nie opóźniamy INK-1 uzupełnianiem planu, ale kończy się on według obecnych reguł.
- C. **Najpierw dostosować wszystkie otwarte plany w całości.** Jednolite reguły od początku dalszej pracy, kosztem większego przeglądu dokumentacji i ponownej akceptacji przed implementacją.

To dotyczy tylko usprawnień, które wybierzesz. Nie oznacza zgody na dodatkowe funkcje produktu.

**Answer:** A — owner, 2026-11-03: "q3 A Q1 A Q4 A".

### Etap projektowania — pytania Q5–Q8

### Najpierw kontekst: kontrolujemy pracę agentów rozwijających AgentInk, nie rozpoznawanie pisma

**Gdzie to działa.** AgentInk ma odbierać notatki z czytnika, rozpoznawać pismo (OCR) i dostarczać odpowiedzi agentowi. Osobną rzeczą jest sposób, w jaki agenci-programiści rozwijają ten produkt: uzgadniamy wymagania, zapisujemy plan w specu, zmieniamy kod, wykonujemy testy i odbieramy wynik. Notatki i tablica w Obsidianie pomagają śledzić tę pracę; nie są modułem OCR. Polecenie /spec i skrypt flow.sh prowadzą obecnie te etapy.

**Jaki problem rozwiązujemy w INK-2.** Instrukcje już każą sprawdzać plan i testy, ale funkcje zapisujące zmianę etapu nie weryfikują tych dowodów. Chcemy dopiąć do istniejących poleceń program kontrolny: przed pracą czyta przyjęty plan, a przed zgłoszeniem gotowości porównuje rzeczywiste wyniki z wymaganiami i aktualną wersją wejścia. Bez wymaganych podstaw odmawia przejścia dalej i wskazuje brak. To nie jest program oceniający pismo ani wybierający model OCR.

**Przykład przyszłego użycia — ilustracja, nie opis wykrytej awarii.** Zlecamy agentowi dodanie zasady: niepewny odczyt pisma wymaga potwierdzenia przez właściciela. Program kontrolny sprawdzi, czy w planie podano próbę tej zasady, zapisze jej rzeczywiste uruchomienie i wynik oraz odmówi uznania starego wyniku po późniejszej poprawce kodu. Sama poprawność rozpoznawania pisma nadal zależy od implementacji OCR i odpowiednio zaprojektowanych prób. Kontrola wykonania testu nie dowodzi, że test jest wystarczający.

**Wspólny przebieg obu wariantów Q5:** przyjęty plan → kontrola przed wykonaniem → zmiana kodu przez agenta → uruchomienie wymaganych lokalnych prób przez program kontrolny → kontrola aktualności przed zgłoszeniem gotowości → odbiór z wynikiem dla każdego wymagania. Nie kontrolujemy w tle każdej edycji ani tego, czy agent później zmienił wyłącznie zaplanowane pliki.

Wszystkie pytania zostały rozstrzygnięte: Q1–Q4=A, Q5=B, Q6=A, Q7=A, Q8=A. Pełna odpowiedź właściciela i data są przy każdym pytaniu. W żadnym wariancie nie uruchamiamy za właściciela prób na czytnikach ani płatnego OCR.

### Q5. W czym zbudować program sprawdzający plan i wyniki pracy agentów: w Pythonie czy Go?

**Co wybierasz.** To język programu kontrolnego opisanego wyżej, używanego podczas tworzenia AgentInk — także przy przyszłych pracach nad OCR. Nie wybierasz języka modułu OCR ani modelu rozpoznawania pisma. Dziś etapy prowadzi skrypt; do dokładniejszego sprawdzania planu i wyników proponujemy osobny, testowalny program wywoływany z tych samych poleceń.

**Jak działałoby to w obu opcjach.** Przed rozpoczęciem zadania program czyta plan: czy zadanie ma próbę, czy nie czeka w pętli na inne zadanie i czy zaplanowani równolegle wykonawcy nie mają sprzecznych zakresów zapisu. Przed przekazaniem wyniku do odbioru sprawdza wymagane uruchomienia, ich wyniki i zgodność z obecną treścią kodu oraz planu. Tak samo robiłby to program Python, jak program Go; żaden z nich nie steruje modelem OCR.

- A. **Zbudować ten program w Pythonie, wyłącznie z biblioteką standardową** (recommended). Zmiana plików reguł jest od razu dostępna przy kolejnym uruchomieniu; nie trzeba budować osobnego programu. Zysk przy rozwoju: łatwo dopisywać i testować kolejne reguły. Koszt i możliwa trudność: Python >=3.12 będzie wymagany także do kontroli pracy agentów, nie tylko do OCR. Utrzymujemy dodatkowy obszar kodu Pythona obok głównego kodu produktu w Go. Niczego nie instalujemy automatycznie.
- B. **Zbudować ten sam program kontrolny w Go, bez nowych bibliotek.** Go czyta ten sam plan i sprawdza te same wyniki — nie „kontroluje Pythona”. Zysk przy rozwoju: reguły mają podstawowy język i narzędzia testowania projektu, a zbudowany program nie potrzebuje Pythona. Koszt i możliwa trudność: po zmianie reguł trzeba zbudować aktualną wersję programu; użycie starej mogłoby pominąć nową regułę, więc sposób uruchamiania musi zapewniać aktualną zbudowaną wersję. Ten krok można zautomatyzować — nie zakładamy ręcznej kompilacji przez właściciela. B jest dobrym wyborem, jeśli jednolitość kodu i dystrybucja gotowego programu są ważniejsze niż brak kroku budowania.

**Rekomenduję A przede wszystkim ze względu na brak kroku budowania programu przy aktualizacji reguł.** Oddzielenie od działającego produktu zachowujemy w obu wariantach: B również pozostaje osobnym programem, bez serwera AgentInk. Obie opcje mają ten sam zakres kontroli; żadna nie poprawia sama z siebie jakości OCR ani nie dowodzi kompletności planu.

**Answer:** B — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".

### Q6. Czy przed końcowym testem agent musi przygotować kompletny zestaw zmian do zapisania w Git?

**Gdzie powstaje problem.** Agent-programista pracuje na lokalnej kopii kodu AgentInk. Może mieć poprawkę już na dysku, ale jeszcze nieprzygotowaną do commita, czyli trwałego zapisu zmian w Git. Numer poprzedniego commita nie mówi wtedy, jaką treść test właśnie sprawdził. Potrzebujemy jednoznacznie powiązać wynik z rzeczywistą wersją, zanim program kontrolny dopuści zgłoszenie gotowości.

**Co znaczy przygotowanie w Git.** Samo zapisanie pliku na dysku, wskazanie jego wersji do następnego commita i utworzenie commita to trzy różne kroki. Git ma obszar przygotowania: trafiają tam konkretne wersje plików wybrane do następnego zapisu historii. W B agent przed końcowym testem umieszcza tam wszystkie zmienione wejścia i nie zostawia na dysku innych, różniących się wersji wejściowych ani nowych nieprzygotowanych plików. To jeszcze nie tworzy commita i nie wymaga działania właściciela. W A pełne przygotowanie tego zestawu może poczekać do czasu po teście.

**Przykład i mechanizm — ilustracja.** Test potwierdzania niepewnego odczytu przechodzi dla poprawki na dysku. Potem agent zmienia obsługę potwierdzenia. Przy przekazaniu do odbioru program porówna zapisany odcisk wejściowych plików, czyli identyfikator ich treści, z obecną treścią. Zmiana kodu oznacza potrzebę nowego sprawdzenia. Dopisanie samego wyniku lub logu do speca nie jest zmianą implementacji; zmiana uzgodnionego planu unieważnia jego wcześniejszą akceptację i powiązane wyniki.

**Ważny wspólny koszt obu opcji.** Odcisk obejmuje szeroki zestaw wejść repozytorium: wszystkie pliki śledzone przez Git oraz nowe pliki nieobjęte regułami ignorowania — nie tylko pliki zapowiedziane w bieżącym zadaniu. Obejmuje więc także zwykłą dokumentację i instrukcje programistyczne. Jeżeli po udanym teście ktoś zmieni zwykły, śledzony README, wcześniejszy wynik nie opisuje już aktualnego zestawu wejść: przed zgłoszeniem gotowości trzeba uzyskać nowe sprawdzenie, nawet jeśli implementacja OCR się nie zmieniła. To konserwatywna reguła obu wariantów, nie dodatkowy koszt wyłącznie B. Zachowujemy opisany wyjątek dla wyników, postępu i porządkowych wpisów w aktywnym specu; nie wyłączamy całej dokumentacji.

- A. **Pozwolić sprawdzać faktyczną treść na dysku, bez wcześniejszego przygotowania całego zestawu do commita** (recommended). Agent może pracować: poprawka → test → przygotowanie commita. Nowe pliki nadal muszą być widoczne dla wymaganych sprawdzeń; zapewnia to agent. Zysk przy dalszym rozwoju: nie narzucamy dodatkowego porządkowania Git przed każdym końcowym sprawdzeniem. Koszt: program kontrolny musi poprawnie rozróżniać nowe/usunięte pliki, zmianę planu i dopisanie wyniku; błąd tej logiki mógłby niepotrzebnie ponawiać testy albo przeoczyć zmianę, więc potrzebuje osobnych prób.
- B. **Najpierw wymagać kompletnego zestawu zmian przygotowanego w Git, a potem testować.** Nadal bez tworzenia commita przed testem. Program odmawia końcowego sprawdzenia, jeśli zostały nieprzygotowane zmiany wejściowe. Zysk przy rozwoju: prostsze określenie testowanej wersji przy pomocy drzewa Git. Koszt: agent musi ponownie uporządkować zestaw po poprawkach; inne rozpoczęte zmiany w tej samej kopii mogą zatrzymać sprawdzenie. Nie wolno ich po prostu usuwać lub dołączać bez uprawnienia.

W obu opcjach kontrolujemy wersję na początku i końcu próby oraz przed deklaracją gotowości, nie stale w tle. Zmianami w Git zajmuje się agent, nie właściciel. **Rekomenduję A**, aby zachować wygodny przebieg testowania przed commitem; nie jest to zabezpieczenie przed celowym fałszowaniem narzędzia lub chwilową zmianą i cofnięciem pliku między pomiarami.

**Answer:** A — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".

### Q7. Czy przyjmujesz plan budowy i sprawdzenia kontroli pracy agentów?

**Co obejmuje zgoda.** Budujemy opisany program kontrolny i podłączamy go do istniejących poleceń prowadzących rozwój AgentInk. Nie zlecamy tutaj implementacji rozpoznawania pisma. Dzięki temu przy późniejszym zadaniu OCR właściciel ma dostać wynik poparty aktualnymi próbami, zamiast samemu odtwarzać z notatek, co agent sprawdził.

**Plan rezultatów:**
1. Zapisać wymagania, zadania i próby w jednym spójnym planie czytanym przez kontrolę; zachować krótszy plan małej poprawki.
2. Sprawdzić plan przed wykonaniem: wykrywać brak próby, zapętloną kolejność i kolizje zaplanowanej równoległej pracy.
3. Zapisywać rzeczywiste lokalne uruchomienia i ich wyniki; nie zaliczać starego, przerwanego, niepełnego ani pominiętego testu.
4. Zablokować nieuzasadnione przejścia do wykonania lub odbioru, także po przerwie w pracy i przy bezpośrednim wywołaniu funkcji. Sprawdzić dwie sesje próbujące równocześnie zapisać gotowość w tej samej kopii projektu.
5. Pokazywać wynik i podstawę dla każdego wymagania: potwierdzone / nie działa / jeszcze niesprawdzone. Przy zamykaniu speca ponownie sprawdzić końcową wersję po zmianach dokumentacji; przerwa nie może udawać zakończenia. Zachować wyłączne prawo właściciela do odroczenia jego prób i przyjęcia ryzyka.
6. Połączyć kontrolę z instrukcjami i obowiązkowymi testami projektu, żeby przyszła zmiana polecenia nie omijała reguł.
7. Sprawdzić cały przebieg i wznowienie, małą poprawkę oraz przyszłą część starego speca na kopiach testowych. Nie przerabiać historii INK-1; dotychczasowa pętla działania produktu też musi przejść swoją próbę.

**Jak wykażemy działanie — przykład planowanych prób, nie obecny wynik.** Nie wystarczy uruchomić program. Plan z dwoma zadaniami czekającymi na siebie ma zostać odrzucony, poprawny plan dopuszczony, a stary wynik po zmianie kodu odrzucony. Płatna próba OCR, której nie wykonałeś, ma pozostać „jeszcze niesprawdzona”, nawet jeśli lokalne testy przeszły.

- A. **Przyjąć ten plan i próby** (recommended). Zysk: budujemy pełną drogę od przyjętego planu do sprawdzalnego odbioru, a nie samą deklarację w instrukcji. Koszt przy rozwoju: trzeba utrzymywać zgodność formatu planu, poleceń i raportu oraz testy błędów i wznowienia. Wymagane lokalne próby obejmują też końcową wersję przy zamykaniu; może to oznaczać kolejne wykonanie testów. Nowych reguł nie wolno dopisywać tak, by milcząco uznały stare wyniki za aktualne.
- B. **Jeszcze nie przyjmować planu; wskazać brakujący lub zbędny rezultat.** Zysk: poprawimy zakres wykonania przed budową niewłaściwej kontroli. Koszt: jej implementacja czeka; nie oznacza to cofnięcia przyjętych celów Q1–Q4.

Q5 wybiera język programu, Q6 przygotowanie kodu, a Q7 przyjmuje powyższy plan rezultatów. Próby na czytnikach i płatnym modelu nadal uruchamia właściciel; ich brak nie staje się sukcesem ani automatycznym odstępstwem. Ostatnie pełne kontrole były zablokowane przez brak Go — przyjęcie planu nie zwalnia z ich rzeczywistego wykonania przed commitem.

**Answer:** A — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".

### Q8. Ilu agentów-programistów ma zbudować tę kontrolę: jeden czy dwóch?

**Co wybierasz.** Liczbę wykonawców programu kontrolującego plan, testy i odbiór pracy agentów. To nie liczba modeli OCR ani liczba agentów używających gotowego AgentInk. Osobny, świeży recenzent kodu pozostaje w obu opcjach.

**Przykład zależności — ilustracja.** Jeden wykonawca przygotowuje zapis wyniku testu, a drugi część, która ma dopuścić przejście do odbioru. Jeśli inaczej rozumieją „aktualny wynik”, kontrola może przepuszczać za dużo albo blokować prawidłową pracę. Wspólny kontrakt i test całego przebiegu są potrzebne niezależnie od liczby wykonawców.

- A. **Jeden agent buduje kolejne etapy, drugi — niezależny recenzent — sprawdza wynik** (recommended). Zysk: jedna osoba/agent odpowiada za spójność połączonych reguł; mniej uzgadniania interfejsu w trakcie budowy. Koszt: część testów i integracji nie powstaje równolegle. Nie eliminuje to ryzyka błędu — dlatego pozostaje niezależny przegląd i pełne próby.
- B. **Dwóch agentów buduje rozdzielone części, osobny recenzent ocenia całość.** Jeden przygotowuje czytanie planu i zapis dowodów, drugi po ustaleniu wspólnego interfejsu integrację z poleceniami i testy całego przebiegu. Zysk: część pracy może toczyć się równolegle. Koszt przy rozwoju: trzeba pilnować zgodności interfejsu, rozłącznych zmian oraz scalania i ponownych testów; zmiana wspólnych reguł może zatrzymać drugiego wykonawcę. Nie obiecuję krótszego czasu.

**Rekomenduję A** dla tej zmiany, bo najważniejsza jest spójność połączonych kontroli. To wybór sposobu realizacji tej pracy, nie stały zakaz równoległej pracy w przyszłości. Podział techniczny przygotują agenci; właściciel nie wybiera nazw plików.

**Answer:** A — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".

### Przed implementacją — środowisko i modele agentów-programistów

Q1–Q8 i plan pozostają przyjęte. Te dwa pytania dotyczą wyłącznie sposobu wykonania tej pracy, nie języka aplikacji (Go jest już wybrany), modelu OCR ani zakresu produktu. Sama ponowna komenda /spec nie upoważnia do instalowania programów lub zmiany zasad doboru modeli.

### Q9. Czy mogę doinstalować pozostały Typst do pełnej próby E2E?

**Co już działa.** Go 1.27.3 z mise został wcześniej sprawdzony. Właściciel, 2026-11-04: „Q nt info installed /Users/mkubaszek/go/bin/golangci-lint zainstalowane”. Uruchomiono wskazany program z argumentem version: golangci-lint 2.15.0, exit 0. Nie instalujemy ponownie tych narzędzi. Linter można udostępniać poleceniom przez PATH ustawione tylko na czas danego uruchomienia; bez edycji globalnej konfiguracji. Potwierdzenie wersji nie jest zaliczeniem lintowania.

**Co pozostaje.** Typst nie został znaleziony w PATH, mise ani sprawdzonych standardowych lokalizacjach. To lokalny program renderujący PDF, nie model OCR ani płatny serwis. Obecna pętla E2E wymaga go do rzeczywistego wykonania; bez niego może się pominąć, co nie zalicza G7. Informację o zainstalowanym linterze traktujemy jako częściowe udostępnienie narzędzi, nie zgodę na nową instalację.

- A. **Pozwolić zainstalować Typst i jego wymagane zależności przez Homebrew** (recommended). Zysk: można przeprowadzić pełną lokalną pętlę E2E. Koszt: pobranie z sieci, miejsce na dysku i utrzymanie programu. Bez masowego brew upgrade, zmian Go/lintera, ustawień modeli, globalnych skills ani prób paid/device.
- B. **Udostępnisz Typst sam lub podasz istniejącą instalację.** Zysk: kontrola instalacji po Twojej stronie. Koszt: pełna próba E2E czeka na dostępność programu. W żadnym wariancie nie zastępujemy jej pominięciem testu.

**Answer:** B — narzędzia udostępnione przez właściciela, 2026-11-04: „go zainstalowne przez mise q10A”; „Q nt info installed /Users/mkubaszek/go/bin/golangci-lint zainstalowane”; „zainstalowane” (w odpowiedzi dotyczącej Typst). Zweryfikowano Go 1.27.3, golangci-lint 2.15.0 i Typst 0.15.1; nie udzielono zgody na dodatkowe instalacje.

### Q10. Jak wykonać role INK-2, dla których zapisany proces wymaga Opus, skoro nie jest dostępny w tej sesji?

**Co blokuje pracę.** W tabeli procesu developer, jego niezależny recenzent i QA mają używać Opus z poziomem rozumowania high. Obecna sesja używa GPT-6.1; sprawdzony rejestr zawiera wyłącznie modele OpenAI, bez Opus. Nie próbowałem uruchamiać niedostępnego modelu ani zastępować go po cichu. Chodzi o agentów piszących i sprawdzających kod, nie o model odczytujący pismo.

- A. **Dla pozostałych prac INK-2 dopuścić GPT-6.1 zamiast Opus w rolach developer, niezależny recenzent i QA** (recommended). Zysk: używamy dostępnego dostawcy bez zmiany globalnej konfiguracji, a świeży recenzent nadal jest osobnym agentem i wszystkie testy/zasady odbioru pozostają. Koszt: jawny wyjątek od zapisanej polityki modeli dla tego speca; nie mamy tu porównania jakości ani kosztu GPT-6.1 z Opus i nie zakładamy równoważności. High pozostaje wymaganym poziomem dla tych ról; zgoda nie zmienia domyślnego modelu ani reguł innych speców.
- B. **Zachować Opus/high i udostępnisz ten model przed kontynuacją.** Zysk: nie odstępujemy od obecnego procesu. Koszt: pauza oraz konfiguracja/dostęp po Twojej stronie; bez odrębnego zlecenia nie zmienię dostawców ani ustawień modeli. Sama instalacja Go nie usuwa tej drugiej blokady.

**Answer:** A — owner, 2026-11-04: "go zainstalowne przez mise q10A". Wyjątek GPT-6.1/high dotyczy developera, niezależnego recenzenta i QA tylko w INK-2; nie zmienia globalnej konfiguracji ani modelu OCR.

### Runda ink2-scope-r1, 2026-12-24 (Inbox) — Q11–Q15

Pełna treść pytań z przykładami jest w notatce analityka (`01-analyst.md`, Clarify) i w Inboxie pod podanymi identyfikatorami.

### Q11. Co zrobić z listopadowym planem dowodów: przenieść go do ink i hubu?

- A. **Tak: sprawdzenia idą przez ink, a wynik z odciskiem kodu trzyma hub** (recommended). Plus: wynik widać przy specu w panelu, jest jedno narzędzie, a gotowy kod sprawdzania planu zostaje użyty. Minus: zmienia Twoją decyzję Q5 B i wymaga działającego inkd.
- B. **Nie: dokończyć osobny program specguard według planu z listopada**. Plus: działa bez hubu i zgodnie z Q5 B. Minus: drugi magazyn wyników obok hubu, a panel ich nie pokaże bez dodatkowej pracy.
- C. **Porzucić dowody, w INK-2 zrobić tylko ulepszanie speców**. Plus: najmniejszy zakres, szybciej dostajesz drugiego agenta. Minus: aktualności testów dalej pilnuje recenzent albo Ty. Cofa Q1 A i Q2 A.

**Answer:** A — owner, 2026-12-24 (Inbox, `01MAKPVM05MSDDMCQ360C93EPB`): "A"

### Q12. Czy ulepszanie całego speca przez drugiego agenta robimy w INK-2, w Orders?

- A. **Tak: w INK-2, jeden mechanizm dla speców i promptów w Orders** (recommended). Plus: naprawia przy okazji ocenę promptów, której dziś nie można ufać. Minus: INK-2 rośnie i zmienia Orders (ADR 0020).
- B. **Osobny spec INK-30, a w INK-2 tylko dowody**. Plus: dwa mniejsze spece, każdy łatwiej odebrać. Minus: na drugiego agenta czekasz do końca INK-2.
- C. **W INK-2, ale tylko dla speców, ocena promptów bez zmian**. Plus: mniej zmian w działającym Orders. Minus: oceny promptów dalej są deklaracją modelu, a mechanizmy są dwa.

**Answer:** A — owner, 2026-12-24 (Inbox, `01MAKPVM7KVSNH2Y08XAPYMFT4`): "A"

### Q13. „Casy”: czy drugi agent ma oceniać spec na przypadkach z Twoich decyzji?

- A. **Tak: przypadki z moich decyzji, zwłaszcza tam, gdzie wybrałem inaczej** (recommended). Plus: ocenę można sprawdzić, bo wiadomo, co naprawdę wybrałeś. Minus: 44 przypadki to mało, więc wynik będzie wskazówką, nie dowodem.
- B. **Przypadki i czasy (ile trwał etap, ile było rund)**. Plus: widać też, które kroki speca kosztują najwięcej. Minus: czas zależy też od tego, kiedy odpowiadasz, więc łatwo o zły wniosek.
- C. **Tylko czasy etapów i rund**. Plus: najprostsze do policzenia. Minus: nic nie mówi o tym, czy spec jest dobry.

**Answer:** A — owner, 2026-12-24 (Inbox, `01MAKPVMB7WAVT8KAP61K2BECN`): "A — Optymalizacja pokaże, że ten kolejny uliców speka. Więc powoli wszystkie wskazówki, przypadki będą rosły. Będziemy sprawdzać ilość etapów dodatkowych. Trzeba właśnie głównie tak jak A, gdzie wybrałem inaczej. Także trzeba zobaczyć, czy nie było za dużo cykli architekta może, żeby zbierać w to w jednym i w innym. Takie przypadki. Ważne, żeby ten prompt był na tyle istotny, żeby miał wszystkie instrukcje jakieś dodatkowe, które może po prostu... Spróbujmy zrobić."

### Q14. Czy drugi agent ma tylko proponować zmiany w specu, a Ty je przyjmujesz?

- A. **Tak: osobne propozycje z powodem, każdą przyjmuję albo odrzucam** (recommended). Plus: czytasz tylko zmiany, a odrzucenia stają się kolejnymi przypadkami do oceny. Minus: trzeba kliknąć przy każdej propozycji.
- B. **Agent sam poprawia spec, a ja oglądam różnicę**. Plus: najmniej pracy po Twojej stronie. Minus: może zmienić zakres albo Twoją decyzję, zanim to zobaczysz.
- C. **Tylko ocena i uwagi, poprawki pisze autor speca**. Plus: najprostsze, nic nie zapisuje do speca. Minus: dochodzi runda pracy autora po każdej ocenie.

**Answer:** A — owner, 2026-12-24 (Inbox, `01MAKPVMF1P84K4P0ZYN0MY183`): "A — Tutaj można. Tutaj bym dodał taką wizualizację, żeby na przykład przy improvement, jak było i jak jest, przy takim ładnym grafie z opisem dlaczego i przy jakimś na przykład drobnym teście, żeby można było nawet zrobić takie trochę jak deep eval testy na podstawie takiego LM as a judge."

### Q15. Czy drugi agent ma też oceniać review, na razie tylko jako raport?

- A. **Tak: raport po zamknięciu, niczego nie blokuje** (recommended). Plus: widać, które uwagi były trafne i co review przepuściło. Minus: jedno zadanie więcej w planie, a na początku mało danych.
- B. **Nie teraz, najpierw samo ulepszanie speców**. Plus: mniejszy INK-2. Minus: jakość recenzentów dalej jest nieznana.
- C. **Tak, i słabe review zatrzymuje etap**. Plus: błąd recenzenta wychodzi przed odbiorem. Minus: niesprawdzony sędzia może blokować dobrą pracę i dochodzi kolejna runda.

**Answer:** A — owner, 2026-12-24 (Inbox, `01MAKPVMJWZ83SNQE4121J9HFV`): "A"

### Runda ink2-architect-r1, 2026-12-24 (Inbox) — Q16–Q24

Pełna treść pytań z przykładami jest w notatce architekta (`03-architect.md`, Clarify) i w Inboxie.

### Q16. Kiedy hub ma zatrzymać agenta bez aktualnych testów: przed QA i Done czy tylko przed Done?

- A. **Przed QA i przed Done** (recommended). Plus: QA nie traci czasu na kod, którego testy nie przechodzą. Minus: przy wyłączonym inkd oba przejścia czekają, a poprawka przed QA to jeszcze jeden gate, ok. 3 minuty.
- B. **Tylko przed Done**. Plus: jedno miejsce mniej, w którym praca może stanąć. Minus: QA może sprawdzać kod z czerwonym testem i całą rundę trzeba powtórzyć.
- C. **Nigdzie, tylko ostrzeżenie w panelu**. Plus: nic nigdy nie stoi. Minus: cofa Twoje Q1 A z listopada, a ostrzeżenie trzeba zauważyć.

**Answer:** „A” — 2026-12-24, Inbox

### Q17. Czy zmiana w dokumentach ma unieważniać wyniki testów?

- A. **Nie, zmiany w docs/ nie unieważniają wyników** (recommended). Plus: zamknięcie speca i praca nad innym specem nie każą powtarzać testów. Minus: gdyby jakiś test zaczął czytać docs/, hub nie kazałby go powtórzyć. Zmienia część Q6 A.
- B. **Tak, liczy się wszystko poza wynikami i logiem prowadzonego speca (Q6 A bez zmian)**. Plus: jedna prosta reguła, niczego nie pominie. Minus: każde zamknięcie powtarza gate i sprawdzenia w przeglądarce, choć kod jest ten sam.

**Answer:** „A” — 2026-12-24, Inbox

### Q18. Kto domyślnie pisze propozycje zmian, a kto je ocenia?

- A. **Dwa modele Claude: pisze Opus, ocenia Sonnet** (recommended). Plus: jeden dostawca, a sędzia był już sprawdzony na Twoich decyzjach. Minus: modele jednej firmy mogą przeoczyć to samo, a w próbie sędzia był niewiele lepszy od prostej reguły.
- B. **Pisze Claude, ocenia Gemini (przez pi)**. Plus: ocenia model innej firmy, z innymi słabościami. Minus: treść speców i Twoje odpowiedzi trafiają do Google, a jakości Gemini na Twoich decyzjach nie zmierzyłem.
- C. **Jeden model do obu ról**. Plus: najprościej, jeden model do ustawienia. Minus: autor ocenia sam siebie. Cofa sens Q12 A.

**Answer:** „A — strategia do wyboru w settingsach” — 2026-12-24, Inbox (wybór A)

### Q19. Kto wpisuje do speca zmiany, które przyjmiesz?

- A. **Hub, od razu po przyjęciu** (recommended). Plus: zapisane jest słowo w słowo to, co przyjąłeś, także gdy żaden agent nie pracuje. Minus: hub zaczyna zmieniać treść speca, agent w trakcie pracy może tej zmiany nie zauważyć, a powiązane miejsca trzeba dopasować osobno.
- B. **Agent, który prowadzi spec**. Plus: poprawi też miejsca, na które zmiana wpływa. Minus: może wpisać to inaczej, niż przyjąłeś, i trzeba go mieć uruchomionego.

**Answer:** „A” — 2026-12-24, Inbox

### Q20. Co ma pokazywać graf „jak było, jak jest”?

- A. **Mapa speca ze zmienionymi miejscami i powodem** (recommended). Plus: widać, gdzie jest zmiana, dlaczego i na co wpływa. Minus: więcej pracy w panelu, a przy dużym specu mapa pokaże tylko okolice zmian.
- B. **Słupki z oceną przed i po**. Plus: jedno spojrzenie i wiesz, czy jest lepiej. Minus: nie widać, gdzie i dlaczego, a liczby przy 44 przypadkach są słabe.

**Answer:** „A” — 2026-12-24, Inbox

### Q21. Skąd raport o review ma brać uwagi recenzentów?

- A. **Agent oddaje uwagi do hubu po każdej rundzie** (recommended). Plus: pewne dane o każdej uwadze i o tym, co się z nią stało. Minus: jedno polecenie więcej w każdej rundzie, a pominięta runda zostawia dziurę w raporcie.
- B. **Agent spisuje je z notatek przy zamknięciu**. Plus: nic nie zmienia się w trakcie budowy. Minus: liczby odtwarzane z tekstu, więc raport jest mniej pewny.

**Answer:** „A” — 2026-12-24, Inbox

### Q22. Czy plan stoi: najpierw dowody na main, potem ulepszanie w Orders?

- A. **Tak: dowody na main, potem Orders** (recommended). Plus: wcześniej masz dowody, a błędy w nich wychodzą podczas budowy części 2. Minus: dwa odbiory, a restart inkd wypada w środku prac.
- B. **Obie części razem, jeden odbiór na końcu**. Plus: odbierasz i restartujesz raz. Minus: dłużej nic nie działa, a część 2 powstaje bez nowej kontroli.

**Answer:** „A” — 2026-12-24, Inbox

### Q23. Kto buduje: jeden agent do końca czy dwóch w części 2?

- A. **Jeden agent do końca** (recommended). Plus: jedna sesja, brak łączenia i nieporozumień między agentami. Minus: panel czeka, aż skończy się praca w hubie.
- B. **Jeden w części 1, dwóch w części 2**. Plus: panel powstaje równolegle z kodem hubu. Minus: łączenie dwóch gałęzi i więcej zużytych tokenów, a drugi agent pracuje na opisie, nie na działającym hubie.

**Answer:** „A” — 2026-12-24, Inbox

### Q24. Co zrobić z oceną promptu, gdy żaden model nie jest dostępny?

- A. **Usunąć: bez modelu nie ma oceny** (recommended). Plus: każdy wynik w Orders pochodzi z prawdziwego testu. Minus: bez działającego modelu przycisk nic nie zrobi.
- B. **Zostawić z wyraźnym napisem, że to wynik orientacyjny**. Plus: Orders działa też bez modelu. Minus: na ekranie zostają liczby, którym nie można ufać, i drugi sposób oceniania do utrzymania.

**Answer:** „A” — 2026-12-24, Inbox

### Q25. Co z planem speca, który został zamknięty, gdy ktoś do niego wraca?

**Gdzie.** Narzędzie dla agentów, część 1 (dowody). Chodzi o chwilę po zamknięciu speca: kartę zamyka hub (przeciągasz ją na Gotowe) albo agent w swojej osobnej kopii repozytorium. Potem ktoś może do tego speca wrócić.

**Już zdecydowane.** Hub nie wpuszcza do QA ani na Gotowe bez zaakceptowanego planu i aktualnych wyników (Q11–Q17, 24.12). Tego to pytanie nie rusza.

**Dziś.** Hub widzi tylko ruchy, które sam wykonuje. Gdy agent otwiera spec ponownie w swojej kopii, hub musi zgadnąć: *to nowa praca* czy *stara kopia, która została w tyle*. Trzy rundy przeglądu z rzędu znalazły przypadki, w których zgaduje źle, dlatego pytam, zamiast łatać czwarty raz.

**Analogia.** Zaakceptowany plan jest jak bilet. Dziś kontroler ocenia, czy bilet był już użyty, po tym, na której stacji stoisz. W A bilet kasuje się przy wyjściu i na następny przejazd trzeba nowego.

**Przykład (ilustracyjny).** INK-7 miał w planie wiersz G1. Agent zamknął go w kopii *A*, zmiany trafiły na `main`. Tydzień później nowy agent w kopii *B* wraca do INK-7 z nowym planem: jest G5, nie ma G1.

```text
kopia A:  plan z G1 --> Gotowe --> main
kopia B:                            main --> nowy plan z G5 --> ?

A  plan z G1 skończył się przy zamknięciu  -> nowy plan przyjęty
B  plan z G1 dalej obowiązuje w kopii B    -> „przywróć G1 albo
                                              zapytaj właściciela”
C  agent zgłosił hubowi otwarcie           -> nowy plan przyjęty,
                                              ale hub musiał działać
```

**A. Zamknięcie kończy plan (zalecane).** Każda kopia, która nie stoi na Gotowe, potrzebuje potem nowej akceptacji planu.
- Plus: jedna reguła w panelu i w każdej kopii, bez zgadywania. Sprawdziłem ją na próbnej kopii kodu: z 12 błędnych zachowań z przeglądu znika 11, a w dwunastym hub nadal odmawia, ale podaje prawdziwy powód.
- Minus: gdy przeciągniesz kartę na Gotowe, zanim agent skończy zamykać u siebie, agent musi raz jeszcze wykonać `ink check plan INK-7 --accept`. A gdy agent zamknął spec u siebie, kartę w panelu przesuniesz na Gotowe dopiero po scaleniu.

**B. Zostawić, jak jest, i opisać granice.**
- Plus: zero dalszych zmian. Kopia, która została w tyle, zachowuje plan.
- Minus: po powrocie do speca w innej kopii hub pyta Cię o każdy stary wiersz, a zwykła notatka na starej karcie potrafi cofnąć zamknięcie.

**C. Agent zgłasza hubowi każde ponowne otwarcie.**
- Plus: hub wie, zamiast zgadywać, a kopie w tyle zachowują plan.
- Minus: powrót do speca nie zadziała przy wyłączonym hubie, a ręcznej zmiany pliku hub dalej nie zobaczy. Tej wersji nie wypróbowałem.

**Rekomendacja: A.** Kosztuje najwyżej jedno polecenie agenta i usuwa przyczynę, a nie kolejny objaw. Zmieniłbym zdanie, gdybyś często przeciągał karty na Gotowe w trakcie pracy agenta. Powrót do B lub C jest tani, dopóki część 1 nie działa na `main`.

**Answer:** „A” — 2026-12-24, Inbox

### Q26. Czy po siedmiu rundach kończymy przegląd części 1?

**Gdzie.** Narzędzie dla agentów, część 1 (dowody), tuż przed `main`. Chodzi o to, ile razy nowy recenzent ma jeszcze czytać moje poprawki.

**Już zdecydowane.** Zamknięcie kończy plan (Q25). Tego to pytanie nie rusza.

**Dziś.** Za nami pełny przegląd i siedem rund. Trzy ostatnie odczyty trafiły w to samo miejsce: masz otwarty formularz „nie działa”, spec zostaje w tym czasie zamknięty, a panel pisze „zapisano”, choć wynik nic nie zmienia. Każda runda znajdowała rzadszy przypadek. Po trzech takich rundach pytam Ciebie, zamiast ciągnąć to dalej.

**Co zmieniłem.** Dotąd hub sprawdzał kopię, z której przyszedł formularz. Teraz sprawdza tę kopię, którą widzisz w panelu. Cztery sposoby zamknięcia mają testy i wszystkie przechodzą.

**Analogia.** Kasjer pytał o ważność biletu ten automat, który go wydrukował. Teraz patrzy na tę samą tablicę co pasażer.

**Przykład (ilustracyjny).** Otwierasz formularz przy G1 w INK-7. Ktoś zamyka INK-7. Wysyłasz „nie działa”.

```text
formularz (kopia agenta) --> hub --> panel: spec zamknięty, G1 potwierdzone

przed poprawką:  „zapisano”, a G1 dalej potwierdzone
teraz:           „spec jest zamknięty”, nic nie zapisano

A  ta poprawka wchodzi z testami, czyta ją dopiero przegląd na końcu części 2
B  ta poprawka czeka na jeszcze jedną rundę, potem wchodzi
```

**A. Koniec przeglądu części 1 (zalecane).** Poprawka zostaje z testami. Całość przeczyta jeszcze raz pełny przegląd na końcu części 2.
- Plus: część 1 wchodzi od razu, a błędy tego rodzaju są coraz rzadsze.
- Minus: ostatniej zmiany reguły nikt poza mną jeszcze nie czytał. Jeśli jest w niej błąd, wyjdzie dopiero pod koniec części 2 albo w użyciu.

**B. Jeszcze jedna runda na samej ostatniej poprawce.**
- Plus: drugi czytelnik sprawdzi nową regułę, zanim trafi na `main`.
- Minus: poprzednie rundy trwały 8–14 minut plus poprawki, a każda coś znalazła, więc możliwe, że zapytam Cię znowu.

**Rekomendacja: A.** Żaden z tych przypadków nie psuł kodu ani nie wpuszczał złego speca na Gotowe: gubił wynik wpisany po zamknięciu. Wybrałbym B, gdyby część 2 miała długo poczekać. Droga powrotna jest tania: rundę można zamówić w każdej chwili.

**Answer:** „A” — 2026-12-24, Inbox

### Q27. Czy scalić część 1 do main i wymienić działający inkd?

**Gdzie.** Narzędzie dla agentów, część 1 (dowody). Jest gotowa w mojej osobnej kopii, na `5a63fb4`.

**Już zdecydowane.** Najpierw dowody na `main`, potem ulepszanie (Q22). Restart `inkd` należy do Ciebie. To pytanie zakłada odpowiedź A w Q26; przy B scalam dopiero po czystej rundzie.

**Dziś.** Działający `inkd` jest z wersji `f107349` i nie zna `ink check`. Dopóki go nie wymienisz, hub nie pilnuje wyników, a część 2 nie może powstawać pod jego kontrolą.

**Analogia.** Nowy zamek leży obok drzwi. Scalenie to wkręcenie go w drzwi, restart to przekazanie klucza, a zamykanie na klucz włączę osobno (krok 3).

**Przykład.**

```text
1. ja:  main f107349 --> część 1      (lokalnie, bez konfliktów, bez push)
2. Ty:  podmiana programów i restart inkd
3. ja:  włączam strażników w .agentink/workflow.json, osobny commit
4. ja:  część 2

A  kroki 1–4 po kolei
B  stop przed krokiem 1, najpierw oglądasz
C  bez 1–3, od razu część 2
```

**Restart (krok 2)**, po zatrzymaniu działającego `inkd`:

```bash
cd ~/Projects/agentink
cp .agentink/worktrees/01MAKPJQDTSX9FTZZHD7103KF6/bin/{ink,inkd} bin/
./bin/inkd --enable-agent-launch --webdav-listen off
```

Nie używaj tu `just build`: główny katalog stoi na gałęzi `feat/ink-49-50-mobile-tablet-shell`, która nie ma części 1, więc zbudowałby `inkd` bez niej. Ta gałąź łączy się z częścią 1 bez konfliktów.

**A. Scalam do lokalnego `main`, Ty restartujesz `inkd` (zalecane).** Na GitLab nic nie wypycham.
- Plus: część 2 powstaje już pod strażą części 1, tak jak ustaliliśmy.
- Minus: chwila przerwy huba. Nowego formularza w panelu nie sprawdziłem po ostatnich poprawkach w prawdziwej przeglądarce, tylko w testach; zrobi to etap QA.

**B. Najpierw oglądasz, potem scalam.**
- Plus: możesz przejść panel na osobnym hubie (`just qa-checks`), zanim coś trafi na `main`.
- Minus: część 2 czeka.

**C. Zaczynam część 2 bez scalania.**
- Plus: żadnej przerwy teraz.
- Minus: cofa Q22: część 2 powstaje bez straży, a na `main` wchodzi wszystko naraz.

**Rekomendacja: A.** Testy, sprawdzenie wyścigów i scenariusz całości przechodzą, a bez ustawień z kroku 3 hub nikomu niczego nie zabrania. B ma sens, jeśli wolisz najpierw zobaczyć panel. Powrót: cofnięcie ustawień, potem stary `inkd`; zapisane zdarzenia mu nie przeszkadzają.

**Answer:** „A” — 2026-12-24, Inbox

## Decisions
- D1 — Jak przedstawiać pytania właścicielowi? → Wyjaśniać problem, dlaczego warto działać, proponowaną zmianę, przykład i konsekwencje opcji; użyć skills pisania/prezentowania/uczenia i poprawić INK-2 od razu — owner, 2026-11-03: „Jest zbyt mało kontekstu”; „Ma być to efektywne […] ale proste do zrozumienia”. Nie jest to odpowiedź na Q1–Q4.

- D2 — Czy sprawdzać plan przed rozpoczęciem pracy? → A, automatycznie sprawdzać kompletność i spójność zapisanego planu przed wykonaniem; bez monitorowania późniejszych edycji — owner, 2026-11-03: "A". Odpowiedź dotyczy ostatnio przedstawionego Q2, nie pozostałych pytań.

- D3 — Czy wymagać aktualnego sprawdzenia pracy przed zgłoszeniem gotowości? → A, wymagane aktualne wyniki dla obecnego kodu, także po wznowieniu; bez automatycznego uruchamiania prób właściciela — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D4 — Jak rozliczać odbiór pracy? → A, osobny wynik i podstawa oceny dla każdego uzgodnionego wymagania: potwierdzone, nie działa lub jeszcze niesprawdzone — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D5 — Kiedy stosować nowe kontrole? → A, do nowych speców i następnych części otwartych prac, z uzupełnieniem i akceptacją ich planu przed wykonaniem, bez zmiany historii INK-1 — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D6 — W czym zbudować kontrolę planu i wyników pracy agentów? → B, osobny program w Go, bez nowych bibliotek; właściciel wskazał Go jako rdzeń aplikacji. Nie zmienia to zakresu modułu OCR ani nie włącza kontrolera do inkd — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D7 — Jak przygotowywać wejście końcowych sprawdzeń? → A, odcisk faktycznej treści kopii roboczej bez wymagania przygotowania całego zestawu do commita; szeroki zakres wejść i wyjątki postępu speca jak w Q6 — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D8 — Czy przyjąć plan kontroli i jej prób? → A, plan P1–P7 i bramki G1–G8; to plan narzędzia procesu, nie implementacji OCR — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D9 — Kto buduje tę zmianę? → A, jeden wykonawca oraz osobny świeży recenzent; nie jest to zakaz równoległej pracy w przyszłości — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D10 — Jak wykonać wymagające Opus role INK-2 w tej sesji? → A, dopuścić GPT-6.1/high dla developera, świeżego niezależnego recenzenta i QA w INK-2; bez zmiany polityki innych speców, globalnej konfiguracji lub modelu OCR — owner, 2026-11-04: "go zainstalowne przez mise q10A".
- D11 — Kto przygotuje brakujące narzędzia? → B, właściciel udostępnił Go, linter i Typst; ścieżki i wersje zweryfikowano, bez zgody na dodatkowe instalacje — owner, 2026-11-04: „go zainstalowne przez mise q10A”; „Q nt info installed /Users/mkubaszek/go/bin/golangci-lint zainstalowane”; „zainstalowane”.
- D12 — Where do checks and their results live? → A, checks run through `ink` and the hub keeps the result with a fingerprint of the code; the plan checker in `internal/platform/specguard` is reused. Supersedes D6 (a separate Go program outside `inkd`) and the P1–P7 plan of D8; D2, D3, D4, D5 and D7 stand — owner, 2026-12-24 (Q11): "A".
- D13 — Is whole-spec improvement by a second agent part of INK-2? → A, yes, in Orders, one mechanism for specs and prompts — owner, 2026-12-24 (Q12): "A".
- D14 — What does the second agent judge on? → A, cases from the owner's decisions, mainly where the owner chose another option than the recommended one; the set grows with every spec, it also counts extra rounds (above all at the architect, where questions could have gone in one round), and the judge's prompt carries the instructions learned so far — owner, 2026-12-24 (Q13), dictated: "Optymalizacja pokaże, że ten kolejny uliców speka. Więc powoli wszystkie wskazówki, przypadki będą rosły. Będziemy sprawdzać ilość etapów dodatkowych. Trzeba właśnie głównie tak jak A, gdzie wybrałem inaczej. Także trzeba zobaczyć, czy nie było za dużo cykli architekta może, żeby zbierać w to w jednym i w innym. Takie przypadki. Ważne, żeby ten prompt był na tyle istotny, żeby miał wszystkie instrukcje jakieś dodatkowe, które może po prostu... Spróbujmy zrobić."
- D15 — What may the second agent change? → A, only proposals with a reason, each accepted or rejected by the owner; plus a before/after picture as a clear graph with the why, and a small test in the manner of deep eval with an LLM as a judge — owner, 2026-12-24 (Q14), dictated: "Tutaj można. Tutaj bym dodał taką wizualizację, żeby na przykład przy improvement, jak było i jak jest, przy takim ładnym grafie z opisem dlaczego i przy jakimś na przykład drobnym teście, żeby można było nawet zrobić takie trochę jak deep eval testy na podstawie takiego LM as a judge."
- D16 — Does the second agent also evaluate reviews? → A, a report after the close, it blocks nothing — owner, 2026-12-24 (Q15): "A".
- D17 — Where is a missing or stale result refused? → A, the hub refuses before QA and before Done; this carries out D3 — owner, 2026-12-24 (Q16): "A".
- D18 — Do edits in documents make results stale? → A, no: files under `docs/` are left out of the fingerprint. Changes the part of D7 (Q6 A) that counted ordinary documents; the rest of D7 stands — owner, 2026-12-24 (Q17): "A".
- D19 — Who writes the proposals and who judges them? → A, by default Opus writes and Sonnet judges, and the strategy can be chosen in Settings — owner, 2026-12-24 (Q18): "A — strategia do wyboru w settingsach".
- D20 — Who puts accepted changes into the spec? → A, the hub, at once, and it refuses when the file has changed since — owner, 2026-12-24 (Q19): "A".
- D21 — What does the before/after graph show? → A, a map of the spec with the changed places and the reason for each; the numbers are one line above it — owner, 2026-12-24 (Q20): "A".
- D22 — Where do the review findings in the report come from? → A, the agent hands them to the hub after every review round — owner, 2026-12-24 (Q21): "A".
- D23 — Does the plan stand? → A, yes: evidence to `main` first, then improvement in Orders — owner, 2026-12-24 (Q22): "A".
- D24 — Who builds? → A, one agent all the way — owner, 2026-12-24 (Q23): "A".
- D25 — What happens to scoring a prompt with no model? → A, it is removed: no model, no score. Replaces the offline evaluator of ADR 0020's decision 1 — owner, 2026-12-24 (Q24): "A".
- D26 — What becomes of a closed spec's plan when somebody comes back to it? → A, the close ends the plan: every copy that does not stand at Done needs a new accepted plan, also one that stayed behind; no old row is asked for — owner, 2026-12-24 (Q25): "A".
- D27 — Is the review of part 1 over after seven rounds? → A, yes: the last fix stays with its tests, and the full review at the end of part 2 reads it — owner, 2026-12-24 (Q26): "A".
- D28 — Does part 1 go to `main` now? → A, yes: into the local `main` with no push to GitLab; the owner puts the new `inkd` in place and restarts it, then the settings go in — owner, 2026-12-24 (Q27): "A".

## Log
- 2026-11-03 14:42 — spec opened on `main` at the owner's request; create the Obsidian workshop first, then compare approaches
- 2026-11-03 14:43 — analyst started: compare factory practices with the existing spec flow
- 2026-11-03 14:53 — 4 scope questions waiting on the owner under Clarify; independent critique addressed
- 2026-11-03 15:12 — analyst reopened: dogfood understandable decision briefs; Q1-Q4 remain unanswered
- 2026-11-03 15:18 — 4 contextual questions waiting on the owner; Q2 clarified as checking the plan before work, not monitoring edits
- 2026-11-03 15:25 — clarify answered: Q2=A; no authorization for monitoring later edits
- 2026-11-03 15:25 — 3 questions waiting on the owner: Q1, Q3, Q4; Q2=A recorded in spec and vault
- 2026-11-03 15:35 — clarify answered: all four scope questions answered A
- 2026-11-03 15:35 — analyst done: Q1-Q4=A recorded; verify enforcement and evidence mechanisms before architecture
- 2026-11-03 15:44 — researcher started: inspect approved Q1-Q4 against existing contracts and behavior
- 2026-11-03 16:03 — researcher done: enforcement baseline and fix entry documented; one critique finding settled; design and gates next
- 2026-11-03 16:54 — architect started: design evidence and pre-execution plan checks from approved scope
- 2026-11-03 17:30 — 4 design questions waiting on the owner: Q5-Q8 in Clarify; corrected draft reviewed, no implementation approval yet
- 2026-11-03 17:43 — Q5-Q8 reworded with domain and mechanism after owner confusion; 4 answers still pending, no implementation approval
- 2026-11-03 17:49 — 4 revised questions Q5-Q8 waiting on owner; domain, checking mechanism, Git preparation and evolution costs explained; no A/B decisions yet
- 2026-11-03 17:57 — answered: Q5=B, Q6=A, Q7=A, Q8=A; finalize Go plan and review only answer-driven changes
- 2026-11-03 18:12 — architect done: Q5=B/Q6=A/Q7=A/Q8=A; Go plan and ADR 0010 handed off; before TDD resolve missing Go/golangci-lint in PATH
- 2026-11-03 22:57 — Q9 tool installation permission or existing paths; Q10 Opus policy vs explicit GPT-6.1 exception; two questions waiting on owner before implementation
- 2026-11-04 00:06 — Q10=A recorded; mise Go 1.27.3 verified; only Q9 remains: install or owner-provide golangci-lint and Typst
- 2026-11-04 00:10 — Go and owner-provided golangci-lint verified; only Q9 remains: install or owner-provide Typst for actual E2E
- 2026-11-04 00:31 — tools available, Q9/Q10 answered; baseline Go/worker and E2E pass with short physical TMPDIR, baseline lint findings under investigation before P1
- 2026-12-15 12:15 — owner requested diagnostic notes in contract §8: actionable `Fix:` commands on guard refusal and mechanical `catches`/flaky detection from receipt history (does not alter accepted P1–P7 digest)
- 2026-12-22 18:16 — owner (Inbox, `specs-porzadki-r1`): "C" — back to Backlog, to be finished one day; the November plan has to be written again, the code stays
- 2026-12-24 10:40 — level medium — spec: the owner launched it with spec-flow-lean, which is medium; tripwires 1, 5 and 8 fire
- 2026-12-24 10:40 — analyst started: the owner reopens INK-2 for today's repository, with the idea of a second agent that improves a whole spec
- 2026-12-24 10:42 — 5 questions waiting on the user (Inbox round ink2-scope-r1, Q11 to Q15)
- 2026-12-24 10:52 — analyst done: Q11 to Q15 = A; checks through ink and the hub, a second agent for whole specs in Orders
- 2026-12-24 10:56 — researcher done: the plan checker rejects today's plans, no stage move checks results, Orders holds one candidate and one model call; 12 decision points handed on
- 2026-12-24 11:00 — level high — architect: tripwires 1, 5, 6 and 8 fire (new hub routes, runs that outlive a request, four areas, ADR 0010 and 0020 amended), and the plan passes eight tasks
- 2026-12-24 11:32 — 9 questions waiting on the user (Inbox round ink2-architect-r1, Q16 to Q24)
- 2026-12-24 11:41 — answered: Q16 to Q24 = A; Q18 with the strategy to choose in Settings
- 2026-12-24 12:13 — architect done: plan of 15 tasks and 29 gate rows, evidence to main first, then improvement; ADR 0035 and 0036 proposed
- 2026-12-24 12:27 — build started
- 2026-12-24 16:09 — 1 question waiting on the user (Q25, Inbox round ink2-developer-r1)
- 2026-12-24 19:29 — answered: Q25 = A
- 2026-12-24 21:43 — 2 questions waiting on the user (Q26, Q27, Inbox round ink2-developer-r2)
- 2026-12-24 22:18 — answered: Q26 and Q27 = A; part 1 goes to the local main
- 2026-12-25 03:28 — developer done: da1518d test(web): a start refused and then accepted is not said to have failed
- 2026-12-25 23:01 — gate started
- 2026-12-25 23:06 — G26 waiting on the user: just smoke-improve-live
