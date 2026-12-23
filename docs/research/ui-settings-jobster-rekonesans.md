# Rekonesans: widok Settings w stylu Jobster

Data: 2026-12-19 · Gałąź: `feature/ui-settings` (worktree `../agentink-ui-settings`, od `develop` 38b7ca7)
Wzorzec (tylko do odczytu): `/home/pawel/Workspace/daggala/workshops/jobster/apps/panel/src/`
Powiązane: [INK-41](../specs/INK-41-settings-view-with-anchor-rail-layout.md), [ADR 0026](../adr/0026-settings-view-anchor-rail.md)

Cel: w AgentInk ustawienia mają mieć ułożenie i layout takie jak ekran Settings w Jobsterze. Ten dokument opisuje stan wyjściowy po obu stronach i różnice, które wpływają na plan. Nie zawiera kodu ani kopii kodu Jobstera.

## 1. Jobster — jak zbudowany jest ekran Settings

Źródło: `screens/Settings.jsx` (1642 linii), `ui.jsx`, `theme.css`, `DESIGN-SYSTEM.md`. Stack: React 18 + Vite, ale layout da się opisać niezależnie od frameworka.

**Układ strony** (jedna kolumna flex, `overflow: hidden`):

1. **Nagłówek ekranu** (`HeaderRow variant="screen"`): tytuł `Settings`, pod nim jedna linia statusu (`Saves automatically · everything stays on this machine`). Ta sama linia pokazuje toast zapisu (kolor akcentu) albo błąd (kolor `--bad`), więc nie ma osobnego paska powiadomień. Po prawej pole wyszukiwania 230 × 32 px („Search settings…”).
2. **Szyna kotwic** po lewej: 216 px, `border-right: 1px solid var(--line)`, własny scroll. Pozycje to tytuły sekcji o wysokości 29 px, a aktywna ma 3-px lewą krawędź w kolorze akcentu i wagę 600. Nad pierwszą sekcją grupy stoi etykieta grupy (`Label`, wersaliki). Grupy w Jobsterze to m.in. People, AI, Pipeline, Integrations, System.
3. **Panel treści** po prawej: osobny scroll, `padding: 0 40px 40px`, kolumna o `max-width: 980`.
   - Każda **sekcja** ma nagłówek: `Heading` 19 px + jednowierszowy podtytuł 11,5 px w kolorze `--muted`. Pod nim są wiersze.
   - Wiersz to **etykieta (340 px) + odstęp 24 px + kontrolki**. Kontrolki to `TextBox`, `Select`, `Toggle` (On/Off), para provider+model+effort albo przycisk akcji. Pod etykietą jest tekst pomocniczy (`help`) i opcjonalnie rozwijane `info`.
   - Podnagłówek wewnątrz sekcji (`kind: 'heading'`, poziom 3): 13,5 px, półgruba czcionka, linia dolna.
   - Stopka (colophon): wersja i linki, wyciszone, na dole panelu.
4. **Zachowanie:**
   - Zapis automatyczny: każde pole zapisuje się samo po zatwierdzeniu, a wynik trafia do linii statusu w nagłówku.
   - Klik w kotwicę przewija panel do sekcji (`jump`), czyści wyszukiwanie i ustawia aktywną sekcję. Do przewijania wystarczy różnica `getBoundingClientRect`, a `offsetTop` jest zawodny.
   - Wyszukiwanie filtruje sekcje po tytule oraz po etykiecie i pomocy wierszy. Przy pustym wyniku jest komunikat „No settings match …”.
   - Poniżej 720 px szerokości **panelu** (mierzy go `ResizeObserver`, nie okno) etykieta przechodzi nad kontrolki, żeby nie obcinać przełączników z prawej.
   - Stan ładowania rysuje ten sam nagłówek, a czeka tylko treść. Błąd ładowania ma własny stan z „Try again”. Dzięki temu błędu nie da się pomylić z wiszącym żądaniem.
   - Wiersze zablokowane (rola członka) są przyciemnione, ale nie `inert`, żeby czytniki ekranu nadal widziały wartość.
