# AgentInk — narzędzia, paczki i aplikacje: trzy listy

Data: 18 grudnia 2026. Stan repozytorium: gałąź `develop`, commit `c2fd240` plus niezacommitowane zmiany z `git status`.
Autor: Claude (Sonnet 5.5).

> Aktualny, zwięzły obraz stacku z 21.12.2026 (światy, mapa imperium, enkodery, powłoki, profile) jest w
> [`agentink_aktualny_stack_architektoniczny.md`](agentink_aktualny_stack_architektoniczny.md); sekcja 9 tam wylicza, co w tym dokumencie jest już nieaktualne.

## Jak to zostało zebrane

| Lista | Pytanie | Źródło |
|---|---|---|
| **1. Projekt** | Czego używa się, żeby AgentInk budować, testować, lintować i rozwijać? | `justfile`, `mise.toml`, `go.mod`, `*/pyproject.toml`, `.golangci.yml`, `sonar-project.properties`, `infrastructure/compose.sonar.yml`, `ACKNOWLEDGMENTS.md`, ADR 0009 i 0021 |
| **2. Runtime** | Z czego korzysta działająca aplikacja (`inkd`, `ink`, `inkworker`, panel WWW)? | `exec.Command` i `exec.LookPath` w kodzie Go (poza testami), importy Go i Python, zasoby wbudowane w `internal/web/assets`, ADR 0005–0020 |
| **3. Wspomniane, nie wdrożone** | Co pada w specyfikacjach i ADR-ach, ale nie ma śladu w kodzie, albo zostało odrzucone? | `docs/specs/`, `docs/adr/`, `docs/architecture/inventory.md`, `README.md` |

Zasady: wersja bywa podana tylko tam, gdzie repo ją przypina. „Na tej maszynie" to wynik `--version` z 18.12.2026.
Czego nie sprawdzałem: czy narzędzia z listy 2 faktycznie się uruchamiają (nic nie startowałem), oraz wersji bibliotek JS wewnątrz paczek vendored poza tymi z `ACKNOWLEDGMENTS.md`.

---

## Lista 1 — narzędzia, paczki i aplikacje używane w projekcie (praca nad kodem)

### 1.1. Języki i środowiska

| Narzędzie | Wersja w repo | Na tej maszynie | Po co | Gdzie |
|---|---|---|---|---|
| Go | `1.27.5` | `1.27.5` | kompilacja `inkd`, `ink`; wymaga `CGO_ENABLED=1` i kompilatora C przez DuckDB (ADR 0012) | `go.mod`, `mise.toml` |
| Python | `3.14.11` (`scout-lab` wymaga `>=3.14`, `worker` `>=3.12`) | `3.14.11` | worker OCR, Scout Lab | `mise.toml`, `pyproject.toml` |
| uv | `0.14.0` (zakres w `scout-lab`: `>=0.13.9,<0.15.0`) | **`0.13.15`** | menedżer pakietów Pythona i uruchamianie testów | `mise.toml`, `scout-lab/pyproject.toml` |
| mise | brak pinu | nie sprawdzałem | przypina Go, just, Python, uv | `mise.toml` |
| Node.js | nie wymagany | `26.15.0` | tylko `node --test` i `node --check` dla JS panelu (zero `node_modules`) | `justfile` (`web-test`, `web-check`) |

Aktualizacja z 20.12.2026: `mise.toml` obejmuje też `terraform-lsp` (`latest`;
lokalna instalacja rozwiązała tę wersję do `0.0.12`). To serwer językowy
dla edytorów plików Terraform, niewymagany do budowania ani uruchamiania AgentInk.

### 1.2. Runner, kompilacja, testy

| Narzędzie | Wersja | Rola | Gdzie |
|---|---|---|---|
| `just` | `1.59.0` (na maszynie `1.59.0`) | jedyne wejście do zadań: `build`, `test`, `gate`, `e2e`, `race`, `audit`, `provenance`… | `justfile`, ADR 0009 |
| `go test`, `-race` | wbudowane | testy jednostkowe, wyścigi, e2e z tagiem `e2e` | `justfile`, `e2e/` |
| pytest | `>=8` | testy workera i `scout-lab` | `worker/pyproject.toml` |
| Node `--test` | wbudowane | testy modułów ESM panelu | `internal/web/tests/*.test.mjs` |
| `internal/arch` | własny test | pilnuje reguły importów (ADR 0001, 0012) | `internal/arch/arch_test.go` |

