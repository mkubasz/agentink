---
id: INK-14
title: Rule-based dynamic village generator, procedural map terrain, and Feudal Japan theme
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-14-rule-based-dynamic-village-and-feudal-japan-theme
created: 2026-12-18
updated: 2026-12-18
tags: [spec/INK-14, step/done, branch/main, status/done, area/village, area/web]
---
<!-- spec-card -->

# INK-14 — Rule-based dynamic village generator, procedural map terrain, and Feudal Japan theme

## Summary
Wioska oparta o twarde zasady rozstawu budynków (bez nakładania się domków i etykiet), dynamiczną liczbę kafelek rosnącą wraz z liczbą budynków, proceduralne generowanie samej mapy (teren, rzeka, mosty, skarpy, drzewa, ścieżki) oraz nowy motyw Japonii dawnych okresów (Edo/Sengoku) obok dotychczasowej leśnej wioski („Leśny zielnik”).

## Plan

**Delivers:** Rule-based village placement & terrain validation, dynamic `8×8`–`14×14` grid scaling with building count, full procedural terrain map generation, and selectable Old Japan (Edo/Sengoku) biome + pixel-art buildings alongside Forest Village.
**Built by:** one implementer · **Extra file:** none · **ADR:** none (additive optional fields in `.agentink/village.json` & `/v1/projects/{slug}/village*`, fully reversible inside `internal/projects/village/` and `internal/web/`) · **Mechanism:** none.

- [x] 1. **Village rules, dynamic grid scaling & procedural terrain generator (Go)** — Add optional `gridSize`, `theme`, `style`, `seed`, `tiles` fields to `api.VillageLayout` and `Theme` to `api.GenerateVillageRequest`; implement dynamic grid sizing (`≤6→8`, `7–10→10`, `11–16→12`, `17–24→14`), `Chebyshev ≥ 2` spacing & terrain validation (with legacy `.agentink/village.json` backwards compatibility), role-aware placement, BFS road + automatic bridge routing, elevation terraces, rivers, plazas, and `forest`/`edo` biome props in `internal/projects/village/`. Proved by `go test ./internal/projects/village/... -count=1`.
- [x] 2. **CLI `--theme` & dynamic grid support** — Update `cmd/agentink-cli/village.go` (`--theme`, dynamic bounds, auto-expand on `add-building`, formatted grid/theme output) and `GET /v1/village-styles` (`themes` list). Proved by `go test ./cmd/agentink-cli/... -run '^TestVillage' -count=1`.
- [x] 3. **Pure JS village rules, grid auto-expansion & label anti-overlap module** — Create `internal/web/assets/app/village-rules.js` (mirroring spacing/terrain rules, auto-expand, legacy terrain synthesis, and screen-space label collision resolver) + Node unit tests in `internal/web/tests/village.test.mjs`. Proved by `node --test internal/web/tests/village.test.mjs`.
- [x] 4. **Feudal Japan (`edo`) programmatic isometric pixel-art building sprites** — Create `internal/web/assets/app/village-edo-sprites.js` generating crisp 9-building Edo/Sengoku pixel-art sprites (Tea House, Kōsatsu Board, Yagura Pagoda, Zen Pavilion, Katana Forge, Torii Gatehouse, Sacred Sakura Shrine, Tenshu Castle Keep, Scroll Pavilion) as cached `data:image/png` URLs under strict CSP (`img-src 'self' data:`). Proved by `node --test internal/web/tests/village.test.mjs` & `go test ./internal/web/... -count=1`.
- [x] 5. **Procedural isometric pixel-art terrain renderer (`forest` & `edo`)** — Create `internal/web/assets/app/village-renderer.js` rendering dynamic `8×8`–`14×14` floating isometric islands on `<canvas>` (terraces/cliffs, 3D underside with roots or `ishigaki` stonework, rivers with animated waterfalls, wooden/vermilion bridges, cobblestone/zen-gravel plazas, paths, pine/oak/sakura/bamboo/lantern/torii props, Build Mode valid/blocked tile overlays, light & dark themes). Proved by `go test ./internal/web/... -count=1`.
- [x] 6. **Village view integration, zoom/pan, theme switcher, non-overlapping labels & i18n** — Wire `village.js`, `app.js`, `index.html`, `02-world-village.css`, `i18n.js` for dynamic grid rendering, Build Mode spacing/terrain enforcement with clear feedback, theme switcher (`Forest Village` / `Old Japan (Edo)`), zoom/pan controls, and label collision avoidance. Update `internal/web/web_test.go` and `spotlight.test.mjs`. Proved by `go test ./internal/web/... -count=1` and `node --test internal/web/tests/*.test.mjs`.

