# Rekonesans: marshal-factory-v2 i co z niego wziąć do AgentInk

Data: 2026-12-22 · AgentInk: `develop` c32188b (drzewo z niezatwierdzonymi zmianami) · Wzorzec: [ski043/marshal-factory-v2](https://github.com/ski043/marshal-factory-v2) @ `641b310`, licencja MIT

**Korekta z 2026-12-22:** pierwsza wersja opisywała `develop`. Punkty 2.1, 2.4, 2.5, tabela w 3 oraz punkty 4 i 6 są sprawdzone ponownie na `main` 3053850, gdzie część luk jest już zamknięta (INK-20, INK-22).

Ścieżki `M:` prowadzą do repo wzorca, pozostałe do AgentInk. Analiza powstała z czytania kodu. Nie uruchamiałem ani kodu, ani testów wzorca.

**Pochodzenie (ADR 0003):** bierzemy pomysły, nie kod. MIT pozwala na więcej, ale reguła 3 ADR 0003 nie dopuszcza wklejonych fragmentów.

## 1. Czym jest wzorzec

Fabryka, która zamienia zgłoszenia (formularz, GitHub, Linear, Slack) w pull requesty. Każde zadanie dostaje sandbox na Render, a agent (Claude Code, Codex, Cursor, Grok) działa w nim przez ACP (Agent Client Protocol). Stan to log zdarzeń w Postgresie i projekcje.

| | marshal-factory-v2 | AgentInk |
|---|---|---|
| Użytkownik | zespół, chmura | jeden właściciel, lokalnie |
| Agent | bez nadzoru, w sandboxie, wszystkie narzędzia dozwolone | interaktywne CLI w panelu Rex, na maszynie właściciela |
| Jednostka pracy | zadanie → gałąź → PR | spec → misja |
| Mocna strona | odporność na awarie, jawny wynik pracy, bramka merge | jakość decyzji: rundy, rekomendacje, stemple, spec-flow, e-ink |

Nie ma sensu kopiować produktu. Warto wziąć to, co robi z niezawodnością i z końcem pracy agenta, bo tam mamy największe luki.

## 2. Co wziąć najpierw

### 2.1 Trwałe dostarczanie odpowiedzi (rozmiar M)

- **U nas:** po `AnswerConfirmed` budzenie agenta trafia do kolejki w pamięci, bez automatycznych ponowień (`internal/agents/deliveranswer/worker.go`), a `bus.React` nie działa przy odtwarzaniu logu (`internal/platform/bus/bus.go`). Restart `inkd` w złym momencie zgubi dostarczenie. Błąd widać w panelu i można ponowić go ręcznie (ADR 0023), ale zawsze do tego samego panelu Rex.
- **Pomiar na żywym logu (2026-12-22):** przed poprawką INK-22 (2026-12-19, 20:40 UTC) 20 wybudzeń dostarczonych i 109 nieudanych, po niej 96 i 2. Główną przyczyną był błąd adresowania w `inkd`, a nie znikające panele, jak podawała pierwsza wersja. Oba późniejsze błędy to pytania z nocy, na które odpowiedź przyszła rano, gdy panelu już nie było. 11 odpowiedzi bez wyniku pochodzi z 2026-12-15, sprzed pierwszego zapisanego wyniku, więc nie dowodzi zgubienia. Odebranie odpowiedzi nie zostawia zdarzenia.
- **U nich:** efekt ma identyfikator wyliczony z przyczyny. Zapisują start z dzierżawą, wykonują, zapisują wynik. Limit to 6 prób z odstępem od 30 s do 15 min (`M:packages/core/src/effects.ts:163`).
- **Propozycja:** przy starcie złożyć z logu odpowiedzi potwierdzone, ale niedostarczone, i wznowić je z tym samym identyfikatorem. Powtórka jest prawie nieszkodliwa, bo budzenie niesie tylko ID. Potrzebna jest data graniczna, żeby pierwszy start po wdrożeniu nie obudził agentów starymi odpowiedziami.
- **Uwaga:** ich dzierżawa nie jest odnawiana, więc wywołanie dłuższe niż 5 min może się nałożyć na następne. U nas limit czasu komendy musi być krótszy niż dzierżawa.
- To pierwszy, samodzielny kawałek planowanego INK-7 (`docs/architecture/agent-runtime-and-durable-workflows.md:19`).

### 2.2 Misja kończy się raportem, nie kodem wyjścia (rozmiar M)

- **U nas:** `MissionFinished` niesie kod wyjścia i nieużywany `Trace` (`internal/agents/domain/missions.go:113`).
- **U nich:** agent ma dwa narzędzia MCP: `report_stage` (etap, jedno zdanie, ewentualnie pytanie) i `request_pr` z samooceną: jak zrozumiał zadanie, jakie przyjął założenia, czy jest pewny i dlaczego nie (`M:packages/driver/src/report-mcp/main.ts`, `M:packages/core/src/assessment.ts:33`).
- **Propozycja:** `ink mission report` plus to samo w naszym MCP. Pola: interpretacja, założenia, co uruchomiono i co wyszło, czego nie sprawdzono, pewność z powodem. Raport tworzy pozycję „do przeglądu” w Inboxie i zasila podsumowanie zmian, które w INK-13 zostało prototypem.
- **Uwaga:** pewność to deklaracja agenta. Pokazujemy ją obok dowodów z hooków (komendy i ich kody wyjścia), nigdy zamiast nich.

### 2.3 Reguła „kiedy pytać, a kiedy decydować” (rozmiar S)

- **U nas:** skill `ink` i preambuła misji mówią, *jak* pytać, ale nie *kiedy*.
- **U nich:** krótka definicja blokady: pytaj, gdy wybór zmienia to, co widzi użytkownik, a zadanie, kod i dokumentacja go nie rozstrzygają (kontrakt API, wartości domyślne, treść ekranu, dwa odczytania zadania, brak sekretu). Resztę agent ustala sam i zapisuje jako założenie (`M:packages/driver/src/bin/skills/factory/SKILL.md`).
- **Propozycja:** własna wersja w `.agents/skills/ink/SKILL.md` i w preambule (`internal/agents/domain/skills.go`), z jednym przykładem. Założenia trafiają do raportu z 2.2.

### 2.4 Punkt bazowy i izolacja misji (S, potem L)

- **U nas:** widok zmian porównuje z commitem startowym tylko pliki, których edycję zapisał hook, a resztę z `HEAD` (`internal/app/mission_changes.go`). Claude Code zapisuje pliki komendami, więc zatwierdzona praca znika z przeglądu (INK-21: 0 rozpoznanych zapisów na 3006 wywołań `Bash`). Misje działają w folderze projektu, a limit równoległości jest tylko globalny, więc dwie misje mogą pisać po tych samych plikach.
- **U nich:** jeden sandbox i jedna gałąź na próbę. Diff liczony jest względem bazy w osobnym, tymczasowym katalogu git, bez hooków i konfiguracji użytkownika, i nie zmienia `.git` agenta (`M:packages/driver/src/bin/lens.ts:34-105`).
- **Propozycja:**
  1. **S:** zapisać SHA w `MissionLaunching`, czyli zanim agent ruszy, i liczyć od niego cały diff. Dziś commit startowy jest zgadywany z czasu utworzenia misji. INK-13 ma to na liście rzeczy otwartych (pod nazwą `MissionStarted`, ale takiego zdarzenia nie ma).
  2. **L, nowy ADR:** opcjonalny worktree i gałąź na misję oraz limit na projekt.

### 2.5 Inbox jako czysta funkcja stanu (rozmiar M)

- **U nas:** w „Needs you” są pytania i misje czekające na zgodę lub na prompt. Misje nieudane są wykluczone jako zakończone (`InboxAt`, `internal/agents/domain/missions.go`), niedostarczona odpowiedź ma plakietkę tylko w „Answered” i „All”, a czekających misji nie da się odrzucić.
- **U nich:** pozycji się nie zapisuje, tylko wylicza. Klucz odrzucenia zawiera fakt, którego dotyczy (`rodzaj:zadanie#próba:instancja`), więc nowy fakt przywraca pozycję (`M:packages/core/src/inbox.ts:76`).
- **Propozycja:** dodać rodzaje: misja nieudana, raport do przeglądu, odpowiedź niedostarczona. Odrzucanie z takim kluczem.
- **Czego nie powtarzać:** u nich zadanie ma tylko jedną pozycję naraz, więc „utknęło” zasłania otwarte pytanie.

### 2.6 Czyszczenie tekstu agenta w panelu (rozmiar S)

- **U nas:** `inert()` chroni tylko wyjście `ink mission show` (`cmd/ink/mission.go:401`) i nie obejmuje znaków bidi ani zero-width. W panelu nie znalazłem odpowiednika.
- **U nich:** jedna funkcja usuwa ANSI i znaki sterujące, a niewidoczne pokazuje jako `⟦U+202E⟧` (`M:packages/core/src/sanitize.ts:25`). Sekrety wykrywa także wtedy, gdy są rozdzielone niewidocznymi znakami.
- **Propozycja:** wspólny pakiet w `internal/platform`, używany przez CLI i API. Ważne przy przeglądzie diffów, bo znaki bidi potrafią ukryć zmianę w kodzie.

## 3. Co wziąć później

| Pomysł | U nich | U nas | Rozmiar |
|---|---|---|---|
| **Tryb Trial** dla decyzji automatycznych | zapis „scaliłbym” z powodami, bez działania | pasuje do Shadow Mode w INK-9. Dodać to, czego nie znalazłem u nich: porównanie z decyzją właściciela | M |
| **Jedna funkcja dozwolonych akcji** | `jobActions()` zwraca „tak” albo powód odmowy. UI to rysuje, serwer egzekwuje (`M:packages/core/src/board.ts:271`) | `MissionActions(state)` w domenie, wynik w API, mniej warunków w JS | M |
| **Punkty awarii w testach** | 15 nazwanych punktów w turze i 11 w zadaniu. Test przerywa w każdym i wymaga tego samego wyniku co bez awarii (`M:apps/workflows/src/turn/crash.ts`) | testy urwanej linii i restartu już są, nazwanych punktów brak. Wprowadzić razem z 2.1 | M |
| **Kontrola projekcji** | odtworzenie do tabel tymczasowych i porównanie kolumna po kolumnie | DuckDB budujemy od nowa przy starcie, ale nikt nie porównuje. Test w `just e2e` | S |
| **Właściciel typu zdarzenia** | wrażliwe typy zapisuje tylko wskazana funkcja (`M:packages/db/src/store.ts:110`) | reguła w `internal/arch/arch_test.go`, bez zmian w `eventlog` | S |
| **Skill `verify`** | jednorazowa instancja, skrypty Playwright, mapa funkcji, dowody w katalogu przebiegu | mamy `smoke-rex-rehearsal` bez przeglądarki. Tymczasowy `inkd` z fałszywym Rex i `agent-browser` odciążyłby aktora qa | L |
| **Hook Stop z lintem** | nie pozwala skończyć, gdy typecheck lub lint nie przechodzi | tylko dla zmienionych plików `.go`, inaczej spowolni każdą turę | S |
| **Ramka przerwania** | „to nie była odmowa, kontynuuj” oraz stany zapisane → dostarczone → zastosowane | wysyłanie tekstu do misji już jest, brakuje ramki i stanu | S |
| **Ponowienie z notatką** | nowa gałąź, w prompcie powód porażki i notatka | `reopen` działa, ale UI wysyła `{}` (`reopenMission` w `internal/web/assets/app/mission-dialog.js`) | S |
| **Zużycie** | trzy rodzaje: koszt, tokeny, niemierzone. Brak danych nigdy nie jest pokazany jako 0 | `RunTrace` jest pusty. Najpierw sonda, skąd brać tokeny dla claude, agy i pi | M |
| **Test linków w dokumentacji** | sprawdza linki względne w plikach Markdown | brak. Przy okazji test unikalności ID, bo `main` i `develop` mają różne specy pod `INK-14` i `INK-17`–`INK-24` | S |

**ACP jako kolejny `Runtime`** to osobna, większa decyzja. Dałby strumień zdarzeń, anulowanie i wznowienie sesji bez zależności od terminala i mógłby zastąpić część planowanego `APIRuntime`. Dwa zastrzeżenia:

- U nich tylko Claude ma nagraną prawdziwą turę. Fixture'y Codex, Cursor i Grok to błędy fałszywych kluczy.
- Ich sterownik zatwierdza każde narzędzie, bo granicą jest sandbox (`M:packages/driver/src/bin/core.ts:502-513`). My go nie mamy, więc zgody musiałyby iść do Inboxu.

Proponuję najpierw sondę z jednym agentem, potem ADR.

## 4. Czego nie brać

- **Render, Postgres, Workflows, role i passkeys:** rozwiązują problemy zespołu w chmurze.
- **Automatyczny merge:** nowe repo ma u nich domyślnie `auto` (`M:packages/core/src/repo-policy.ts:21`), a wyniki kontroli z przepisu repo nie blokują scalenia. U nas decyzja zostaje po stronie właściciela.
- **Proxy mierzące koszt:** cennik wpisany w kod i listy dozwolonych nagłówków, które może zepsuć aktualizacja CLI.
- **Kasowanie zdarzeń po 90 dniach:** kłóci się z naszym logiem jako źródłem prawdy. Samo archiwizowanie jest w porządku.
- **Slack i Linear:** brak takiej potrzeby w naszych planach. Jeśli kiedyś dojdzie GitHub Issues, dobry jest ich podział na czysty parser wejścia i osobny kanał odpowiedzi.

## 5. Gdzie jesteśmy dalej

Ich pytanie to tekst i 2–3 opcje, po jednym na zadanie. Nie ma rekomendacji, rund ani stempli dla kroków krytycznych. Znaczniki „obejrzane” giną po odświeżeniu, u nas są zapisywane w przeglądarce. Nie mają też odpowiednika naszych workflow definiowanych danymi ani oddzielnej roli krytyka.

## 6. Podział na specy

Kolejność: INK-25, INK-26, INK-27. INK-26 korzysta ze stanu „niedostarczona” z INK-25. Zadania 1–3 z INK-27 (czyszczenie tekstu, commit startowy, zapisane komentarze) nie zależą od pozostałych specy i po INK-22 to one zamykają największą zmierzoną lukę.

| Spec | Co obejmuje |
|---|---|
| [INK-25](../specs/INK-25-durable-delivery-and-hub-reliability.md) niezawodność | 2.1, punkty awarii, kontrola projekcji, właściciel typu zdarzenia, a także osierocone panele, kopia do Obsidiana, archiwum aktywności i odczyty zdrowia |
| [INK-26](../specs/INK-26-mission-report-control-and-inbox.md) koniec misji i Inbox | 2.2, 2.3, 2.5, dozwolone akcje, ramka przerwania, ponowienie z notatką, zużycie, sonda ACP, Trial jako raport dla INK-9, powiadomienia |
| [INK-27](../specs/INK-27-mission-isolation-change-review-and-verification.md) izolacja i przegląd | 2.4, 2.6, zapisane komentarze i koniec przeglądu z INK-13, skill `verify`, hook z lintem, testy linków i ID |

Poza specami zostaje tylko to, co w punkcie 4.

## 7. Rozbieżności u nich między dokumentacją a kodem

Przydatne, jeśli ktoś będzie czytał ich dokumenty jako wzorzec:

- `docs/architecture.md` opisuje `resume_context` z podsumowaniem utraconej sesji. W kodzie nie ma podsumowania, jest tylko powtórzone zadanie, gałąź i polecenie przeczytania `git log`.
- `trustedEdits` (ochrona skryptów testowych) nie ma wywołania poza własnym testem.
- README obiecuje cofnięcie scalenia, które zepsuło `main`. Kod cofa tylko wtedy, gdy ta sama kontrola była wcześniej ukończona i nie była czerwona.
- Zestaw testów awaryjnych na żywo istnieje, ale nie znalazłem zapisu pełnego przebiegu.
