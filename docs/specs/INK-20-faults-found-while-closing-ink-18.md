---
id: INK-20
title: Faults found while closing INK-18
step: analyst
status: todo
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-20-faults-found-while-closing-ink-18
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-20, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-20 — Faults found while closing INK-18

## Summary
Usterki znalezione w recenzjach INK-18, wszystkie starsze niż INK-18 poza punktem 11. Nic z tego nie jest jeszcze naprawione.

**Okno startu misji** (`internal/web/assets/app/mission-dialog.js`, `attachments.js`)
1. Po nieudanym starcie okno odsyła do błędu "above", a pole `#m-form-error` jest ukryte.
2. Start w trakcie wysyłania pliku uruchamia misję bez tego pliku.
3. Nieudane wysłanie pliku zostawia otwarte, opróżnione okno; zamknięcie okna w trakcie wysyłania pomija przejście do misji.
4. Starsze, jeszcze trwające odświeżenie listy może zgubić zaznaczenie nowej misji.
5. Wybór folderu: poprawka nie ma testu, a `runLinuxFolderPicker` każdy błąd zgłasza jako "cancelled".

**Zdarzenia agentów** (`internal/agents`)
6. Rozszerzenie Pi: przy wolnym `ink` przeładowanie miesza starą i nową kolejkę, a wyjście gubi zdarzenia (recenzent zmierzył 3 z 8 dostarczonych). Test ma podniesione limity, więc tego nie pokazuje.
7. `domain/hook_install.go:79,:161`: plik ustawień z samym `null` kończy się paniką.

**Knowledge i Steward**
8. `internal/steward/domain/vault.go:341`: odrzucona zmiana konfiguracji stosuje się częściowo (`permission_mode`) i potem trafia na dysk.
9. `internal/knowledge/manage/handler.go:361`: `findSpec` sięga po spec innego projektu i łączy jego ścieżkę z katalogiem tego projektu.
10. `internal/knowledge/domain/report.go:363`: grupy o równej liczbie i nazwie zmieniają kolejność między przebiegami.
11. `internal/knowledge/domain/spec_context.go:89` (od INK-18): spec podpięty dowiązaniem bezwzględnym wewnątrz repozytorium jest pomijany bez komunikatu.

**Drobne**
12. Górna granica puli w teście `deliveranswer` nigdy nie zadziała; `buildSmartRoadsAndBridges` wybiera cel zapasowy według kolejności mapy.

## Plan

## Log
- 2026-12-19 15:43 — spec opened on `main`, from INK-18
- 2026-12-19 15:43 — level medium — spec: several areas, each fault small, some need a decision
- 2026-12-19 18:30 — from INK-17: the Polish panel shows the hub's refusals in English (internal/web/assets/app.js:260, 290, 851, 2246)
- 2026-12-19 18:30 — from INK-17: no automatic test for the DOM part of the Modules window's close guard, nor for a dependency read that runs into its 2 s limit
- 2026-12-19 21:41 — from INK-22: a failed wake (DeliveryFailed) is shown nowhere in the panel; the owner sees a confirmed answer and an agent that does not move