### Gate

| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | Go tests, web Node tests, lint & provenance clean (`ADR 0003`, CSP/XSS invariants, `<2 MB` artwork budget) | local | `TMPDIR=/private/tmp just test && TMPDIR=/private/tmp just provenance && TMPDIR=/private/tmp go test -race ./internal/projects/village/... ./internal/web/... ./cmd/agentink-cli/...` | exit 0; all Go & Node tests PASS, `provenance: clean`, race clean | ✅ PASS — all Go packages PASS, worker pytest 46/46, scout-lab 5/5, web Node 58/58, `provenance: clean`, `-race` PASS |
| G2 | E2E pipeline & browser loop unaffected | local | `TMPDIR=/private/tmp just e2e` | exit 0; `TestE2E*` PASS | ✅ PASS — `TestE2E_AskToDelivery`, `TestE2E_BrowserLoop`, `TestE2E_OrdersAndPlans`, `TestE2E_INK4_Orchestration` all PASS |
| G3 | Live browser verification: rule-based non-overlapping `10×10` Forest Village, dynamic expansion (`8×8 → 10×10 → 12×12`), Build Mode spacing/water refusal, `Old Japan (Edo)` theme with procedural terrain + 9 Japanese sprites, zoom/pan, Light & Dark modes, zero console/CSP errors | local (fresh `bin/agentink-service` + `agent-browser`) | Launch isolated `bin/agentink-service` from this build; inspect via `agent-browser` at `1440×900` (Light + Dark, Forest + Edo, Build Mode placement rules, label bounding-box overlap check); save screenshots in `.data/qa/INK-14/` | 0 console/page errors; 0 building-label overlaps; valid/blocked Build Mode hints work; Forest & Edo render cleanly | ✅ PASS — Forest `10×10` (`overlaps: []`, 9/9 sprites), Edo `10×10` & `12×12` (`overlaps: []`, 9/9 `192×192` `data:image/png` sprites), Build Mode blocked-tile refusal + auto-expand `10×10→12×12`, zoom `100%→115%→Fit`, Evening Dark glowing `tōrō`, `errors: []`; screenshots in `.data/qa/INK-14/` |

## Decisions
- Q1 Spacing & terrain enforcement → **A** (owner, 2026-12-18): Rules enforced everywhere (generator + Build Mode + API: min 1-tile spacing in all 8 directions `Chebyshev >= 2`, no buildings on water/cliffs), with backwards compatibility for legacy `.agentink/village.json`.
- Q2 Procedural tile map & dynamic sizing → **A** (owner, 2026-12-18): Full procedural isometric pixel-art Canvas tile map replacing static JPG island, auto-scaling `≤6→8×8`, `7–10→10×10`, `11–16→12×12`, `17–24→14×14`, generating terrain/hills/river/bridges/plazas/trees + zoom/pan.
- Q3 Old Japan (Edo / Sengoku) theme → **A** (owner, 2026-12-18): Full per-project `edo` theme (ishigaki terraces, koi river + red taikobashi bridge, zen gravel, sakura, bamboo, stone lanterns, torii + 9 programmatically rendered isometric pixel-art Japanese buildings).

