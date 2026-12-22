---
id: INK-23
title: Zen Mode prototype for focused work on active agents
step: done
status: done
mode: subagents
level: medium
branch: main
repo: agentink
vault: Tickets/INK-23-zen-mode-for-focused-agent-work
created: 2026-12-21
updated: 2026-12-21
tags: [spec/INK-23, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-23 — Zen Mode prototype for focused work on active agents

## Summary
Tryb skupienia **Zen Mode** dla panelu przeglądarkowego AgentInk: jednym skrótem (`⌘\` / `Ctrl+\` lub przyciskiem `Zen`) ukrywa rozpraszacze pełnego panelu i pozwala pracować na aktywnych agentach w poziomych tabach (przeciąganych myszką, z klawiaturą w stylu Neovim `gt`/`gT`/`{N}gt`/`g0`/`g$`/`g<`/`gc`/`gs`/`gd`/`gx`/`<`/`>`/`?`), przełącznikiem `Chat | Stream | Diff` w każdym tabie, uczciwą klasyfikacją 5 stanów (w tym wykrywaniem pozornego `running` dla `ended`/speca `done`/`blocked`/ciszy ≥ 3 min), dolnym paskiem **Etap pracy**, wybierakiem komend (`Orders` + 5 akcji slash), kartą decyzji `agentink-cli ask` inline oraz zadokowanym Stewardem z boku (0 px szczeliny, ciepła sesja `ADR 0023`), bez naruszania 9 widoków, CSP ani `internal/pages/`.

## Shipped
- `9f03c45` feat(web): add Zen Mode focused agent workspace (INK-23)
- Live w `internal/web/` (`#zen-toggle-btn`, `#view-zen`, `10-zen.css`, `zen-state.js`, `zen-controller.js`, rozszerzony `mission-timeline.js`, SSE `'OrdersUpdated'`, integracja `steward.js`/`steward-tools.js`); Faza 1 prototyp v3 w `.data/qa/INK-23/prototype/` i `~/Downloads/ink-23-zen-mode-prototype.zip`.
- CI: brak (lokalne `just gate`, `just e2e`, `internal/web`, `internal/pages` i żywy `bin/agentink-service` `1440×900` / `390×844` wszystkie ✅).

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | Faza 1 prototyp HTML v3 (`impeccable` *Operate*, CSP `0` dopasowań, `Chat\|Stream\|Diff`, drag-reorder, Neovim, pasek Etap pracy, bez `PL/EN` w pasku Zen) + akceptacja właściciela | local (`agent-browser` + odbiór) | `rg` CSP + `agent-browser` `1440×900` & `390×844` | ✅ `rg` = 0; `0` błędów; `overflowX: false`; `stewardGapPx: 0`; zaakceptowany i spakowany do `~/Downloads/ink-23-zen-mode-prototype.zip` |
| G2 | Silnik stanu, grupowanie osi czasu i kontroler DOM Zen Mode (5 stanów + stale-running, komendy terminalne, 2h/FIFO-20, drag/Neovim, `Orders`/`{{var}}`, `wait_keys`, `GET /v1/questions/{id}` + `fetchSeq` + `critical`) | local | `just web-test` | ✅ `exit 0` · `167/167` PASS (`0` failed, `0` skipped) |
| G3 | Ścisły CSP, 9 widoków, 6 `.area-views`, 9 `.explain-btn`, `#profile-lang-bar` tylko w `#profile-dialog`, inwarianty `INK-23` | local | `TMPDIR=/private/tmp go test ./internal/web/... -count=1` | ✅ `exit 0` · `32/32` PASS (`INK11StrictCSPWalkAndAreaViewsInvariants`, `INK23ZenModeInvariants`) |
| G4 | Cała bramka repozytorium (`test`, `lint`, `provenance`) | local | `TMPDIR=/private/tmp just gate` | ✅ `exit 0` · wszystkie pakiety Go, `worker`/`scout-lab`, `167/167` Web, `golangci-lint` `0 issues`, `provenance: clean` |
| G5 | Nienaruszone szablony e-ink Typst (`internal/pages/`) i pełny kontrakt E2E | local | `TMPDIR=/private/tmp go test ./internal/pages/... -count=1 && TMPDIR=/private/tmp just e2e` | ✅ `exit 0` · `internal/pages` i `e2e` PASS (`37.038s`) |
| G6 | Żywy przebudowany `bin/agentink-service` desktop `1440×900`: `#zen-toggle-btn`, 5 stanów, `stewardGapPx: 0`, kontekst Stewarda, odpowiedź `agentink-cli ask` inline (`HUB_Q_STATUS=confirmed A`), Neovim `gt`/`gs`/`gd`/`gc`, CodeMirror `Diff 50`, przypięty `Finished` przez `reload` i `×`, Dark theme, powrót do 9 widoków | local (izolowany `bin/agentink-service` + `agent-browser`) | `agent-browser` `1440×900` na `127.0.0.1:18093` | ✅ `0` błędów konsoli; `overflowX: false`; `langToggleInZenTopbar: 0`; `stewardGapPx: 0`; `HUB_Q_STATUS=confirmed A`; `.data/qa/INK-23/qa-g6-{desktop,diff,dark}.png` |
| G7 | Żywy przebudowany `bin/agentink-service` mobile `390×844` | local (izolowany `bin/agentink-service` + `agent-browser`) | `agent-browser` `390×844` na `127.0.0.1:18093` | ✅ `0` błędów konsoli; `mobileOverflowX: false` (`390/390`); `.data/qa/INK-23/qa-g7-mobile.png` |

## Decisions
- `Q1 → A`: Faza 1 klikalny prototyp HTML (`.data/qa/INK-23/prototype/`) + odbiór właściciela → Faza 2 port 1:1 do `internal/web/` · ADR: none (odwracalny tryb UI, precedens `INK-11`).
- `Q2 → A`: Wybierak komend łączy 5 szybkich akcji slash + zapisane szablony `Orders` (ze wstawianiem na `{{var}}`) + pole tekstu i załączników `@plik`/zrzut.
- `Q3 → A`: 5 stanów na poziomych tabach (`Decyzja!`, `Czeka`, `Pracuje`, przypięte `Zakończony` i `Zatrzymany` aż do `×`) + scalone „Złapane komendy” (także po zakończeniu misji z `activity`) + licznik ciszy i uczciwa detekcja pozornego `running`.
- `Q4 → A`: Pojedyncza oś ze zwijanymi grupami narzędzi (`Chat`), surowym podglądem (`Stream`), skalowalnym `Diff` z filtrem plików, inteligentnym scrollem (`↓ N nowych`) oraz dolnym paskiem **Etap pracy**.
- `Q5 → A`: Karta decyzji `agentink-cli ask` inline na górze aktywnego tabu (`GET /v1/questions/{id}` + `fetchSeq`, ochrona `critical`, `roundBanner` + „Pełna runda”, „Zapytaj Zarządcę”) obok żywego Stewarda.
- `Q6 → A`: Domyślnie wszyscy aktywni agenci ze wszystkich projektów (z filtrem `Wszystkie | <projekt>`) + przypięte zakończone z ostatnich 2 h (FIFO 20) pamiętane przez `⌘R` aż do `×` / `Zamknij zakończone`, z przeciąganiem tabów myszką i skrótami Neovim.
- `Q7 → A`: Przycisk `Zen` + `⌘\` (`Ctrl+\`) + zapamiętywanie `#zen` w `localStorage` (z pierwszeństwem jawnego `#hash` na starcie); Steward zachowuje stan i ciepłą sesję (`ADR 0023`); brak przełącznika `PL/EN` w pasku Zen (wyłącznie `#profile-dialog`).

## Open
- Przeniesienie wybranych wzorców Zen Mode (np. uczciwej detekcji pozornego `running` / `isIdleStale` przy ciszy ≥ 3 min i `specDoneWhileOpen`) również do pełnego widoku `Missions` — do osobnego lekkiego speca na życzenie właściciela.
- Synchronizacja notatek `04-developer.md`, `05-qa.md` i usunięcie `summary.md` w vaulcie Obsidian `Manager` (Obsidian był zamknięty w trakcie zamykania; pliki w repo są kompletne).

Working notes: `git show 9f03c45:docs/specs/INK-23-zen-mode-for-focused-agent-work.md` · vault `Tickets/INK-23-zen-mode-for-focused-agent-work/`

## Log
- 2026-12-21 12:07 — spec opened on `main`
- 2026-12-21 12:07 — level medium — spec: new UI mode over existing agents/steward/inbox surfaces; analyst checks tripwires
- 2026-12-21 12:07 — analyst started
- 2026-12-21 12:11 — 4 questions waiting on the user (ink23-a1)
- 2026-12-21 12:18 — answered (ink23-a1: Q1-Q4 = A)
- 2026-12-21 12:18 — analyst done: scope locked (Q1-Q4 = A: prototype -> sign-off -> 1:1 panel port)
- 2026-12-21 12:18 — researcher started
- 2026-12-21 12:20 — researcher done: verified all UI/API/SSE/Steward/CSP constraints in internal/web and platform/api (no backend schema changes needed)
- 2026-12-21 12:27 — architect started
- 2026-12-21 12:47 — 3 questions waiting on the user (ink23-arch-r1)
- 2026-12-21 12:51 — answered (ink23-arch-r1: Q5-Q7 = A)
- 2026-12-21 13:04 — architect done: 7 tasks + .architecture.md (Q5-Q7 = A)
- 2026-12-21 13:15 — waiting for owner visual sign-off on Phase 1 prototype (ink23-proto-signoff)
- 2026-12-21 13:23 — updating Phase 1 prototype with Chat/Stream/Diff, drag-reorder, and Neovim tab keys
- 2026-12-21 13:29 — waiting for owner visual sign-off on Phase 1 prototype v2 (ink23-proto-signoff-r2)
- 2026-12-21 13:32 — updating prototype v3: remove PL/EN from topbar, replace bottom changes strip with work-stage + compact diff summary
- 2026-12-21 13:39 — waiting for owner visual sign-off on Phase 1 prototype v3 (ink23-proto-signoff-r3)
- 2026-12-21 13:46 — prototype v3 approved; starting Phase 2 Wave 2 parallel build (Slice A || Slice B)
- 2026-12-21 17:42 — all 7 gates G1-G7 green; waiting on owner commit-order choice (ink23-close-commit)
- 2026-12-21 17:45 — closed