5. **Dane są deklaratywne:** sekcje to tablica `[id, grupa, tytuł, podtytuł, wiersze, blok?]`, a wiersz to obiekt z `kind` (`box`, `select`, `switch`, `pair`, `llm`, `appearance`, `theme`, `language`, `heading`, …). Szyna, wyszukiwarka i panel czytają tę samą tablicę, więc kolejność i filtr nie rozjeżdżają się.

**Czego nie przenosimy:** wiele kont, polityki członków, PIN, LockCard, motywy win98/saas itd. To funkcje Jobstera bez odpowiednika w AgentInk (jeden właściciel, jeden hub, jeden motyw „Leśny zielnik” w dwóch wariantach).

## 2. AgentInk — gdzie dziś są ustawienia

Panel to statyczny HTML + ES modules (`internal/web/assets/`), bez bundlera, z ścisłym CSP (zakaz `style=`, `innerHTML`; współrzędne i rozmiary wyłącznie przez CSSOM). Ustawienia są rozproszone w trzech miejscach:

| Miejsce | Zawartość | Plik |
|---|---|---|
| Popover `Options ▾` w topbarze | motyw (Light/Evening Dark), gęstość (Compact/Normal/Large), zoom (tylko aplikacja desktop) | `index.html` 55–90, `app.js` (`DENSITY_STORAGE_KEY`, ~2049) |
| Dialog `Profile` (modal, `sheet-wide`) | pasek języka EN/PL + 3 zakładki w `ShadSegmented`: **Steward** (włączony, nazwa, provider, tryb uprawnień, max iteracji, temperatura, prompt systemowy), **Providers** (karty CLI/HTTP z testem połączenia, dodawanie własnych), **Hub** (status, limit aktywnych misji, profile CLI) | `index.html` 1734–1755, `steward/profile-dialog.js` (760 linii) |
| Przycisk `Profile` w stopce szyny | otwiera dialog | `index.html` 242, `steward.js` 696 |

Obserwacje:

- Nie ma widoku „Settings”. Nawigacja główna to szyna `.rpg-rail` z 9 widokami (`RAIL_VIEWS` w `app.js:52`) i hash-routing (`hashToView`, `switchView`). Dialog Profile nie ma adresu, więc nie da się do niego linkować ani wrócić przyciskiem „wstecz”.
- Zapisy w dialogu są jawne (`PUT`/`POST` przy przyciskach), a robocze wartości trzymane w `state.profileFormDraft`. Karty providerów mają własne „Test connection” i „Save”, bo zapis klucza bez próby połączenia jest ryzykowny.
- Zewnętrzne wejścia do dialogu: `openProfileDialog(tab)` wywoływane z `steward.js` i z `chat-sheet.js:327` (`'providers'`, gdy brakuje providera). Ten kontrakt trzeba zachować.
- Motyw i gęstość zapisują się w `localStorage` (`theme-init.js`, `agentink-ui-density`), a język przez `persistLanguage` (i18n EN/PL w `steward/i18n.js`). To ustawienia „na urządzenie”, a konfiguracja Stewarda i providerów jest po stronie huba.
- Zasady z `DESIGN.md`, które obowiązują nowy widok: paleta „Leśny zielnik”, jeden mech `#3d5c2b` tylko dla akcji głównej, lawenda tylko dla powierzchni agenta, przyciski 1 px / `8px`, pigułki `9999px` z tekstem ≥ 11 px, brak `@media (prefers-color-scheme: dark)` (motyw przełączany jawnie), nawigacja zostaje po lewej w Tauri/Wails.
- Testy webowe: `node --test internal/web/tests/*.test.mjs` (`just web-test`), bez DOM-a w teście jednostkowym, więc logikę trzeba wydzielać do czystych modułów (tak jak `mission-validation.js`).

## 3. Mapowanie Jobster → AgentInk

