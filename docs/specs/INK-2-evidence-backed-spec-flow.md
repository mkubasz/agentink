---
id: INK-2
title: Evidence-backed spec flow
step: analyst
status: todo
mode: session
branch: main
repo: agentink
vault: Tickets/INK-2-evidence-backed-spec-flow
created: 2026-11-03
updated: 2026-12-22
tags: [spec/INK-2, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-2 — Evidence-backed spec flow

## Summary
Utwardzić istniejący spec flow: zrozumiałe pytania do właściciela, aktualne dowody przed zgłoszeniem gotowości, sprawdzanie planu przed pracą oraz wynik dla każdego wymagania. Wdrażać wybrane zasady od kolejnych części otwartych prac i nowych speców, bez przejmowania całego silnika ani przepisywania historii INK-1.

## Plan
> Od 2026-12-22 znowu w Backlogu (właściciel, runda `specs-porzadki-r1`, C). Plan poniżej jest z listopada i nie obowiązuje: przed budową trzeba go napisać od nowa pod dzisiejszy spec-flow (poziomy `light`/`medium`/`high`, świeży recenzent). Kod w `internal/platform/specguard` zostaje, nic go jeszcze nie wywołuje; ADR 0010 ma nadal status *proposed*.

**Delivers:** none — usprawnienie procesu rozwijania AgentInk; INK-1 nadal określa produkt · **Built by:** one implementer + fresh independent reviewer (D9) · **Extra file:** [contract](INK-2-evidence-backed-spec-flow.contract.md) · **ADR:** [0010](../adr/0010-evidence-backed-workflow-controller.md) proposed

**Przyjęte wybory:** Q1–Q4=A; Q5=B (Go), Q6=A (faktyczna kopia robocza), Q7=A (plan), Q8=A (jeden wykonawca). Odpowiedzi i źródłowe słowa są w Clarify/Decisions. Zatwierdzenie planu nie jest wynikiem jego implementacji ani bramek.

**Approach:** osobne polecenie `cmd/specguard/` w Go, prywatna logika infrastruktury procesu w `internal/platform/specguard/`, wyłącznie biblioteka standardowa. `flow.sh` pozostaje adapterem Obsidiana i odwołuje się do bieżącego kodu poleceniem Go; nie korzysta z niezweryfikowanej starej binarki. Nie uruchamia `agentink-service`, worker ani modeli OCR i nie implementuje przyszłego parsera syncspec z INK-1.

**Mechanism:** zatwierdzony plan → kontrola przed wykonaniem → zapis rzeczywistych lokalnych prób → sprawdzenie aktualności wejść i dowodów → raport wymagań i kontrolowane przejście. Surowe `bump`, `move_card` i skróty `next_actor` używają tej samej kontroli; znacznik postępu nie jest dowodem. Stan dowodów jest lokalny w Git common dir, rozdzielony po worktree/spec/part; wspólna blokada worktree obejmuje walidację i publikację. Szczegóły stanów, awarii, close i limitów zawiera kontrakt.

**Aktualność:** SHA-256 wersjonowanego manifestu faktycznej treści śledzonych i nieignorowanych nowych plików, trybów i linków, plus tożsamość planu/próby. Obejmuje zwykłą dokumentację i instrukcje, nie tylko pliki zadania. Wyłącznie jawne zmienne pola postępu aktywnego speca są normalizowane; jego plan i uzgodniony zakres pozostają kontrolowane. Nie wymagamy pełnego stagingu, lecz testy mają widzieć nowe wejścia. Nie monitorujemy późniejszych rzeczywistych edycji (D2).

**Uruchomienie:** adapter z katalogu repo wywołuje `GOTOOLCHAIN=local ${GO:-go} run -mod=readonly ./cmd/specguard ...`. Go >=1.25 musi być dostępny; brak kompilatora lub błąd budowania odmawia operacji, nie instaluje narzędzi i nie pomija kontroli. Przygotowawcze role i odczyt historii nadal działają bez uruchamiania tego programu.

**Bootstrap:** INK-2 tworzy nieistniejącą jeszcze kontrolę. Początek realizacji podlega dotychczasowym regułom planu, świeżej ocenie, TDD i `just gate`; nie przypisujemy mu wstecz nieistniejącej automatycznej kontroli. P1 zapisuje pojedyncze polecenie Go w hooku i odwzorowuje ten przyjęty plan do wersjonowanego zapisu. W P4 kontroler sprawdza własny aktualny plan przed dalszym wykonaniem i odbiorem. Brak stałej flagi obejścia; po wdrożeniu nowe i przyszłe części otwartych prac wymagają normalnego wejścia.

### Zadania — jeden wykonawca, P1 → P7

Każde zadanie zaczyna od dowodu widzianego na czerwono zgodnie z build cycle; checkbox dopiero po wyniku i przeglądzie. Nazwy poniżej określają testy do napisania, nie istniejące lub wykonane próby. Szczegółowe przypadki negatywne są w kontrakcie.

- [ ] P1. Format planu, wymagania, akceptacja i zgodna czytelna prezentacja; pełny plan oraz minimalny fix bez obowiązkowego D/ADR. Najpierw opublikować w hooku pojedyncze polecenie testu Go dla kontrolera; techniczne odwzorowanie nie zmienia przyjętych rezultatów — D2, D4–D8 · proved by `go test ./internal/platform/specguard/... -run '^(TestPlanRoundTrip|TestFixMinimalPlan|TestApprovalInvalidatedBySemanticChange)$' -count=1`.
- [ ] P2. Sprawdzanie planu przed pracą: brak próby/odwołania, nieznany poprzednik, cykl, niepoprawny/za duży zapis, kolizje tylko zaplanowanych równoległych zapisów; sekwencyjny wspólny plik dozwolony — D2, D6, D8 · depends on P1 · proved by `go test ./internal/platform/specguard/... -run '^(TestMissingProof|TestDependencyCycle|TestParallelCollision|TestSequentialOverlapAllowed|TestMalformedAndOversizedPlan)$' -count=1`.
- [ ] P3. Uruchomienia z aktualnego planu: pełne stdout/stderr, pochodzenie, wejście przed/po, exit/predykat, atomowy zapis wyniku; odmowa starego/brakującego/przerwanego/niepełnego dowodu i exit-zero SKIP; szerokość odcisku z dokumentacją i wyjątki postępu speca — D3, D6–D8 · depends on P1/P2 · proved by `go test ./internal/platform/specguard/... -run '^(TestCurrentEvidence|TestStaleEvidence|TestNewAndDeletedFiles|TestRunChangedInput|TestMissingLog|TestInterruptedRun|TestExitZeroSkipIsUnproved|TestTruncatedOutputIsUnproved|TestDocumentationChangeInvalidatesEvidence|TestSpecProgressDoesNotInvalidateCode)$' -count=1`.
- [ ] P4. Integracja granic wykonanie/gotowość: także fix/continue, raw helper i feedback shortcut; jedna blokada całego worktree od walidacji przez publikację, odmowa równoczesnej operacji i bezpieczne recovery; sprawdzić plan INK-2 własnym kontrolerem — D2, D3, D5, D6, D8 · depends on P1–P3 · proved by `go test ./internal/platform/specguard/... -run '^(TestDirectDeveloperDenied|TestSyntheticFeedbackDoesNotAdvance|TestRawReadyDenied|TestPendingOwnerGateAllowsLocalHandoff|TestWorktreeWideContention|TestLiveLockRecoveryDenied|TestAbandonedRunNeedsNewIdentity)$' -count=1`.
- [ ] P5. Raport po wymaganiach, aktualna podstawa, legalne decyzje właściciela i trwała publikacja; prepare → końcowe zmiany → nowe lokalne próby → finalize; wznowienie po usunięciu extra, zmiana po końcowym teście odmawia close — D3, D4, D6, D8 · depends on P3/P4 · proved by `go test ./internal/platform/specguard/... -run '^(TestRequirementCoverage|TestFailedAndUnknownAreDifferent|TestOwnerException|TestOwnerTargetIdentity|TestCloseAfterPlanArchived|TestCloseResumesAfterDeletion|TestSourceChangeAfterFinalRunDeniesClose|TestPartialPublishIsNotReady)$' -count=1`.
- [ ] P6. Hook, Go launcher/CLI, instrukcje ról i instalacji, formaty oraz `just flow-one`, `flow-test` i jawne Bash/Zsh checks w `just gate`. Zachować stare sprawdzenia zapisów z poprawnymi nowymi fixture; bez produkcyjnej flagi obejścia. Usunąć tail z wykonawczego E2E i wymagać rzeczywistego nazwanego PASS — D1, D6, D8 · depends on P1–P5 · proved by `go test ./cmd/specguard/... -run '^(TestCLIContract|TestCommandsUseGuard|TestGateIncludesFlow|TestClarifyGrammarUnchanged|TestLauncherUsesCurrentSource)$' -count=1`, następnie `just flow-test`.
- [ ] P7. Próba całego narzędzia i wdrożenia na kopiach: minimalny fix, wznowienie, przyszła część starego planu, zachowane historyczne bajty/otwarte zobowiązania, brak automatycznych owner-only prób; pełne bramki produktu — D5, D6, D8 · depends on P1–P6 · proved by `go test ./internal/platform/specguard/... -run '^(TestFlowEndToEnd|TestResumeRejectsStaleEvidence|TestLegacyFuturePart|TestOwnerOnlyNeverExecuted)$' -count=1`, `just gate`, `just e2e`.

### Wymagania i bramki — wszystkie wyniki są jeszcze niewykonane

Poniższe ID są rejestrem rezultatów do raportu Q3, nie dowodem ich spełnienia. Kontrola strukturalna nie zastępuje przeglądu, czy What ma wszystkie wymagania; D1 nadal nie otrzymuje automatycznego PASS zrozumienia.

| ID | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| R1 / G1 | Niekompletny, cykliczny lub sprzeczny równoległy plan odmawia wykonania; poprawny sekwencyjny i minimalny przyjęty fix przechodzą | local — tymczasowe repo/fake vault | `just flow-test` | — |
| R2 / G2 | Aktualne rzeczywiste wyniki są wymagane przy gotowości i wznowieniu; nowe/usunięte pliki, zwykły dokument, kontrakt, brak logu, SKIP/przerwa/utrata wyniku nie są sukcesem | local — tymczasowe repo/fake vault | `just flow-test` | — |
| R3 / G3 | Bezpośredni bump/ruch karty i znacznik feedback nie omijają kontroli; częściowy zapis nie publikuje sukcesu | local — fault injection | `just flow-test` | — |
| R4 / G4 | Każde wymaganie ma wynik/podstawę; brak owner-only próby nie jest held; close sprawdza nowe końcowe drzewo po ADR/plan item/usunięciu extra/cut speca i bezpieczne wznowienie | local — fake owner records, brak prawdziwych prób paid/device | `just flow-test` | — |
| R5 / G5 | Przyszła część starego speca ma przyjęty plan i świeże wyniki; historia/Clarify i wcześniejsze otwarte zobowiązania są zachowane | local — kopie fixture, nie rzeczywisty INK-1 | `just flow-test` | — |
| R6 / G6 | Nowy kod Go przechodzi test/lint, stare sprawdzenia flow pozostają w Bash/Zsh, provenance jest czyste | local | `just gate` | — |
| R7 / G7 | Pętla produktu rzeczywiście wykonała TestE2E_AskToDelivery i pakiet e2e z PASS, pełnym logiem oraz exit 0; SKIP/ucięcie nie zalicza | local — obecne realne etapy i istniejące stand-iny | `just e2e` bez tail | — |
| R8 / G8 | Dwie sesje różnych speców w tej samej kopii nie omijają wspólnej blokady; live lock nie jest usuwany, porzucony przebieg nie dziedziczy sukcesu | local — deterministyczny test dwóch procesów | `just flow-test` | — |

**Nie zmieniamy:** produktu i historii INK-1, gramatyki Clarify/Answer/Decisions/Log, zasady pisma jako danych, prawa właściciela do decyzji i uruchamiania prób paid/device. Kontrola nie dowodzi jakości testów ani nie jest ochroną przed celowym fałszowaniem plików przez proces z tymi samymi uprawnieniami.

**Stan środowiska, 2026-11-04:** dostępne i zweryfikowane: Go 1.27.3 (mise), golangci-lint 2.15.0 (/Users/mkubaszek/go/bin/golangci-lint), Typst 0.15.1 (/opt/homebrew/bin/typst). Q9=B: narzędzia udostępnił właściciel; Q10=A: GPT-6.1/high dla ról INK-2. Baseline Go/worker i E2E wykonano z krótkim fizycznym TMPDIR na macOS; pełny gate ujawnił istniejące uwagi lintowania. To nie jest wynik nowych kontroli; przed commitem nadal pełny `just gate`, na koniec fazy rzeczywisty `just e2e` PASS.


## Clarify

Najpierw cel: chcemy, żebyś mógł podejmować decyzje o pracy agentów bez odgadywania ich technicznego języka. Poprawę sposobu wyjaśniania wprowadzamy już na Twoje polecenie. Poniższe wybory dotyczą osobno tego, jakie dodatkowe kontrole warto zbudować. **Wszystkie Q1–Q8 mają odpowiedzi. Q1–Q4=A; wybory projektowe: Q5=B, Q6=A, Q7=A, Q8=A. Odpowiedzi i daty są przy pytaniach; historyczne alternatywy pozostają dla uzasadnienia decyzji.**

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

## Decisions
- D1 — Jak przedstawiać pytania właścicielowi? → Wyjaśniać problem, dlaczego warto działać, proponowaną zmianę, przykład i konsekwencje opcji; użyć skills pisania/prezentowania/uczenia i poprawić INK-2 od razu — owner, 2026-11-03: „Jest zbyt mało kontekstu”; „Ma być to efektywne […] ale proste do zrozumienia”. Nie jest to odpowiedź na Q1–Q4.

- D2 — Czy sprawdzać plan przed rozpoczęciem pracy? → A, automatycznie sprawdzać kompletność i spójność zapisanego planu przed wykonaniem; bez monitorowania późniejszych edycji — owner, 2026-11-03: "A". Odpowiedź dotyczy ostatnio przedstawionego Q2, nie pozostałych pytań.

- D3 — Czy wymagać aktualnego sprawdzenia pracy przed zgłoszeniem gotowości? → A, wymagane aktualne wyniki dla obecnego kodu, także po wznowieniu; bez automatycznego uruchamiania prób właściciela — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D4 — Jak rozliczać odbiór pracy? → A, osobny wynik i podstawa oceny dla każdego uzgodnionego wymagania: potwierdzone, nie działa lub jeszcze niesprawdzone — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D5 — Kiedy stosować nowe kontrole? → A, do nowych speców i następnych części otwartych prac, z uzupełnieniem i akceptacją ich planu przed wykonaniem, bez zmiany historii INK-1 — owner, 2026-11-03: "q3 A Q1 A Q4 A".
- D6 — W czym zbudować kontrolę planu i wyników pracy agentów? → B, osobny program w Go, bez nowych bibliotek; właściciel wskazał Go jako rdzeń aplikacji. Nie zmienia to zakresu modułu OCR ani nie włącza kontrolera do agentink-service — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D7 — Jak przygotowywać wejście końcowych sprawdzeń? → A, odcisk faktycznej treści kopii roboczej bez wymagania przygotowania całego zestawu do commita; szeroki zakres wejść i wyjątki postępu speca jak w Q6 — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D8 — Czy przyjąć plan kontroli i jej prób? → A, plan P1–P7 i bramki G1–G8; to plan narzędzia procesu, nie implementacji OCR — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D9 — Kto buduje tę zmianę? → A, jeden wykonawca oraz osobny świeży recenzent; nie jest to zakaz równoległej pracy w przyszłości — owner, 2026-11-03: "q5 B golang bedzie corem aplikacji q6 A q7 A q8A".
- D10 — Jak wykonać wymagające Opus role INK-2 w tej sesji? → A, dopuścić GPT-6.1/high dla developera, świeżego niezależnego recenzenta i QA w INK-2; bez zmiany polityki innych speców, globalnej konfiguracji lub modelu OCR — owner, 2026-11-04: "go zainstalowne przez mise q10A".
- D11 — Kto przygotuje brakujące narzędzia? → B, właściciel udostępnił Go, linter i Typst; ścieżki i wersje zweryfikowano, bez zgody na dodatkowe instalacje — owner, 2026-11-04: „go zainstalowne przez mise q10A”; „Q nt info installed /Users/mkubaszek/go/bin/golangci-lint zainstalowane”; „zainstalowane”.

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
