---
name: AgentInk
description: 'Leśny zielnik: pergaminowo-atramentowy system wizualny przeniesiony z Unbrainrot i dostosowany do kartek e-ink (Typst PDF na Boox Tab X C i Supernote Manta) oraz przyszłych widoków UI.'
colors:
  primary: '#3d5c2b'
  primary-foreground: '#fbf7ea'
  secondary: '#b3c888'
  secondary-foreground: '#1f2713'
  agent: '#56467f'
  agent-soft: '#e4dbee'
  attention: '#f5ddd5'
  attention-border: '#cf9686'
  destructive: '#96311f'
  destructive-foreground: '#fff8f2'
  warning: '#754a06'
  warning-foreground: '#fff8ea'
  game: '#dba63f'
  game-foreground: '#2c2a1d'
  game-strong: '#9a6708'
  background: '#f8f3e6'
  foreground: '#2c2a1d'
  card: '#ecdfbd'
  card-rim: '#fdf9ec'
  muted: '#dccca0'
  muted-foreground: '#4f4932'
  accent: '#decfa6'
  border: '#c4ae7c'
  input: '#7a6640'
  rule: 'color-mix(in srgb, #7a6640 60%, transparent)'
  reader-desk: '#e2d6b8'
typography:
  display:
    fontFamily: 'Vollkorn, Georgia, serif'
    fontSize: '21pt'
    fontWeight: 700
    lineHeight: 1.2
  headline:
    fontFamily: 'Vollkorn, Georgia, serif'
    fontSize: '15pt'
    fontWeight: 700
    lineHeight: 1.2
  title:
    fontFamily: 'Vollkorn, Georgia, serif'
    fontSize: '12pt'
    fontWeight: 700
    lineHeight: 1.25
  body:
    fontFamily: 'Nunito, system-ui, sans-serif'
    fontSize: '11pt'
    fontWeight: 400
    lineHeight: 1.45
    fontFeature: '"lnum"'
  label:
    fontFamily: 'Nunito, system-ui, sans-serif'
    fontSize: '9.5pt'
    fontWeight: 700
    lineHeight: 1.25
  caption:
    fontFamily: 'Nunito, system-ui, sans-serif'
    fontSize: '9pt'
    fontWeight: 400
    lineHeight: 1.35
  code:
    fontFamily: 'DejaVu Sans Mono, ui-monospace, Menlo, monospace'
    fontSize: '8pt'
    fontWeight: 400
    lineHeight: 1.4
rounded:
  sm: '4px'
  md: '8px'
  lg: '10px'
  xl: '14px'
  full: '9999px'
spacing:
  '1': '4px'
  '2': '8px'
  '3': '12px'
  '4': '16px'
  '5': '20px'
  '6': '24px'
  '8': '32px'
---

# Design System: AgentInk („Leśny zielnik”)

## Overview

**Creative North Star: „Leśny zielnik”** — wspólny język wizualny z `unbrainrot-app`, dostosowany do pracy z kartkami e-ink i pismem odręcznym.

AgentInk wygląda jak starannie złożona kartka z notesu z chaty na skraju lasu: ciepły papier, płaskie ramki 1 px bez cieni, oliwkowo-brązowy atrament, kropkowane linie dzielące i gałązka w kolorze mchu przy tytule strony. System odrzuca chłodny wygląd paneli SaaS (białe karty z cieniami i jeden fioletowy akcent na wszystkim).

Kolor niesie znaczenie, nigdy ozdobę — a na czytniku monochromatycznym (Supernote Manta) tę samą hierarchię zawsze potwierdzają kształt, kontrast, waga kroju i linia kropkowana:

- **Płasko (kartki e-ink `internal/pages/`):** kartka Typst PDF to wypełnienie i jedna linia 1 px, zero cieni. Panel przeglądarkowy (`internal/web/`) przenosi tę samą paletę i kroje na taktylne powierzchnie ekranowe (patrz `## Browser Panel Rules`).
- **Dwa kroje:** `Vollkorn` w tytułach, nagłówkach i kluczach opcji; `Nunito` w treści, opisach i etykietach; `DejaVu Sans Mono` w identyfikatorach i payloadzie QR. (`Caveat` pozostaje osadzony wyłącznie jako opcjonalny krój akcentu odręcznego.)
- **Wiersze dzieli linia kropkowana**, a stronę otwiera gałązka w kolorze mchu (`#3d5c2b`).
- **Kontrakt e-ink / OCR (`internal/pages/`) jest nadrzędny:** cztery znaczniki narożne (`fiducials`), kod QR oraz wnętrza pól do pisania odręcznego zostają na czystej bieli (`#ffffff`) i pełnej czerni (`#000000`) lub wyraźnej ramce `input` (`#7a6640`), bez szumu tła i bez ditheringu.

## Colors

### Paleta jasna (domyślna i kartki PDF)