## Clarify

### Q1. Czy zasady odstępu budynków i terenu mają blokować też ręczne stawianie w Build Mode?

**Gdzie:** Zachowanie produktu — generator wioski (`internal/projects/village/`) i tryb `Build Village` w panelu (`internal/web/`).
**Już zdecydowane:** `INK-6` (2026-12-15): projekt ma tryb `Build Village` (Place, Move, Paint Road, Demolish, Reset) oraz `Shuffle Layout` / `Sync with Workflow` zapisywane do `.agentink/village.json`.

**Dziś:** Generator omija jedynie 4 bezpośrednich sąsiadów ortogonalnych (`generator.go:356`), pozwala na budynki po skosie i nie ma żadnej kontroli w Build Mode ani wiedzy o wodzie/skarpach. Efekt widać na przesłanym zrzucie: budynki stoją tuż obok siebie, a tabliczki z nazwami (`Guild Board`, `Watchtower`, `Architect Study`, `Oak Archive`, `Stone Gate`) nachodzą na siebie.

**Analogia:** Plan zagospodarowania osiedla — albo urząd pilnuje minimalnej odległości od granicy działki i rzeki również przy ręcznej dobudowie (A), albo pilnuje tylko pierwotnego projektu osiedla, a później każdy może dostawić budynek w rzece lub przy samym sąsiedzie (B).

**Przykład (ilustracyjny):** Wioska ma już Kuźnię na kafelku `(4,4)` i rzekę na kolumnie `x=2`.

```text
  x=2(rzeka)  x=3     x=4     x=5
y=3   ~        .       .       .
y=4   ~        .    [Kuźnia]   .    ← bufor 1 kafelka (8 kierunków)
y=5   ~        .       .       .
                   ↑ ? czy można tu postawić dom w Build Mode?
```

**Co robi każda opcja:**

```text
A  Zasady wszędzie (generator + Build Mode + API)
   - (3,3)..(5,5) wokół Kuźni oraz rzeka (x=2) są oznaczone jako zajęte/bufor
   - Build Mode podświetla tylko poprawne pola i pokazuje powód blokady
   - Stare zapisane .agentink/village.json dalej się wczytują (bez błędu)
   → zero przypadkowego tłoku i nachodzących etykiet

B  Zasady tylko w generatorze (Build Mode bez blokad)
   - Shuffle / Sync układa z odstępem >=2 i omija wodę
   - W Build Mode można ręcznie przesunąć dom obok sąsiada lub na rzekę
   → większa dowolność ręczna, ale łatwo wrócić do nakładających się etykiet
```

- A. **Zasady wszędzie — generator + Build Mode + API (zgodność wsteczna dla starych plików)** (rekomendowana).
  - Plus: gwarantuje czytelność mapy i etykiet niezależnie od tego, czy układ powstał z generatora, CLI czy klikania w Build Mode.
  - Minus: w Build Mode nie postawisz dwóch budynków „ściana w ścianę” (wymagany min. 1 kafelek przerwy).
- B. **Zasady tylko w generatorze (Build Mode tylko z ostrzeżeniem).**
  - Plus: pozwala ręcznie przełamać zasady i ułożyć własny ciasny klaster.
  - Minus: ręczne układanie znowu może prowadzić do nakładających się budynków i etykiet oraz domków stojących na wodzie.

**Rekomendacja: A.** Realizuje wprost „wioskę z zasadami, żeby budynki nie były za blisko siebie”, a zgodność wsteczna dla starych plików sprawia, że żaden istniejący projekt nie przestanie się otwierać. Zmienilibyśmy na B tylko jeśli często ręcznie układasz ciasne skupiska budynków. Droga powrotna jest tania (przełącznik/poluzowanie reguły w jednym walidatorze).

**Answer:** A (owner, 2026-12-18 — `01MA5E98PENYMA1E3N0RRC2N7A`)

