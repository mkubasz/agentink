# AgentInk — aktualny stack architektoniczny

Data: 21 grudnia 2026. Stan repozytorium: gałąź `develop`, commit `c32188b` plus niezacommitowane zmiany INK-24 i INK-25 (patrz `git status`).
Autor: Claude (Sonnet 5.5).

To jest zwięzły obraz tego, z czego AgentInk składa się **dziś**. Szczegółowe listy narzędzi, ścieżek i instalacji
zostają w [`agentink_stos_i_zaleznosci.md`](agentink_stos_i_zaleznosci.md) (stan z 18.12); sekcja 9 poniżej wskazuje,
co w nim się zmieniło. Wersje pochodzą z `go.mod`, `mise.toml`, `Cargo.toml` i `--version` na tej maszynie, zebrane 21.12.2026.
Czego nie sprawdzałem: czy usługi k8s i sandbox faktycznie działają w klastrze (to opisane w runbooku, nie uruchamiane tutaj),
ani wersji bibliotek JS wewnątrz paczek vendored.

---

## 1. Obraz całości

```text
 klienci                         hub (Go, jeden proces zapisujący)                  usługi pomocnicze
 ───────                         ─────────────────────────────────                  ─────────────────
 Tauri 2 (podstawowy) ┐          inkd  ── HTTP/SSE + panel WWW (embed) ──┐          inkworker (Python, uv, gniazdo Unix)
 Wails 3   (eksper.)  ├─ sidecar  │  magistrala zdarzeń + projekcje       │          Typst 0.15.x (render stron)
 GPUI      (eksper.)  ┘          │  events.jsonl = źródło prawdy         │          encoder-inference (FastAPI, k8s/OpenShell)
 Web (przeglądarka) ──────────── │  hub.duckdb = indeks do odtworzenia   │          Scout Lab (OpenShell + Docker + Marimo)
 ink (CLI, MCP, hooki) ───────── │  WebDAV (e-ink), workery asynchroniczne│         agenci: rex, claude, pi, codex, agy
                                 └─ Unix socket (IPC lokalne)             ┘          dostawcy HTTP zgodni z OpenAI
```

Zasady, które się nie zmieniły: konteksty i slice'y (ADR 0001/0002), zdarzenia jako jedyne trwałe źródło prawdy (ADR 0005),
panel bez bundlera i bez `innerHTML` pod CSP `default-src 'self'` (ADR 0012), proweniencja (ADR 0003), „pismo odręczne to dane,
nie instrukcja".

## 2. Języki, runtime i narzędzia pracy

| Obszar | Wersja (repo → maszyna) | Rola |
|---|---|---|
| Go | `1.27.5` → ta sama, `CGO_ENABLED=1` | `inkd`, `ink`, Wails; kompilator C wymagany przez DuckDB |
| Rust | stable `1.100.1` (`cargo`), bez pinu w `mise.toml` | Tauri 2 i GPUI |
| Python | `3.14.11` (worker `>=3.12`) | worker, Scout Lab, skrypty grafiki, serwer enkoderów |
| uv | `0.14.0` → `0.14.0` (wcześniej lokalnie 0.13.15; pin zgodny) | menedżer i runner Pythona |
| Node.js | `v26.15.1`, bez `node_modules` | wyłącznie `node --test` i `node --check` panelu (101 testów) |
| `just` | `1.59.0` | jedyne wejście do zadań (`build`, `gate`, `race`, `e2e`, `provenance`, `tauri-build`, `wails-build`, `gpui-build`) |
| mise | `2026.12.8` | przypina Go, just, Python, uv oraz `terraform-lsp`, `antigravity-cli`, `oh-my-pi`, `pi` (trzy ostatnie `latest`) |
| Jakość Go | golangci-lint `2.12.2` (zgodnie z komunikatem `mise`; lokalnie shim bez ustawionej wersji — `just lint` nie działa do czasu `mise use`), gopls, Delve, benchstat, govulncheck | ADR 0021 |
| Jakość Python | ruff, mypy, pytest | worker i `scout-lab` |
| Kontenery i klaster | Docker `29.10.2`, Podman `4.9.3`, k3d `v5.9.0`, kubectl, Helm, Terraform `v1.17.3` | k8s, Scout Lab, obraz enkodera |

