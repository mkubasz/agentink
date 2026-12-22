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

<!-- impeccable:design-map -->
Name: AgentInk
Colors: primary #3d5c2b, primary-foreground #fbf7ea, secondary #b3c888, secondary-foreground #1f2713, agent #56467f, agent-soft #e4dbee, attention #f5ddd5, attention-border #cf9686, destructive #96311f, destructive-foreground #fff8f2 (+16 more in the frontmatter)
Fonts: Vollkorn (display, headline, title); Nunito (body, label, caption); DejaVu Sans Mono (code)
Type sizes: display 21pt, headline 15pt, title 12pt, body 11pt, label 9.5pt, caption 9pt, code 8pt
Spacing: 1 4px, 2 8px, 3 12px, 4 16px, 5 20px, 6 24px, 8 32px
Radius: sm 4px, md 8px, lg 10px, xl 14px, full 9999px
North Star: „Leśny zielnik”** — wspólny język wizualny z `unbrainrot-app`, dostosowany do pracy z kartkami e-ink i pismem odręcznym.
Map: internal/pages/
Map: internal/web/
Map: internal/pages/domain/fonts/
Map: internal/pages/domain/templates/
Map: contracts/decision-pack.schema.json
Map: internal/pages/renderpage/testdata/
Map: contracts/zones.schema.json
Full: .impeccable/design-full.md (read a section when you need its detail)

## Components

- **Topbar (`52px`, `.top-bar`)**: gałązka + nazwa, selektor projektu, status SSE (`live` / `reconnecting` / `offline`), wyszukiwanie `⌘K`, przełącznik `Zen Mode` (`⌘\` / `Ctrl+\`), `Options ▾` (gęstość, motyw, `? Guide`) oraz pojedynczy przycisk `Estate Steward / Zarządca ⌘.` otwierający dokowany panel boczny (bez zdublowanego FAB). Przełącznik języka `EN | PL` (`#profile-lang-bar`) nigdy nie pojawia się w `.top-bar` ani w paskach trybów skupienia (np. `.zen-topbar`) — żyje wyłącznie w `#view-settings`.
- **Lewy rail (`.rpg-rail`)**: pogrupowany kropkowanym separatorem na **Praca** (`Village`, `World Map`, `Missions`, `Inbox`, `Board`), **Zasoby** (`Orders`, `Scout`, `Wiedza`, `Plany`) i przypięty u dołu `Settings` (skrót `,`). W wąskich lub niskich oknach używaj ikon; tylko w zwykłej karcie (`display-mode: browser`) przy szerokości ≤640px przechodź na poziomy pasek bez zawijania. W Tauri i osobnym oknie aplikacji pozostaw nawigację po lewej.
- **Przyciski i pigułki (`.btn`, `.pill`, `.segmented`)**: pełna ramka 1 px i rogi `8px` dla akcji, zaokrąglone pigułki (`9999px`, tekst `≥11px`) dla stanów; zasada jednego mchu (`#3d5c2b` wyłącznie dla akcji głównej), szałwia (`#b3c888` / `#1f2713`) dla rekomendacji/potwierdzeń, lawenda (`#56467f` / `#e4dbee`) wyłącznie dla powierzchni agenta.
- **Ustawienia (`#view-settings`, INK-17, ADR 0026)**: jeden widok pod `#settings` i `#settings/<sekcja>` zamiast modala `Profile` i popovera `Options`. Układ: nagłówek ekranu (`<h1>`, jedna linia statusu `aria-live` z wynikiem zapisu, pole szukania), szyna kotwic `216px` z grupami i `3px` lewą krawędzią w kolorze mchu przy bieżącej sekcji, panel do `980px` z sekcjami (`<h2>` Vollkorn `19px` + jednowierszowy podtytuł) i wierszami „etykieta `340px` + kontrolki". Wiersze układają się w kolumnę, gdy **panel** (nie okno) ma poniżej `720px`; przy oknie `≤640px` szyna zwija się do poziomego paska. Sekcje opisuje `internal/web/assets/settings/registry.js`; szyna, panel i wyszukiwarka czytają tę samą listę. Proste pola zapisują się po `change`/`blur` i raportują wynik w linii statusu; karty dostawców i prompt systemowy zachowują jawny `Save`. Motyw, gęstość, zoom i język są ustawieniami urządzenia (`localStorage`); reszta jest zapisywana w hubie.
- **Karty i inspektory (`.spec-card`, `.building-inspector`, `.missions-detail-card`)**: tytuł `<h2>`/`Vollkorn` zawsze przed tagami i metadanymi, treść Markdown przez bezpieczne węzły DOM (`zero innerHTML`), destrukcyjne akcje (`Stop`) odseparowane z potwierdzeniem dwuklikiem.

## Browser Panel Rules (`internal/web/`)

Dotyczą wyłącznie wbudowanego panelu `internal/web/` (zero-build `embed.FS`, `ADR 0011`, `ADR 0012`) i nigdy nie zmieniają płaskich reguł kartek e-ink w `internal/pages/`:

- **Motyw i i18n**: start jawnie w jasnym pergaminie (`#f8f3e6`) z opcjonalnym trybem wieczornym (`#15180f`) przez `internal/web/assets/theme-init.js` (nigdy auto-switch `@media (prefers-color-scheme: dark)`) oraz pełnym przełącznikiem `EN | PL` (`#profile-lang-bar` wyłącznie w `#profile-dialog`, `internal/web/assets/steward/i18n.js`).
- **Pięć głównych widoków**: **World Map** (polany projektów + pasek `All Settlements`), **Project Village** (izometryczna wyspa z budynkami w tym **Garrison**, etykiety pod budynkami na desktopie i pigułki `.village-mobile-buildings` na mobile; edycja budynku wyłącznie w trybie `Build Village`), **Quest Board** (auto-zwijanie pustych kolumn do `#kanban-collapsed-dock` z obsługą drag-and-drop), **Missions** (wyszukiwanie DSL z resetem `Esc` i walidacją inline), **Inbox / Orders / Base Plans**.
- **Ścisły CSP bez inline `style=`**: wszystkie dynamiczne współrzędne i szerokości ustawiane wyłącznie przez CSSOM (`node.style.*`), nigdy `style="..."`, `setAttribute('style', ...)` ani `.cssText`.

## Typst Page Implementation (`internal/pages/domain/templates/`)

- `lib.typ`, `decision.typ`, `decision-pack.typ` zachowują płaskie wypełnienia, linię 1 px, zero cieni oraz czystą biel `#ffffff` w strefach pisma, `fiducials` i `qr` (kontrakt OCR dla Boox Tab X C i Supernote Manta). Pełna dokumentacja tokenów i reguł: `.impeccable/design-full.md`.

### Światy (INK-19, ADR 0029)
Hub ma zawsze jeden aktywny **świat** (`forest`, `edo`, `rome`), zapisany po stronie serwera i wybierany w
Ustawienia → Interfejs. Świat zmienia tylko wygląd i nazwy: tokeny kolorów w `worlds/<id>/theme.css`
(zakres `:root[data-world="<id>"]`, tylko zmienne, bez `url()`), słownik, sprajty i kafelki. Zasada jednego
koloru dla akcji głównych i odrębnej barwy powierzchni agenta obowiązuje w każdym świecie; kontrast tekstu
min. WCAG AA w jasnym i ciemnym motywie. Układ nawigacji pozostaje taki sam.