### 1.3. Jakość i diagnostyka Go (ADR 0021)

| Narzędzie | Wersja | Rola |
|---|---|---|
| golangci-lint | `v2.16.0` (instalacja do `bin/go-tools`) | lint i formatowanie; konfiguracja z `samber/cc-skills-golang` |
| gopls | `v0.25.0` | diagnostyka plików |
| Delve (`dlv`) | `v1.28.0` | debugowanie `ink` i `inkd` oraz testów |
| benchstat | `golang.org/x/perf@…20261209` | porównanie benchmarków |
| govulncheck | opcjonalny, bez pinu | audyt podatności (`just audit`) |
| SonarQube Community + SonarScanner CLI | obrazy kontenerów z digestami | opcjonalna analiza lokalna (`infrastructure/compose.sonar.yml`) |
| Biome | opcjonalny | `just web-check`, jeśli zainstalowany |

### 1.4. Python: lint i typy

`ruff >=0.6`, `mypy >=1.11`, `types-jsonschema >=4.23` (worker); `ruff` z `target-version = py314` i `line-length = 100` (scout-lab).

### 1.5. Kontenery i narzędzia do Scout Lab

| Narzędzie | Wersja | Po co |
|---|---|---|
| Docker | na maszynie `29.10.2` | budowa obrazu Scout Lab (`docker build`) |
| Podman | na maszynie `4.9.3` | nie wywoływany z kodu, dostępny lokalnie |
| `uv_build` | `>=0.13.9,<0.14` według ADR 0015 | backend budowy pakietu `scout_lab` |

### 1.6. Praca agentowa (przepływ spec-flow)