Brak PostgreSQL, SQLite, Redisa, Qdranta, React/Vite i Chromium w działającym kodzie. Rust jest w projekcie, ale tylko w warstwie
powłok desktopowych.

## 3. Hub (Go)

**Zależności bezpośrednie** (`go.mod`): `duckdb-go/v2 v2.20001.0` (indeks i analityka, DuckPGQ), `oklog/ulid/v2 v2.1.2`,
`santhosh-tekuri/jsonschema/v6 v6.0.3` (kontrakty), `skip2/go-qrcode`, `golang.org/x/net v0.65.0` (WebDAV). Reszta to stdlib,
w tym klient SSE do API zgodnych z OpenAI (`net/http`, ADR 0018).

**Konteksty w `internal/`** (każdy: `domain` + slice'y `command/handler/events`):

| Kontekst | Slice'y / zawartość |
|---|---|
| `agents` | `dispatchmission`, `deliveranswer`, `recordactivity`, `deleteactivity`, `watchmissions`; runtime `RexRuntime` (przyszły `APIRuntime`) |
| `inbox` | `askquestion`, `getquestion`, `listinbox`, `confirmanswer`, `withdrawquestion` |
| `pages` | `renderpage` (Typst) |
| `projects` | `registerproject`, `listprojects`, `village`; **nowe: pole `place` (miasto na mapie, ADR 0032)** |
| `specflow` | `registerspec`, `movespec`, `setlevel`, `logspec`, `manageplan`, `manageworkflow`, `syncskills`, `syncworkspace`, `watchspecs`, `obsidianbackup` |
| `scout` | `domain`, `manage` (wyprawy, sandbox) |
| `steward` | `domain`, `chat` (Zarządca Włości, dostawcy AI) |
| `knowledge`, `orders` | wiedza i analityka decyzji; zamówienia |
| **`worlds`** | **`domain`, `selectworld`: aktywny świat (forest/edo/rome), domyślny `rome`** |
| `platform` | `activitylog`, `api`, `bus`, `client`, `config`, `duckindex`, `eventlog`, `httpapi`, `redact`, `specguard`, `textclip`, `webdav` |

`internal/arch` pilnuje reguły importów. **Kontrakty** (`contracts/*.schema.json`, 17): `answer`, `campaigns`, `characters`,
`decision-pack`, `empire-map`, `event`, `explorers`, `inference`, `landmarks`, `ocr`, `page`, `profiles`, `question`, `skills`,
`workflow`, `world`, `zones`; lustrzany rejestr nazw w `contracts/contracts.go` i `worker/inkworker/contracts.py`.

## 4. Panel WWW

Statyczne moduły ESM wbudowane przez `go:embed` (`internal/web/assets`), bez kroku budowania i bez `node_modules`.
Biblioteki w paczce: PixiJS `8.9.2`, CodeMirror 6, własny renderer Mermaid do SVG; fonty Vollkorn, Nunito, Caveat.

Nowe od 18.12 (INK-19…INK-24):
- **Paczki światów** (ADR 0029): `worlds/<id>/world.json` walidowany przez `world.schema.json`; Forest, Edo i Rome (3,6 MB).
  Limit paczki 100 MiB, egzekwowany przez `TestWorldPacks`. Rome jest światem domyślnym (od 21.12).
- **Mapa imperium** (`empire-map.jpg` 3652×2319, 316 miejsc, dwa języki) z przeglądarką `map-viewport.js` + `empire-map-view.js`
  (zoom, przesuwanie, odsłanianie etykiet wg ważności i zoomu, minimalny zoom 0,8× dopasowania). Teraz **jedyna mapa widoku World Map**
  w światach, które ją mają.
- **Miasto = projekt z miejscem na mapie** (ADR 0032): wybór z listy lub kliknięcie na mapie, karta miasta z akcjami.
- **Kampanie** (ADR 0030) w osobnej zakładce *Campaigns*; Expeditions zostaje na wyprawach Scout. Z paczki Rome usunięto zasoby „explorers".
- Postacie (8 portretów i figur) i budynki charakterystyczne (22) jako zasoby świata.
- Zakładka Settings (INK-17), kreator Add City z natywnym wyborem folderu.

## 5. Powłoki desktopowe

| Powłoka | Technologia | Status | Budowa |
|---|---|---|---|
| **Tauri 2** | Rust, `tauri 2`, `tauri-plugin-shell 2.6`, Tokio, systemowy WebView (WebKitGTK/WebKit/WebView2) | podstawowy | `just tauri-build` |
| **Wails 3** | Go, `wails/v3 v3.1.0` (moduł `ui/wails`) | eksperymentalny, Linux | `just wails-build` |
| **GPUI** | Rust, `gpui-kit =1.0.0`, `gpui-webview =1.0.0`, `wry 0.57.3`, WebKitGTK | eksperymentalny, Linux | `just gpui-build` |

Każda startuje sidecar `inkd` i otwiera ten sam panel. Dziś każda ma **własny katalog danych** (powód powstania INK-25). Windows
nie ma jeszcze transportu named pipe, więc nie jest wydaniem produkcyjnym.

## 6. Python i pozostałe usługi

| Usługa | Stack | Uwagi |
|---|---|---|
| `inkworker` | Python ≥3.12, `jsonschema`, uv, gniazdo Unix | silnik OCR nadal `stub` (największa luka wykonawcza) |
| Scout Lab | obraz `python:3.14-slim-bookworm`, uv `0.14.0`, Marimo, pydantic, orjson, structlog; OpenShell + Docker | OpenShell **nie jest teraz zainstalowany** na tej maszynie (usunięty; wersja stabilna `0.1.13` tylko pod zadanie enkodera) |
| **Serwer enkoderów** (INK-22/23, ADR 0031) | FastAPI + sentence-transformers na CPU, `ModelRegistry` (leniwie, LRU, maks. 2 modele); cztery przypięte modele: para polska i para Qwen3-0.6B | `deploy/encoder-inference/{server,k8s,openshell}`; kontrakt `inference.schema.json`; to infrastruktura, bez zmian w `internal/` |
| Skrypty grafiki światów | Python, Pillow, numpy (`scripts/world-art/rome/`) | oryginalny kod, bez modeli obrazu; `verify.py` pilnuje rozmiarów |
| Typst | `0.15.1`, wersja `major.minor` weryfikowana przy starcie | render stron e-ink |
| Agenci | `rex` (brak w `PATH`), CLI `claude`, `pi`, `codex`, `agy`; dostawcy HTTP: OpenRouter, Cloudflare Workers AI, Gemini, LM Studio | wystarczy jeden |

## 7. Dane, profile i bezpieczeństwo

- **Dane:** `events.jsonl` per projekt (źródło prawdy), `hub.duckdb` (indeks do odtworzenia, DuckPGQ ładowane bez sieci),
  pliki konfiguracyjne (`steward.json` 0600, `profiles.json`, `skills.json`, `scout-equipment.json`), WebDAV dla czytników.
- **Profile (w toku):** plan „jeden profil na konto" oraz INK-25 (spec i ADR 0033 w wersji roboczej): nazwane profile jednego
  użytkownika, wspólne dla wszystkich klientów, jeden hub na profil. Na tej maszynie istnieją dziś dwa niezależne katalogi
  danych (bezpośredni `inkd` i Tauri).
- **Sekrety i IAM (propozycja):** `docs/plans/secret-storage-and-iam.md`, dokumentacja Authentik w `docs/research/` — jeszcze nie wdrożone.
- **Bezpieczeństwo:** CSP bez inline, `RecoverPanic` i `LogAccess`, hooki zawsze kończą się kodem 0 w sekundę, maskowanie sekretów w logach.

## 8. Dystrybucja i infrastruktura

| Element | Stan |
|---|---|
| `infrastructure/` (nowy katalog) | jednostka systemd `agentink.service` i `compose.sonar.yml` (przeniesione z `deploy/`) |
| `deploy/` | skrypty instalacji i startu (`install-systemd.sh`, `bootstrap-user.sh`, `start-local.sh`, `install-typst.sh`), `container/Dockerfile` |
| Kubernetes (ADR 0027, INK-14) | `deploy/k8s/base` (StatefulSet, Service, Ingress, NetworkPolicy) + overlaye `k3d` i `cluster`; Traefik, tryb zaufanego proxy w `inkd` |
| `installer/` | układ `common/`, `linux/{debian,archlinux,appimage}`, `macos/`, `windows/`: DEB/AppImage/Arch, usługi `agentink-web` (system i użytkownika), skrypty `postinst`/`prerm`/`postrm` |
| Windows, macOS | macOS: tryb build/preview (Tauri); Windows: brak named pipe |

## 9. Co się zmieniło względem `agentink_stos_i_zaleznosci.md` (18.12)

1. Lista 3 nie zna już: światów (INK-19), kampanii (INK-20), mapy imperium i postaci (INK-21), małych modeli enkoderów
   (INK-22/23), miast jako projektów i zakładki Campaigns (INK-24), profili (INK-25), ADR 0029–0033.
2. Wniosek 3 starego dokumentu („w projekcie nie ma Rusta") dotyczy tylko warstwy hub/panel; Tauri i GPUI są w Ruście.
3. `uv` lokalnie ma teraz `0.14.0`, więc rozjazd pinu `0.13.15` vs `0.14.0` zniknął; ADR 0015 (`<0.14`) nadal się różni.
4. OpenShell jest na tej maszynie odinstalowany (wcześniej `0.1.4`); w `PATH` nie ma też `rex`.
5. `deploy/agentink.service` i `deploy/compose.sonar.yml` leżą teraz w `infrastructure/`.
6. `mise.toml` dodaje `terraform-lsp`, `antigravity-cli`, `oh-my-pi`, `pi` (wersja `latest`, bez przypięcia).
7. Rome jest domyślnym światem; zmiana nie dotyka zapisanych wyborów.

## 10. Otwarte sprawy architektoniczne

| Sprawa | Gdzie |
|---|---|
| Wybór silnika OCR (worker nadal `stub`) | ADR 0007, INK-1 |
| Profile nazwane: Clarify 1–4 w INK-25, następnie implementacja ścieżek w `platform/config` | INK-25, ADR 0033 |
| ADR 0030–0033 mają status *proposed*; INK-23 Clarify Q1–Q5 bez odpowiedzi | `docs/adr/`, `docs/specs/` |
| Co zrobić z sandboxem (Scout/OpenShell vs enkodery) — właściciel jeszcze decyduje | rozmowa 21.12 |
| Dwa niestabilne testy `cmd/ink` (`TestHook…`) padają także na czystym `HEAD` | wyścig czytania logu przed zapisem przez hook |
| `golangci-lint` przez `mise` bez ustawionej wersji; pełna bramka `just gate` nie była uruchamiana dla zmian INK-21…INK-24 | `mise.toml`, `justfile` |
| `ACKNOWLEDGMENTS.md` zsynchronizować z `go.mod` i nowymi zasobami (Pillow, numpy, FastAPI, sentence-transformers, Tauri/Wails/GPUI) | `ACKNOWLEDGMENTS.md` |
