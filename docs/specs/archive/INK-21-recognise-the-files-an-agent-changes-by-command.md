---
id: INK-21
title: Recognise the files an agent changes by command
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-21-recognise-the-files-an-agent-changes-by-command
created: 2026-12-19
updated: 2026-12-22
tags: [spec/INK-21, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-21 — Recognise the files an agent changes by command

## Summary
Hub nie rozpoznaje plików, które agent zmienia komendą w terminalu. Claude Code zapisuje teraz pliki właśnie tak, więc po commicie jego zmiany znikają z zakładki Zmiany, razem z notką „Kluczowy moduł”.

Zmierzone w INK-17 (2026-12-19):
- W czterech najnowszych misjach Claude'a (od 2026-12-18 21:01) hub rozpoznał 0 zapisów przy 187, 1175, 635 i 1009 wywołaniach `Bash`. Misje agy i pi są rozpoznawane.
- Misja `01MA797T0APTED4XEEPSPMH124` zrobiła commit `b397df3` z 53 plikami, a jej zakładka Zmiany pokazuje 3 inne.

Dziś rozpoznawane są tylko zapisy narzędziem do plików (`internal/agents/domain/changes.go`). Przed commitem plik jest na liście jako „autor nieznany”, po pushu widać go w „Co wyszło”.

Do rozstrzygnięcia: skąd hub ma wiedzieć, czyja to zmiana (np. commity zrobione w trakcie misji), i co z dwiema misjami naraz w jednym katalogu.

Decyzja ownera: INK-17, QA 2 A, „Zamykamy INK-17, na to otwieramy osobny spec” (2026-12-19).

## Plan

## Log
- 2026-12-19 18:29 — spec opened on `main`, from INK-17
- 2026-12-19 18:29 — level medium — spec: one decision about who wrote a file, in the agents and app contexts; the analyst checks tripwire 5
- 2026-12-22 13:28 — merged into INK-27 (owner: „INK-27 wraz z INK-21 jako jedno”)