| Element Jobstera | Odpowiednik w AgentInk | Uwagi |
|---|---|---|
| Ekran `/settings` w szynie | nowy widok `settings`, hash `#settings` i `#settings/<sekcja>` | zastępuje modal `Profile`; przycisk w stopce szyny zostaje, zmienia cel |
| Nagłówek: tytuł + status + wyszukiwarka | `.page-header` jak w innych widokach + pole szukania | linia statusu zastępuje `profileStatusMessage` |
| Szyna kotwic 216 px z grupami | lista przycisków w `<nav aria-label="Settings sections">` | poniżej ~640 px szyna zwija się do poziomej listy lub `<select>` |
| Sekcja: nagłówek 19 px + podtytuł | `<h2>` Vollkorn + `mono-meta` | `DESIGN.md`: tytuł `<h2>` przed metadanymi |
| Wiersz 340 px + kontrolki | `.settings-row` (siatka CSS) | próg „wąski” przez `ResizeObserver` na panelu, klasa `is-narrow` |
| Zapis automatyczny + status w nagłówku | tak dla pól prostych; karty providerów zostają z jawnym Save | patrz pytanie Q2 w specu |
| `PolicyToggle`, konta, PIN | pomijamy | |
| Colophon (wersja, linki) | sekcja `About` z wersją huba (`/v1/status`) | wersja z `ink status --json` |

Proponowane grupy i sekcje (docelowo, do zatwierdzenia w specu):

- **Interface:** Language, Appearance (motyw), Density, Zoom (tylko desktop).
- **Estate Steward:** Steward (włączony, nazwa, provider, uprawnienia, iteracje, temperatura, prompt).
- **AI:** Providers (karty CLI/HTTP + dodawanie własnych).
- **Hub:** Status, Active missions limit, CLI profiles.
- **About:** wersja, katalog danych, adres panelu.

## 4. Ryzyka i ograniczenia

1. **Konflikty z pracą w toku.** W głównym worktree jest wiele niezacommitowanych zmian w tych samych plikach: `index.html`, `app.js`, `app/mission-dialog.js`, `app/world-map.js`, `core/dom.js`, `theme-init.js`, `styles/01-shell.css`, `02`, `04`, `05`, `09`, `steward/i18n.js` (inny agent). Ta gałąź startuje od zacommitowanego `develop`, więc przy scalaniu możliwe są konflikty w `index.html`, `app.js` i `steward/i18n.js`. Dlatego plan dopisuje nowe pliki (`app/settings.js`, `settings/*.js`, `styles/10-settings.css`) i zmienia istniejące minimalnie.
2. **CSP.** Cały nowy kod bez `style=` i `innerHTML`; szerokość szyny i progi tylko przez CSS i klasy.
3. **Numeracja ADR.** ADR 0022 jest zajęty przez `0022-tauri-sidecar.md` w `develop` (od 2026-12-22 to ADR 0041), a gałąź `feature/k8s-deploy` ma własny, niezacommitowany ADR „0022” (Kubernetes) do przenumerowania. Ta gałąź bierze **0026**.
4. **Zakres zapisu automatycznego.** Klucze API i ścieżki binarek nie mogą zapisywać się po każdym znaku; zapis idzie po `change`/`blur`, a karty providerów zostają z jawnym Save i testem.
5. **Wymóg dostępności** z Jobstera warto zachować: wiersz zablokowany jest `aria-disabled`, a nie `inert`; stan błędu ładowania jest odróżnialny od ładowania; etykieta każdego pola to prawdziwy `<label for>`.
6. **Bez nowych zależności** (zero npm, zero Go), więc `ACKNOWLEDGMENTS.md` bez zmian.

## 5. Co dalej

Spec [INK-41](../specs/INK-41-settings-view-with-anchor-rail-layout.md) rozbija pracę na zadania z bramką, a [ADR 0026](../adr/0026-settings-view-anchor-rail.md) zapisuje decyzję: widok zamiast modala, wspólny rejestr sekcji, autosave dla pól prostych.