### Q2. Czy zastępujemy statyczne tło wyspy w pełni proceduralną mapą kafelkową (rosnącą wraz z liczbą budynków)?

**Gdzie:** Renderowanie mapy wioski (`internal/web/assets/app/village.js`) oraz generator mapy w Go (`internal/projects/village/`).
**Już zdecydowane:** `INK-6` (2026-12-15) wprowadził stałą siatkę `8×8` na jednym statycznym obrazku `pixel-island-empty.jpg` (`internal/web/assets/img/pixel-island-empty.jpg`, limit pakietu grafik 2 MB w `web_test.go:229`).

**Dziś:** Każda wioska ma identyczne tło (ta sama rzeka, ten sam mostek, ten sam plac, zawsze 8×8 = 64 kafelki). Gdy projekt ma 9–24 budynków, nie da się dodać kafelek ani zmienić kształtu terenu (rzeki, wzgórz, lasu), bo tło jest pojedynczym statycznym JPG.

**Analogia:** Zamiast rysować pionki na jednej wydrukowanej planszy szachowej 8×8, układamy planszę z kafelków jak w Osadnikach z Catanu — im więcej osad, tym większa wyspa, a każda partia ma inną rzekę, wzgórza i lasy.

**Przykład (ilustracyjny):** Projekt rośnie z 6 do 14 budynków i dostaje nowe losowanie mapy.

```text
Dziś:   6 budynków → 8×8 (ten sam JPG)   |  14 budynków → nadal 8×8 (tłok!)
A:      ≤6 → 8×8 · 7–10 → 10×10 · 11–16 → 12×12 · 17–24 → 14×14
        + każda wyspa generuje własne wzgórza, rzekę z wodospadem, mosty, plac i lasy
        + zoom / pan na większych mapach
```

- A. **W pełni proceduralna izometryczna mapa kafelkowa pixel-art (Canvas) + dynamiczny rozmiar 8×8..14×14 + zoom/pan** (rekomendowana).
  - Plus: każda wioska ma unikalny teren (tarasy, rzeka z wodospadami, automatyczne mosty, plac, zagajniki, klif wyspy), liczba kafelek rośnie automatycznie z liczbą budynków, mieści się lekko w budżecie 2 MB binarki i wspiera tryb jasny/nocny.
  - Minus: rezygnujemy ze statycznego JPG jako głównego tła (proceduralna grafika kafelkowa pixel-art zastępuje obrazek wyspy).
- B. **Hybrydowo: zachować statyczny JPG dla 8×8 (motyw leśny), a proceduralną mapę włączać dopiero przy >8 budynkach lub innym motywie.**
  - Plus: małe leśne wioski wyglądają dokładnie jak dotychczasowy obrazek.
  - Minus: przy standardowych 9 budynkach spec-flow nadal dostajemy niespójność dwóch stylów, a małe mapy nie generują własnej rzeki/wzgórz.

**Rekomendacja: A.** Jednolity silnik kafelkowy spełnia oba wymagania naraz (skalowanie kafelek + generowanie samej mapy, nie tylko domków) dla każdej wioski, włącznie ze standardową 9-budynkową wioską `spec-flow` (która od razu dostaje przestronne `10×10`). Droga powrotna: stary plik `pixel-island-empty.jpg` może pozostać lub wrócić jako opcja.

**Answer:** A (owner, 2026-12-18 — `01MA5E98VT5KX8ZSR2WR7NCAMM`)

### Q3. W jakim zakresie dodać motyw „Dawna Japonia” (Edo / Sengoku)?

**Gdzie:** Motywy wizualne wioski wybierane per projekt (`theme: "forest" | "edo"` w `.agentink/village.json`, UI Build Mode i `agentink-cli village generate --theme`).
**Kontekst techniczny:** W bieżącej sesji nie ma podpiętego zewnętrznego generatora obrazów AI, a pakiet grafik w binarce `agentink-service` ma obecnie 1,7 MB przy limicie 2 MB (`internal/web/web_test.go:229`). Dlatego sprajty budynków dla stylu japońskiego możemy wyrenderować programowo jako ostre izometryczne sprajty pixel-art (w tym samym stylu kątowym i cieniowaniu), bez ciężkich plików binarnych.