| Rola | Nazwa | Token | Jasny | Zastosowanie w AgentInk |
|---|---|---|---|---|
| Primary | Mech | `primary` | `#3d5c2b` | Gałązka tytułowa, główny akcent, link, klucz rekomendowanej opcji |
| Primary FG | Papier na mchu | `primary-foreground` | `#fbf7ea` | Tekst na wypełnieniu mchem |
| Secondary | Szałwia | `secondary` | `#b3c888` | Pigułka `(rekomendacja)`, „bieżące / potwierdzone” |
| Secondary FG | Atrament na szałwii | `secondary-foreground` | `#1f2713` | Tekst na szałwii (nigdy mech na szałwii) |
| Agent | Lawenda | `agent` / `agent-soft` | `#56467f` / `#e4dbee` | Powierzchnie i etykiety pochodzące od agenta |
| Attention | Róż | `attention` / `attention-border` | `#f5ddd5` / `#cf9686` | Pas `critical` / pytanie wymagające szczególnej uwagi właściciela |
| Destructive | Terakota | `destructive` / `destructive-foreground` | `#96311f` / `#fff8f2` | Ostrzeżenie krytyczne (`KRYTYCZNE — liczy się tylko stempel`), odmowa, błąd |
| Neutral | Kremowy papier | `background` | `#f8f3e6` | Tło powierzchni ekranowych i miękkich bloków kontekstu |
| Neutral | Pergamin | `card` | `#ecdfbd` | Kartki, blok wyróżnionej opcji, pas nagłówka UI |
| Neutral | Jasny papier | `card-rim` | `#fdf9ec` | Najjaśniejsza powierzchnia kartki i pól formularza w UI |
| Neutral | Atrament | `foreground` | `#2c2a1d` | Główny tekst i tytuły |
| Neutral | Wyblakły atrament | `muted-foreground` | `#4f4932` | Etykiety sekcji, koszty, metadane, stopka QR |
| Neutral | Beżowa linia | `border` | `#c4ae7c` | Krawędź kartki i sekcji |
| Neutral | Brąz pióra | `input` | `#7a6640` | Ramki pól odpowiedzi (`choice-*`, `otherwise`, `sketch`) i linia pod tytułem |
| Neutral | Linia kropkowana | `rule` | `#7a6640` @ 60% | Kropkowane linie dzielące opcje i podsekcje |

### Schemat ciemny (opcjonalny po przełączeniu w panelu, nie auto-switch)

| Token | Ciemny | Token | Ciemny |
|---|---|---|---|
| `primary` | `#a9d066` | `background` | `#15180f` |
| `primary-foreground` | `#162010` | `foreground` | `#efe6cc` |
| `secondary` | `#829a72` | `card` | `#282b1c` |
| `secondary-foreground` | `#10170c` | `card-rim` | `#1c1f14` |
| `agent` | `#c3b5ea` | `muted` | `#34382a` |
| `agent-soft` | `#322b45` | `muted-foreground` | `#b9b093` |
| `attention` | `#36292a` | `accent` | `#3b3f2c` |
| `attention-border` | `#7c5a56` | `border` | `#555a3f` |
| `destructive` | `#f29a88` | `input` | `#979072` |
| `destructive-foreground` | `#2b0d07` | `reader-desk` | `#0f120a` |

## Typography

Źródłem prawdy dla szablonów Typst są osadzone fonty SIL OFL 1.1 w `internal/pages/domain/fonts/`:

- **Vollkorn** (`Vollkorn-Variable.ttf`, `OFL-Vollkorn.txt`) — tytuły stron, nagłówki sekcji, klucze opcji (`A.`, `B.`), liczby w kartach. Szeryf o charakterze ręcznie składanej książki, pełny polski zestaw znaków (`ą ć ę ł ń ó ś ź ż`).
- **Nunito** (`Nunito-Variable.ttf`, `OFL-Nunito.txt`) — treść pytania, etykiety opcji, uzasadnienia/koszty, podpisy pól i pigułki stanu; cyfry wersalikowe (`lnum`).
- **DejaVu Sans Mono** (wbudowany w Typst) — wyłącznie metadane strony (`kind · question_id · rev`) i stopka payloadu QR (`INK:<page-ulid>:<rev>`).

## Named Rules

1. **Zasada Jednego Mchu:** wypełnienie mchem (`#3d5c2b`) przysługuje wyłącznie akcji głównej lub znakowi otwierającemu kartkę (gałązka).
2. **Zasada Szałwii:** szałwia (`#b3c888` z tekstem `#1f2713`) oznacza „bieżące / rekomendowane / potwierdzone” i nic więcej; nie pisz mchem po szałwii.
3. **Zasada Kropki i Ramki:** stan/etykieta to zaokrąglona pigułka bez pełnej ramki; strefa odpowiedzi / akcja ma pełną ramkę 1 px i łagodne rogi (`3pt` na papierze, `8px` na ekranie).
4. **Zasada Lawendy:** lawenda (`#56467f` / `#e4dbee`) oznacza wyłącznie treść lub powierzchnię agenta.
5. **Zasada Dwóch Krojów:** `Vollkorn` tylko w nagłówkach i kluczach, `Nunito` w tekście ciągłym i etykietach.
6. **Zasada Jednej Kartki (e-ink `internal/pages/`):** na kartkach Typst PDF obowiązuje wyłącznie płaskie wypełnienie i linia 1 px, zero cieni i brak kartki w kartce; podsekcje oddziela linia kropkowana `rule`. W panelu przeglądarkowym (`internal/web/`) dopuszcza się subtelną głębię taktylną i tekstury pergaminowo-drewniane bez naruszania kontrastu WCAG AA.
7. **Zasada Kontrastu i E-ink:** tekst ≥ 4,5:1, znaki niosące znaczenie ≥ 3:1. Na kartkach Typst (`internal/pages/`) margines zewnętrzny, `fiducials`, `qr` i wnętrza stref pisma (`option`, `field`, `sketch`, `stamp`) zachowują czystą biel `#ffffff` i czerń/ciemny brąz pióra, aby wyrównanie obrazu i ekstrakcja tuszu działały bez błędów na Boox Tab X C (Kaleido 3) i Supernote Manta (grayscale).

