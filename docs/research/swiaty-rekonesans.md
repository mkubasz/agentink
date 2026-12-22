# Rekonesans: wiele światów (Forest, Edo, Rzym)

Data: 2026-12-20. Notatka robocza po polsku. Spec, ADR i architektura są po angielsku:
[INK-43](../specs/INK-43-multiple-worlds-and-the-world-pack-template.md),
[ADR 0029](../adr/0029-world-packs-and-core-capabilities.md),
[architektura](../architecture/worlds.md).

## Co jest dziś

1. **Motyw wsi to „theme" w układzie wioski**, nie byt systemowy. `forest` i `edo` żyją w
   `internal/projects/village` (`NormalizeTheme`, `GET /v1/village-styles`) i w pliku
   `.agentink/village.json` (pole `theme`). Zmiana motywu to zmiana pola układu jednego projektu.
2. **Grafika:** `assets/sprites/*.png` (Forest, 9 ról budynków), `assets/sprites/edo/*.webp`
   (210×210), `assets/tiles/{forest,edo}/*.webp` (grunt 240×260, rośliny 200×220), cztery duże JPG w
   `assets/img/`. Renderer wyspy (`app/village-renderer.js`) próbkuje te tekstury, a
   `village-edo-sprites.js` generuje sprajty programowo. Role budynków są stałe: forge, garrison,
   gate, guildboard, library, oak, posthouse, watchtower, windmill.
3. **„World" już istnieje jako widok** (`view-world`, `app/world-map.js`): mapa miast (projektów) z
   sześcioma slotami na `world-map.jpg`. To inna rzecz niż „świat" z Twojej prośby. W kodzie
   nowy byt dostaje nazwę **`realm`**, a w UI napis „World", żeby nie zderzyć nazw.
4. **Scout** to 97 plików: `internal/scout/{domain,manage}`, `internal/knowledge`, `internal/app`,
   `cmd/ink/scout*.go`, `assets/scout*.js`, `05-scout-knowledge.css`. Nazwa „scout" jest w ścieżkach
   API (`/v1/scout/*`), w CLI (`ink scout …`), w zdarzeniach i w stylach.
5. **Scout sandbox** to interfejs `SandboxRunner` + `OpenShellSandboxRunner` (ADR 0015). Jest ogólny
   w swojej istocie (izolowane środowisko uruchomieniowe z polityką), ale mieszka w kontekście Scout
   i niesie szablon Marimo/Python 3.14 oraz teksty po polsku i angielsku.
6. Błąd z INK-16 (motyw wracał do Forest po zdarzeniu SSE, bo wyścig `localStorage` i serwera) to
   ostrzeżenie: źródłem prawdy o aktywnym świecie musi być serwer, nie przeglądarka.

## Wnioski

- **Scout jest zdolnością (capability), nie światem.** Wyprawa badawcza z planem, raportem i
  sandboxem może w Rzymie nazywać się „wyprawą", a „podbój" jest czymś nowym. Świat dostarcza
  słownik, wygląd, fabułę i układ; zdolność dostarcza rdzeń.
- **Szablon świata = kontrakt:** manifest + zestaw ról + słownik + motyw + zasoby. Test zgodności
  sprawdza każdy świat tym samym zestawem reguł (tak jak kontrakty JSON Schema, ADR 0008).
- **Zawsze dokładnie jeden aktywny świat**, zapisany na serwerze, ze zdarzeniem w dzienniku.
- Age of Empires to tylko inspiracja. Żadnych zasobów, nazw ani dźwięków z tej gry (prawa autorskie).