**Przykład (ilustracyjny):** Projekt `agentink` przełączony na styl `Dawna Japonia (Edo)` vs `Leśny zielnik`.

```text
Leśny zielnik (forest):  sosny/dęby, rzeka + drewniany mostek, bruk, skarpy ziemne,
                         9 klasycznych sprajtów (Kuźnia, Wieża, Garnizon…)
Dawna Japonia (edo):     sakury, bambusy, rzeka koi + czerwony mostek taikobashi,
                         żwir zen (karesansui), murki ishigaki, latarnie tōrō, bramy torii
                         + japońskie budynki (pagoda, kuźnia katan, brama torii, zamek tenshu,
                         świątynia sakury, pawilon zwojów, herbaciarnia)
```

- A. **Pełny motyw „Dawna Japonia (Edo)” (teren + natura + dedykowane izometryczne sprajty pixel-art wszystkich 9 budynków rysowane programowo)** (rekomendowana).
  - Plus: kompletny, spójny styl dawnej Japonii działający od razu per projekt, zero narzutu na rozmiar binarki, pełna zgodność z trybem jasnym/nocnym.
  - Minus: japońskie budynki będą rysowane proceduralnym pixel-artem (nie ręcznie malowanym rasterem 200×200 jak paczka leśna) — w przyszłości można je podmienić 1:1 na zewnętrzne PNG.
- B. **Sam teren i natura w stylu dawnej Japonii (sakury, bambusy, murki ishigaki, czerwony mostek, torii) + dotychczasowe 9 sprajtów budynków.**
  - Plus: krótsza implementacja i wykorzystanie istniejących ilustrowanych PNG.
  - Minus: europejskie domy z muru pruskiego stojące pośród sakur i bram torii będą niespójne stylistycznie.
- C. **Na razie tylko zasady + skalowanie + proceduralny teren leśny; motyw japoński w kolejnej iteracji po dostarczeniu paczki PNG.**
  - Plus: maksymalna jakość graficzna po przygotowaniu zewnętrznej paczki PNG.
  - Minus: nie dostarcza teraz stylu dawnej Japonii.

**Rekomendacja: A.** Daje od razu kompletny, klimatyczny motyw dawnej Japonii do przełączania per projekt, z czystym punktem podmiany sprajtów na własne PNG, jeśli kiedykolwiek zechcesz je zastąpić.

**Answer:** A (owner, 2026-12-18 — `01MA5E9JEVZ4KVFXDF9Y0S8C4R`)

## Log
- 2026-12-18 21:40 — spec opened on `main`
- 2026-12-18 21:40 — level medium — spec: two areas (projects/village + web), additive optional fields, no breaking surface
- 2026-12-18 21:40 — analyst started
- 2026-12-18 21:42 — analyst done: scoped spacing rules, dynamic tile sizing, procedural terrain & Edo Japan theme
- 2026-12-18 21:42 — researcher done: audited internal/projects/village, village.js, web_test.go (1.7MB/2MB artwork budget, static 8x8 pixel-island-empty.jpg)
- 2026-12-18 21:42 — 3 questions waiting on the user (round ink14-r1)
- 2026-12-18 21:45 — answered round ink14-r1: Q1=A, Q2=A, Q3=A
- 2026-12-18 21:45 — architect done: 6-task plan & G1-G3 gates written (medium, ADR: none)
- 2026-12-18 22:03 — developer done: tasks 1-6 implemented, tests/race/e2e/provenance green
- 2026-12-18 22:03 — qa done: G1-G3 green (0 label overlaps, Forest + Edo verified in Light & Dark modes)