| Element | Rola |
|---|---|
| `.agents/skills/` (`spec`, `spec-*`, `ink`, `go-quality`, `go-performance`) | skille agentów: spec-flow i polecenia `ink`, wbudowane też przez `skills_embed.go` |
| `.claude/commands`, `.claude/skills` | polecenia Claude Code dla repozytorium |
| `samber/cc-skills-golang` | styl Go i `.golangci.yml` (MIT) |
| Obsidian (vault „Manager") | kopia notatek spec-flow; patrz też lista 2 |
| Zed (`.zed/`), `.impeccable/` | konfiguracja edytora i narzędzia projektowego (zawartości nie czytałem) |
| `gh` | używany w opisach i ADR-ach do PR-ów |

### 1.7. Licencje i procesy

Nowa zależność wymaga ADR i wpisu w `ACKNOWLEDGMENTS.md` (`CLAUDE.md`). `just provenance` pilnuje, żeby w kodzie nie było fragmentów z projektów wzorcowych (ADR 0003). Fonty: Vollkorn, Nunito, Caveat (SIL OFL 1.1).

---

## Lista 2 — z czego korzysta aplikacja w czasie pracy

### 2.1. Własne procesy

| Proces | Co robi |
|---|---|
| `inkd` | demon: HTTP API i panel WWW, magistrala zdarzeń, projekcje, workery asynchroniczne, nadzór nad workerem Pythona |
| `ink` | CLI dla człowieka i agentów (`ask`, `spec`, `hook`, `scout`, `mcp`); łączy się z `inkd` |
| `inkworker` | proces Pythona z `uv run --project worker inkworker serve`; kontrakty JSON Schema; na dziś silnik `stub` |
| panel WWW | statyczne ESM wbudowane w binarkę, bez bundlera i bez `innerHTML`; CSP `default-src 'self'` |

### 2.2. Biblioteki Go (cały zestaw bezpośrednich zależności z `go.mod`)

| Moduł | Wersja | Po co |
|---|---|---|
| `github.com/duckdb/duckdb-go/v2` | `v2.20001.0` (silnik DuckDB `v2.0.1`) | wyrzucalny indeks `hub.duckdb`, analityka decyzji, graf DuckPGQ |
| `github.com/oklog/ulid/v2` | `v2.1.2` | identyfikatory zdarzeń, pytań, stron |
| `github.com/santhosh-tekuri/jsonschema/v6` | `v6.0.3` | walidacja kontraktów (`contracts/*.schema.json`) |
| `github.com/skip2/go-qrcode` | `v0.0.0-20200617…` | macierz QR na stronie |
| `golang.org/x/net` | `v0.65.0` | WebDAV dla czytników |

Reszta stdlib. Klient SSE do API zgodnych z OpenAI to `net/http` bez zależności (ADR 0018).

### 2.3. Zewnętrzne programy wywoływane przez `inkd` / `ink`

Znalezione przez `exec.Command` i `exec.LookPath`.

| Program | Gdzie w kodzie | Obowiązkowy? | Rola | Na tej maszynie |
|---|---|---|---|---|
| `typst` (pin 0.15.x) | `internal/pages/renderpage/typst.go` | tak dla renderu stron | PDF strony i `typst eval` dla stref odpowiedzi | `0.15.1` (przez shim `mise`, po doinstalowaniu) |
| `git` | `app/mission_changes.go`, `app/workspace_files.go`, `knowledge/domain/report_git.go` | tak | diff misji, pliki z `HEAD`, raport zmian | jest |
| `rex` | `agents/domain/rex_ipc.go`, `rex_launch.go`, `agents/deliveranswer/worker.go` | dla dostarczania odpowiedzi i startu misji | orkiestrator agentów (`rex send`, `rex send-key`) | nie ma w `PATH` (sprawdzone 18.12; może być zainstalowany poza `PATH`) |
| `openshell` | `scout/manage/sandbox_runner.go` | opcjonalny | piaskownica Scout Lab (`sandbox create/start/stop/upload`, `forward`) | `0.1.4` |
| `docker` | `scout/manage/sandbox_runner.go` | tylko Scout sandbox | `docker build` obrazu laboratorium | `29.10.2` |
| `uv` | `scout/manage/sandbox.go`, domyślne `worker.command` | tak dla workera i labu | uruchamianie Pythona | `0.13.15` |
| `obsidian` (CLI) | `specflow/obsidianbackup/worker.go` | opcjonalny | kopia notatek spec-flow do vaultu | nie sprawdzałem |
| `claude`, `pi`, `codex`, `agy` | `steward/domain/cli_provider.go`, `vault_catalog.go` | opcjonalne, wybiera operator | lokalni dostawcy AI dla Zarządcy Włości | nie sprawdzałem |
| `ps` | `agents/domain/process_tree.go` | tak (Unix) | drzewo procesów agenta | jest |
| `osascript` (macOS), `zenity` lub `kdialog` (Linux) | `app/project_installer.go` | opcjonalne | natywny wybór folderu przy dodawaniu projektu | nie sprawdzałem |
| `ink` (z `PATH`) | `app/hooks.go`, `scout/manage/handler.go` | tak dla hooków | wywoływany z hooków agentów | po `just install` |

`tesseract` i inne silniki OCR nie są wywoływane. Kod wykrywa `Cargo.toml` tylko po to, żeby oznaczyć cudzy projekt jako `rust`.

### 2.4. Integracje z agentami (hooki i skille)

Instalowane przez `ink hook install`: hooki Claude Code (`~/.claude/settings.json`), rozszerzenie Pi (`~/.pi/agent/extensions/agentink-hook.js`) i dialekt Codex. Skille spec-flow synchronizuje `ink spec sync` (cele: `claude`, `pi`, `codex`). Serwer MCP w `cmd/ink/mcp.go`.

### 2.5. Dostawcy AI Zarządcy Włości (ADR 0018)

Lokalne CLI: Claude Code (Haiku), Antigravity (`agy`), Pi, Codex, każdy z osobnym katalogiem konfiguracji.
Bramki HTTP zgodne z OpenAI: OpenRouter, Cloudflare Workers AI, Google Gemini (Flash-Lite), LM Studio i dowolny własny adres.
Zapytania do modeli przechodzą przez `inkd` (nigdy z przeglądarki), a klucze leżą w `<data>/steward.json` z uprawnieniami `0600`.

### 2.6. Dane i protokoły

| Element | Rola |
|---|---|
| `events.jsonl` | jedyne trwałe źródło prawdy (ADR 0005) |
| `hub.duckdb` | indeks do odtworzenia przy każdym starcie; rozszerzenie DuckPGQ ładowane bez sieci (ADR 0019) |
| `docs/specs/*.md`, `docs/plans/*.md` | pliki w repozytoriach użytkownika; projekcja specyfikacji |
| `steward.json`, `ocr.json`, `zones.json`, `page.json` | konfiguracja Zarządcy i kontrakty stron |
| WebDAV (`x/net/webdav`) | udział z PDF-ami dla czytników e-ink |
| Gniazdo Unix `inkworker.sock` | komunikacja demon ↔ worker (ADR 0007) |
| Syncthing | katalogi synchronizacji odpytywane przez `ingestink` (zewnętrzna aplikacja użytkownika) |
| Tailscale | adres nasłuchu WebDAV ograniczony do `100.64/10` lub pętli zwrotnej (`docs/architecture/security.md`) |

Brak PostgreSQL, SQLite, Redisa i Qdranta w działającym kodzie.

### 2.7. Zasoby osadzone w panelu

| Element | Wersja |
|---|---|
| PixiJS (z `pixi.js/unsafe-eval`) | `8.9.2` |
| CodeMirror 6: `state` 6.7.6, `view` 6.44.3, `commands` 6.11.2, `search` 6.7.3, `language` 6.13.1, `merge` 6.13.0 oraz `lang-*` | wg `ACKNOWLEDGMENTS.md` |
| Własny renderer Mermaid do SVG | `internal/web/assets/mermaid-svg.js` (zgodny z CSP) |
| Fonty Vollkorn, Nunito, Caveat | osadzone w `internal/pages/domain/fonts/` |

### 2.8. Scout Lab (kontener wewnątrz OpenShell)

Obraz `python:3.14-slim-bookworm` z `uv 0.14.0`, użytkownik `1500:1500`. Pakiety: `marimo >=0.26.1,<0.27` (`--headless`, port 2718), `pydantic >=2.14`, `orjson >=3.13`, `structlog >=26.1`. Polityka sieci: `scout-lab/openshell-policy.yaml`.

---

## Lista 3 — wspomniane w specyfikacjach, ADR-ach i dokumentach, ale nie używane

Status: **planowane** = zapisane jako przyszła praca, **odroczone** = świadomie przesunięte, **odrzucone** = ADR mówi „nie", **wstrzymane** = przeniesione ze starszego forka, nieużywane.

| Pozycja | Status | Gdzie wspomniana | Uwagi |
|---|---|---|---|
| **Silnik OCR** (modele wizyjno-językowe 1–9 B) | planowane | ADR 0007, INK-1 (zadanie 4.1, kryterium CER ≤ 0,15) | wybór silnika nie zapadł; worker ma tylko `stub` |
| `supernotelib` 0.7.3 | planowane | `inventory.md:291` | parsowanie `.note` Supernote |
| `pypdf` / `pymupdf` | planowane | `inventory.md:291` | parsowanie PDF i `.mark` |
| `opencv`, `numpy` | planowane | `inventory.md:291` | wyrównanie stron i wykrywanie pól |
| **Qdrant** (z rozszerzeniem `vss` DuckDB jako pierwszy krok) | odroczone | INK-1 (decyzja o analityce), ADR 0005 | podobieństwo wycinków pisma, faza 4 |
| Embeddingi, destylacja preferencji (INK-9), workery Python/DuckPGQ | odroczone | ADR 0019, `INK-9` | rozszerzenie `internal/knowledge/` |
| `modernc.org/sqlite` | **odrzucone** | `inventory.md:291`, ADR 0005 | zamiast tego DuckDB i JSONL |
| Chromium / `chromedp` (render HTML) | **odrzucone** | ADR 0006 | zamiast tego Typst |
| `goldmark` | wstrzymane | `inventory.md` | `specflow` nie renderuje HTML |
| Playwright (zrzuty makiet) | wstrzymane | `inventory.md:179` | narzędzie z forka, niezależne od widoku |
| React, Vite, Tailwind, Radix/shadcn | **odrzucone** | ADR 0012, 0018 | panel ma zostać bez kroku budowania |
| Zewnętrzny dostęp przez Tailscale w INK-3 | **odrzucone** | ADR 0012 | granica Go + Python |
| `herdr`, `tmux` | wstrzymane | `inventory.md` (ryzyka), 7 dokumentów | adaptery orkiestratora z forka; dziś tylko `rex` |
| **Aplikacja Unbrainrot** (Android, MuPDF, rozszerzenie przeglądarki, pasek menu macOS, lokalny `mlplatform`) | planowane jako klient HTTP | ADR 0011 | opcjonalna integracja, AgentInk pozostaje samodzielny |
| BOOX Tab X C + NeoReader, Syncthing | planowane / testowane na urządzeniu | ADR 0011, `inventory.md:323` | „faza 3, na urządzeniu" |
| Supernote Manta przez WebDAV | planowane | ADR 0011 | brak aplikacji na urządzeniu |
| Garnizon (`Garrison`) i `rex` jako runtime | częściowo wdrożone | ADR 0013 | dziś kopiuje/wysyła do działających sesji, bez cyklu życia misji |
| `APIRuntime` (agenci API/MCP z `RunBudget`) | planowane | ADR 0013, `docs/architecture/agent-runtime-and-durable-workflows.md` | obok `RexRuntime` |
| Obsidian: dwukierunkowa synchronizacja vaultu | **odrzucone** | ADR 0012 | zostaje jednokierunkowa kopia |
| Własne przepływy pracy użytkownika (`WorkflowDefinition`) | planowane | `CLAUDE.md` (INK-6, Q4) | dane zamiast sztywnych 7 kolumn |
| Homebrew do instalacji Typst | jednorazowo | INK-2 | opisano jako zgodę właściciela na instalację |
| Systemd dla workera | wspomniane | ADR 0007 | alternatywa dla nadzoru przez `inkd` |

## Co trzeba zainstalować osobno

Te programy nie są pobierane przez `go build`, `uv` ani `just`. Trzeba je mieć na `PATH` (albo wskazać flagą/zmienną środowiskową).

| Program | Czy trzeba | Do czego | Jak sprawdzić | Uwagi |
|---|---|---|---|---|
| **Typst `0.15.x`** | **tak**, dla renderu stron (e-ink, czytniki) | PDF strony pytań i strefy odpowiedzi | `typst --version` | Inna wersja `major.minor` jest odrzucana przy starcie `inkd` (ADR 0006). Binarka z GitHub Releases, menedżer pakietów albo `mise`. **Nie jest wpisany w `mise.toml`.** Własną ścieżkę wskazuje zmienna `AGENTINK_TYPST`. |
| **Rex** | tylko dla Garrison i budzenia agentów | `rex send`, `rex send-key`, start misji | `rex --version` | Wymaga też flagi `--enable-agent-launch`. `--rex-bin auto` szuka w `PATH`, `off` wyłącza. Źródło instalacji nie wynika z repo. |
| **`git`** | tak | diffy misji, raporty | `git --version` | zwykle już jest |
| **`uv`** | tak | worker Pythona, Scout Lab | `uv --version` | pin `0.14.0` w `mise.toml`, lokalnie `0.13.15` |
| **C toolchain (`gcc`/`clang`)** | tak, do budowy | kompilacja DuckDB (`CGO_ENABLED=1`) | `gcc --version` | ADR 0012 |
| **OpenShell** | nie | piaskownica Scout Lab | `openshell --version` | bez niego dostajesz tylko szkielet i komendy do ręcznego uruchomienia |
| **Docker** | nie | budowa obrazu Scout Lab | `docker --version` | tylko Scout sandbox |
| **CLI agentów (`claude`, `pi`, `codex`, `agy`)** | nie | dostawcy Zarządcy Włości | `claude --version` itd. | wystarczy jeden, albo dostawca HTTP |
| **Obsidian CLI** | nie | kopia notatek spec-flow | `obsidian --help` | funkcja domyślnie wyłączona |
| **Biome, govulncheck, SonarQube** | nie | opcjonalna jakość | | jak w liście 1 |

---

## Wnioski i niespójności

1. **Typst jest już zainstalowany (`0.15.1`, przez `mise`), co spełnia pin 0.15.x. Nie ma go jednak w `mise.toml`**, więc nowa maszyna go nie dostanie automatycznie. `rex` nie jest widoczny w `PATH` (ponowne sprawdzenie 18.12). Jeśli leży poza `PATH`, trzeba podać go przez `--rex-bin` albo zmienną `AGENTINK_REX`. `openshell 0.1.4` jest o dziewięć wydań za `v0.1.13`.
2. **Pin uv rozjeżdża się w czterech miejscach.** `mise.toml` i Dockerfile mają `0.14.0`, `scout-lab/pyproject.toml` pozwala `>=0.13.9,<0.15.0`, ADR 0015 mówi `<0.14`, a zainstalowane jest `0.13.15`.
3. **W projekcie nie ma Rusta, PostgreSQL ani Redisa.** Słowo „rust" służy tylko do wykrywania typu cudzych projektów (`project_installer.go:367`).
4. **Największa luka wykonawcza to OCR.** Cały tor rozpoznawania ręcznego pisma (ADR 0007, kryterium CER w INK-1) opiera się na silniku, którego nikt nie wybrał, więc działa tylko z `stub`. Listę 3 warto zacząć czytać od tego wiersza.
5. `ACKNOWLEDGMENTS.md` nie wymienia `x/net` w wersji, `chromedp` ani narzędzi opcjonalnych (`govulncheck`, Biome), a samo przyznaje, że zależności „lądują z licencją, gdy się pojawią". Warto go zsynchronizować z `go.mod` przy następnej zmianie zależności.

---

## Lista 4 — mapa zależności dla aplikacji desktopowej

Poniższy podział jest kontraktem wdrożeniowym dla docelowej aplikacji desktopowej. Tauri 2 jest wariantem podstawowym (`ui/tauri/`); Wails i GPUI pozostają eksperymentalnymi buildami linuksowymi. Żaden shell desktopowy nie otwiera DuckDB ani nie duplikuje panelu — uruchamia sąsiedni proces `inkd` i ładuje jego zweryfikowany, lokalny origin.

```text
desktop shell (Tauri 2)
  ├─ Rust/Tauri + systemowy WebView
  ├─ sidecar: inkd (Go + CGO + DuckDB)
  │    ├─ event log: <data>/projects/<slug>/events.jsonl
  │    ├─ disposable index: <data>/hub.duckdb
  │    ├─ HTTP/SSE panel: 127.0.0.1:11975 (opcjonalnie)
  │    ├─ local IPC: Unix socket (Linux/macOS) / named pipe (Windows — TODO)
  │    ├─ WebDAV + ingestink (opcjonalnie)
  │    ├─ Typst renderer (opcjonalnie)
  │    ├─ Python inkworker przez uv (opcjonalnie)
  │    └─ Rex/CLI agentów/OpenShell (opcjonalnie)
  └─ on-demand CLI: ink (Go, ten sam revision co inkd)
```

### Warstwy i zależności

| Warstwa | Komponenty | Zależności bezpośrednie | Zależność od systemu | Status desktop |
|---|---|---|---|---|
| Shell | Tauri 2, `tauri-plugin-shell`, Tokio, `tempfile` | Rust/Cargo, `ui/tauri/Cargo.lock` | WebView: WebKitGTK (Linux), WebKit (macOS), WebView2 (Windows) | podstawowy |
| Hub | `cmd/inkd`, `internal/app`, HTTP/SSE, WebDAV | Go 1.27.5, CGO, `duckdb-go/v2`, `x/net/webdav` | kompilator C/C++, lokalny socket/pipe | podstawowy |
| CLI | `cmd/ink` | Go, dostęp do socketu/pipe | `git` dla operacji repozytoryjnych | podstawowy |
| Panel | `internal/web/assets`, PixiJS, CodeMirror, Mermaid SVG | zasoby `//go:embed`, bez `npm install` | systemowy WebView tylko w shellu | podstawowy |
| Renderowanie | `internal/pages/renderpage` | binarka Typst `0.15.x` | `typst` na `PATH` lub `AGENTINK_TYPST` | opcjonalny |
| Worker | `inkworker` | Python, `uv`, JSON Schema, Unix socket | Python ≥3.12 (zalecane 3.14), socket plikowy | opcjonalny |
| Agenci | Rex/headless/CLI provider | `rex`, `claude`, `pi`, `codex`, `agy` | zależy od zainstalowanego dostawcy | opcjonalny |
| Scout | OpenShell sandbox, Docker, Marimo | `openshell`, Docker, obraz `python:3.14-slim-bookworm` | Linux sandbox/runtime; nie jest wymagany dla panelu | opcjonalny |

Kolejność uruchomienia: shell wybiera profil i startuje `inkd` → `inkd` tworzy/otwiera katalog danych, event log i przebudowuje `hub.duckdb` → shell sprawdza, że endpoint należy do uruchomionego child processu → WebView ładuje panel → `ink` i opcjonalne workery używają tego samego endpointu. Nie uruchamiać drugiego `inkd` na tym samym katalogu danych.

---

## Lista 5 — katalogi, ścieżki i pliki

### 5.1 Repozytorium i artefakty builda

| Ścieżka | Zawartość | Czy dystrybuować |
|---|---|---|
| `cmd/inkd/`, `cmd/ink/` | źródła huba i CLI | nie, tylko build |
| `internal/web/assets/` | jedyny frontend, osadzany w `inkd` | tak, przez embed |
| `contracts/` | JSON Schema i przykłady kontraktów | tak, jeśli używane przez narzędzia |
| `worker/` | Python worker, `pyproject.toml`, `uv.lock` | opcjonalnie |
| `ui/tauri/` | shell Rust, konfiguracja i lockfile | tylko build desktop |
| `ui/tauri/binaries/` | wygenerowane `inkd-*` i `ink-*` dla target triple | nie commitować |
| `bin/`, `.artifacts/`, `ui/*/target/` | binarki i artefakty lokalne | nie commitować |

### 5.2 Profil użytkownika i katalog danych

Aktualne ścieżki Linuksa dla poszczególnych wariantów instalacji podaje
[mapa katalogów danych i kopii zapasowych](../../deploy/README.md#data-directories-and-backups).
`AGENTINK_DATA` zmienia domyślny katalog danych `inkd`, gdy nie podano `--data`;
nie zastępuje ścieżek przekazanych przez launcher desktopowy lub jednostkę Web.
Każda edycja ma osobny profil; nie należy współdzielić go z kontenerem ani drugim procesem.

| Element | Linux (obecna implementacja) | macOS (docelowa konwencja) | Windows (docelowa konwencja) | Tryb |
|---|---|---|---|---|
| dane huba | bezpośredni `inkd`: `$XDG_DATA_HOME/agentink` lub `~/.local/share/agentink`; pozostałe warianty w mapie | `~/Library/Application Support/AgentInk` | `%LOCALAPPDATA%\\AgentInk` | 0700 na Unix, prywatne |
| log zdarzeń | `<data>/projects/<slug>/events.jsonl` | j.w. | j.w. | źródło prawdy, append-only |
| indeks | `<data>/hub.duckdb` | j.w. | j.w. | 0600, odtwarzalny, nie backup |
| konfiguracja | `<data>/profiles.json`, `<data>/skills.json`, `steward.json`, `scout-equipment.json` | j.w. | j.w. | sekrety 0600/ACL |
| strony/załączniki | `<data>/pages/`, `<data>/dav/`, `<data>/render/`, `<data>/attachments/` | j.w. | j.w. | generowane lub importowane |
| workflow | `<data>/workflows/` | j.w. | j.w. | biblioteka presetów |
| socket | `$XDG_RUNTIME_DIR/agentink.sock`, fallback `<data>/agentink.sock` | katalog runtime aplikacji, Unix socket | named pipe użytkownika (brak implementacji) | lokalny IPC |
| konfiguracja i dane Web | user: `~/.config/agentink-web`, `~/.local/state/agentink-web` (domyślne); DEB: `/etc/agentink-web`, `/var/lib/agentink-web` | nie dotyczy pakietów Web dla Linuksa | nie dotyczy pakietów Web dla Linuksa | zależne od pakietu |

Repozytoria użytkownika pozostają poza `<data>` i są rejestrowane przez `ink project add`; ich `docs/specs/`, `docs/plans/` i pliki projektu są źródłem projekcji. Kopię wykonuj po zatrzymaniu huba, zgodnie z mapą powyżej: zachowaj trwałe dane profilu (w tym historię, konfigurację i załączniki) oraz osobno repozytoria i dane używane spoza profilu. `hub.duckdb` jest odtwarzalnym indeksem, nie kopią zapasową.

### 5.3 Pliki konfiguracyjne i zmienne

Opcjonalne nadpisania domyślnej konfiguracji: `AGENTINK_DATA`, `AGENTINK_SOCKET`, `AGENTINK_HTTP`, `AGENTINK_RENDER`, `AGENTINK_TYPST`, `AGENTINK_WEBDAV`. Dla integracji: `AGENTINK_REX`, `AGENTINK_REX_SERVER`, `AGENTINK_ENABLE_AGENT_LAUNCH`, `AGENTINK_PROFILES_FILE`, `AGENTINK_SKILLS_FILE`, `AGENTINK_SKILL_DIRS`, `AGENTINK_OBSIDIAN_*`, `AGENTINK_WATCH`, `AGENTINK_LOG_LEVEL`, `AGENTINK_LOG_FORMAT`.

`steward.json` może zawierać konfigurację dostawców i klucze — nigdy nie umieszczać go w repozytorium, logach ani pakiecie instalacyjnym. `profiles.json` jest allowlistą binarek agenta, a `skills.json` opisuje reguły/skille; oba powinny być tworzone z uprawnieniami użytkownika.

---

## Lista 6 — instalacja zależności na systemach operacyjnych

### Wspólne minimum (build huba i CLI)

1. Git.
2. Go `1.27.5` (lub wersja zaakceptowana przez `go.mod`), `CGO_ENABLED=1` i działający kompilator C.
3. `just` `1.59.0`, `mise` (zalecane) oraz `uv` `0.14.x`.
4. Python ≥3.12 dla workera; Node.js tylko do testów panelu (`node --test`, `node --check`), bez `node_modules`.
5. Typst `0.15.x` tylko gdy włączone jest renderowanie.

### Linux (Tauri, Web i development)

Pakiety builda (Debian/Ubuntu/Pop!_OS): `build-essential`, `pkg-config`, `curl`, `git`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `libayatana-appindicator3-dev`, `librsvg2-dev`, `libssl-dev`, `libxdo-dev`. Dla AppImage dodatkowo `desktop-file-utils`, `binutils`, `squashfs-tools`; dla Scout opcjonalnie Docker i OpenShell.

Następnie: Rust toolchain (`rustup`, stable), `mise install`, `just build`, a dla desktopu `just tauri-build`. Host musi mieć WebKitGTK zgodny z targetem; instalacja samego `libwebkitgtk-6.0-dev` dotyczy eksperymentalnego Wails GTK4, nie Tauri GTK3. Wails wymaga dodatkowo `libgtk-4-dev` i `libwebkitgtk-6.0-dev`; uruchamiać tylko przez `just wails-*`.

### macOS

Wymagane: Xcode Command Line Tools (`clang`, SDK), Git, Rust przez `rustup`, Go z CGO i `just`/`mise`. Tauri używa systemowego WebKit i nie wymaga GTK/WebKitGTK ani Homebrew do samego shella. Typst można zainstalować przez release binarny, `mise` albo Homebrew; Rex Server i CLI agentów są osobnymi aplikacjami.

Build: `mise install`, `just build`, `just tauri-build`. Weryfikować architekturę (`aarch64-apple-darwin` albo `x86_64-apple-darwin`) i budować `inkd` dla tej samej architektury co shell. `AGENTINK_DATA` może wskazywać katalog testowy; nie używać profilu produkcyjnego w testach.

### Windows

Dla Go: Go toolchain oraz MSYS2/MinGW-w64 lub Visual Studio Build Tools z workloadem **Desktop development with C++** (DuckDB wymaga CGO). Dla Tauri: Rust MSVC toolchain, Visual Studio C++ Build Tools/Windows SDK oraz WebView2 Runtime (zwykle obecny w Windows 10/11). Git i `just` można instalować przez `winget`, Scoop albo mise; `uv` i Python przez instalator python.org/uv.

Obecne ograniczenie: Go hub ma transport Unix socket, a spec desktopowa wymaga named pipe dla Windows; dopóki warstwa `internal/platform/httpapi`/client nie dostanie pipe, Windows desktop nie jest wydaniem produkcyjnym. Można budować i testować shell/sidecar po dodaniu transportu, ale nie deklarować pełnego wsparcia instalacyjnego.

### Czego nie instalować jako osobnej usługi

Nie instalować PostgreSQL, SQLite, Redis ani Qdrant dla bieżącego AgentInk. DuckDB jest biblioteką osadzoną w `inkd`, a `hub.duckdb` jest indeksem odtwarzanym z event logu. Nie instalować Node bundlera, React/Vite ani Chromium do uruchomienia panelu desktopowego.

---

## Lista 7 — macierz gotowości dystrybucji

| Wariant | Linux | macOS | Windows |
|---|---:|---:|---:|
| `inkd` + `ink` (headless) | gotowy | gotowy (CGO) | wymaga transportu pipe |
| Web/systemd | gotowy, opisany w ADR 0023 | nie dotyczy | nie dotyczy |
| Tauri desktop | podstawowy preview/build | podstawowy preview/build | shell możliwy, IPC TODO |
| Wails | eksperymentalny GTK4 | nie zaimplementowano | nie zaimplementowano |
| GPUI | eksperymentalny Linux | nie zaimplementowano | nie zaimplementowano |
| Python worker | opcjonalny | opcjonalny | wymaga weryfikacji socketu i launchera |
| OpenShell Scout | Linux-focused | opcjonalny Docker | nie zakładać |