## Browser Panel Rules (`internal/web/`)

Reguły poniższe dotyczą **wyłącznie** wbudowanego panelu przeglądarkowego `internal/web/` (zero-build Go `embed.FS`, `ADR 0011`, `ADR 0012`) i **nigdy** nie zmieniają płaskich reguł kartek e-ink w `internal/pages/`:

- **Domyślnie jasny pergamin + tryb wieczorny:** powierzchnie ekranowe startują jawnie w palecie jasnej (`#f8f3e6`) z opcjonalnym przełącznikiem `Dark` (`#15180f`) / `Light` zapisywanym przez zewnętrzny skrypt `theme-init.js` przed `styles.css` (nigdy automatyczne przełączanie przez `@media (prefers-color-scheme: dark)` i nigdy inline `<script>` pod ścisłym CSP `script-src 'self'`).
- **Taktylne powierzchnie i spójność pięciu widoków:** panel używa oryginalnych osadzonych grafik clean-room (`ADR 0003`, łącznie `< 2 MB` w `internal/web/assets/{img,sprites}/`):
  - **World Map** — ilustrowana pergaminowa mapa z maks. 6 osadami na polanach i paskiem `All Settlements` dla wszystkich projektów (`1..N`) z paskami zadań Settlers i czerwonymi sygnałami blokad/pytań.
  - **Project Village** — teksturowana izometryczna wyspa pixel-art z 9 modułowymi przezroczystymi budynkami RGBA (w tym **Garrison** do wysyłania samodzielnych misji agenta z `prompt`, `model`, `effort`, `workflow`, `#tags`), górnym HUD-em postępu, paskami zadań nad budynkami, inspektorem oraz trybem `Build Village` zapisywanym w `localStorage`.
  - **Quest Board**, **Inbox**, **Base Plans** i scroll-dialogi — dębowe deski z pergaminowym arkuszem i paskiem `Side Quests`, subtelnymi cieniami kart i czytelnym kontrastem w obu motywach.
- **Tytuł przed tagami i czysty Markdown:** w nagłówku drawera/dialogu tytuł stoi nad pigułkami stanu i tagów (`#tag`), a treść opisowa (podsumowania, checklisty, pytania) renderuje się jako Markdown przez bezpieczne węzły DOM (`zero innerHTML`).
- **Ścisły CSP bez inline `style=`:** wszystkie dynamiczne współrzędne budynków/osad oraz szerokości pasków postępu ustawia się wyłącznie przez CSSOM (`node.style.*` / `Object.assign(node.style, ...)`), nigdy przez atrybuty HTML `style="..."`, `setAttribute('style', ...)` ani `.cssText`.
- **Dostępność i ruch:** wyraźne `:focus-visible`, natywne `<dialog closedby="any">` z fallbackiem dla Safari, etykiety `<label for>` na każdym polu formularza oraz respektowanie `@media (prefers-reduced-motion: reduce)`.

## Typst Page Implementation (`internal/pages/domain/templates/`)

- `lib.typ` trzyma tokeny palety „Leśny zielnik”, wektorową gałązkę (`sprig`), konfigurację krojów (`Vollkorn`, `Nunito`, `DejaVu Sans Mono`), strefy odpowiedzi (`zone`), znaczniki narożne (`fiducials`), kod QR (`qr`), linię kropkowaną (`dotted-rule`) i nagłówek (`header`).
- `decision.typ` składa pojedynczą kartkę decyzyjną z osadzonymi strefami OCR (`zones.json`).
- `decision-pack.typ` składa wielostronicowy pakiet decyzji prosto z pliku YAML (`contracts/decision-pack.schema.json`) przez `just decision-pack <plik.yaml> [wyjście.pdf] [a4|boox-tab-x-c|supernote-manta]` — okładka, spis treści, fundament, jedna decyzja na stronę z prawym liniowanym marginesem `MOJE UWAGI`, pola `MOJA DECYZJA`, gotowe odpowiedzi tekstowe/głosowe i końcowa strona podsumowania.
- Każda zmiana wyglądu szablonu aktualizuje złote wzorce w `internal/pages/renderpage/testdata/` (`UPDATE_GOLDEN=1 go test ./internal/pages/renderpage/...`) i przechodzi weryfikację `zones.json` przeciw `contracts/zones.schema.json`.
