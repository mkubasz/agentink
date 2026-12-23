#import "lib.typ": *
#set text(lang: "pl")

= Przegląd i zasady projektowe

AgentInk to lokalny hub, w którym jedna osoba steruje wieloma agentami programistycznymi w wielu repozytoriach.

Rdzeń to jedna pętla pytań i odpowiedzi:

+ Agent zadaje pytanie przez `agentink-cli ask`.
+ Hub kładzie je w skrzynce (Inbox) i opcjonalnie renderuje jako stronę dla czytnika e-ink.
+ Właściciel odpowiada w panelu WWW albo odręcznie na czytniku.
+ Hub zapisuje potwierdzoną odpowiedź w pliku specyfikacji i budzi czekającego agenta.

Wokół rdzenia działają: „wieś" projektu z tablicą zadań, żywe misje, wyprawy badawcze (Scout), kampanie, asystent AI (Zarządca Włości) i serwer MCP.

#note([O dokumencie], [Stan na 23 grudnia 2026: gałąź `develop`, commit `1a551b6`. Dokument łączy dawne notatki z `docs/research/archive/` i sprawdza je z aktualnym drzewem. Czego nie zweryfikowano, wymienia sekcja 13 i dodatek B.])

== Zasady projektowe

#tbl((auto, 1fr),
  [Zasada], [Znaczenie],
  [Prawdą są zdarzenia], [Dopisywany `events.jsonl` każdego projektu to jedyna trwała historia. Indeksy i projekcje odbudowuje się z niego (ADR 0005).],
  [Jeden zapisujący], [Profil ma dokładnie jeden proces `agentink-service`, który zapisuje. Pozostali klienci rozmawiają z nim.],
  [Konteksty i slice'y], [`internal/<kontekst>/<slice>` z `command`, `handler`, `events`; slice importuje tylko własną `domain`, `platform` i kontrakty. Regułę pilnuje `internal/arch` (ADR 0001, 0002).],
  [Najpierw kontrakty], [JSON Schema w `contracts/` jest walidowany po stronie Go i Pythona (ADR 0008).],
  [Pismo odręczne to dane], [Rozpoznany tekst zostaje w `ocr.json` i zdarzeniach odpowiedzi. Prompt do agenta niesie tylko identyfikator pytania i polecenie `agentink-cli answer`.],
  [Czysta proweniencja], [Żadnego kodu z projektów wzorcowych; `just provenance` ma być czysty (ADR 0003).],
  [Panel bez kroku budowania], [Statyczne moduły ES osadzone przez `go:embed`; ścisłe CSP, brak `innerHTML` i stylów inline (ADR 0012).],
  [Domyślnie lokalnie], [Nasłuch na pętli zwrotnej lub Tailscale, tokeny urządzeń, sekrety nigdy w logach ani zdarzeniach.],
)

= Architektura systemu

#figure(kind: image,
  block(width: 100%, [
    #layer("Klienci", [powłoka Tauri 2 (podstawowa)], [Wails 3 / GPUI (eksperymentalne)], [panel w przeglądarce], [CLI `agentink-cli`, hooki, MCP])
    #v(4pt)
    #layer("Hub `agentink-service` (Go, CGO)", [API HTTP/SSE i wbudowany panel], [magistrala zdarzeń, projekcje, workery asynchroniczne], [gniazdo Unix (lokalne IPC)], [udział WebDAV dla czytników])
    #v(4pt)
    #layer("Dane", [`events.jsonl` projektu (prawda)], [`hub.duckdb` (indeks do odtworzenia)], [konfiguracja, załączniki, strony])
    #v(4pt)
    #layer("Pomocnicze", [`inkworker` (Python, OCR `stub`)], [renderer stron Typst 0.15], [agenci: rex, claude, pi, codex, agy], [Scout Lab (OpenShell, Docker, Marimo)], [serwer enkoderów (FastAPI)])
  ]),
  caption: [Warstwy w czasie pracy. Wszystko nad hubem to klienci; wszystko pod nim jest opcjonalne lub odtwarzalne.],
)

== Konteksty ograniczone

#tbl((auto, 1fr),
  [Kontekst], [Slice'y i zawartość],
  [`agents`], [`dispatchmission`, `deliveranswer`, `recordactivity`, `deleteactivity`, `watchmissions`; dziś `RexRuntime`, planowany `APIRuntime` (ADR 0013)],
  [`inbox`], [`askquestion`, `getquestion`, `listinbox`, `confirmanswer`, `withdrawquestion`],
  [`pages`], [`renderpage`: PDF z Typst ze strefami odpowiedzi (ADR 0006)],
  [`projects`], [`registerproject`, `listprojects`, `village`; pole `place` wiąże miasto z miejscem na mapie (ADR 0032)],
  [`specflow`], [`registerspec`, `movespec`, `setlevel`, `logspec`, `manageplan`, `manageworkflow`, `syncskills`, `syncworkspace`, `watchspecs`, `obsidianbackup`],
  [`scout`], [wyprawy, sejf wyposażenia, runner piaskownicy (ADR 0014, 0015)],
  [`hosts`, `hostd`], [rejestr maszyn zdalnych i demon na wynajętej maszynie, który łączy się z hubem przez gRPC (ADR 0022)],
  [`steward`], [czat Zarządcy Włości i niezależni od dostawcy dostawcy AI (ADR 0018)],
  [`knowledge`, `orders`], [graf decyzji (DuckPGQ), wznowienie sesji, raport; biblioteka promptów i plany bazowe (ADR 0019, 0020)],
  [`worlds`], [aktywny świat (forest, edo, rome); należy do serwera, domyślnie `rome` (ADR 0029)],
  [`platform`], [`activitylog`, `api`, `bus`, `client`, `config`, `duckindex`, `eventlog`, `httpapi`, `redact`, `specguard`, `textclip`, `webdav`],
)

Dwie zasady wykonawcze:

- Przejścia domeny to czyste funkcje `Apply` i `Decide*` bez I/O (wzorzec decider). Wykonanie misji stoi za interfejsem `Runtime`.
- Żywe efekty uboczne (kopia Obsidian, dostarczanie odpowiedzi, wyzwalacze Rex) podpinają się przez `bus.React` na ograniczonych workerach asynchronicznych, opróżnianych w `App.Close()`. W testach są domyślnie wyłączone.

== Przepływ pytania i odpowiedzi

#flow([Agent: `agentink-cli ask`], [`askquestion` zapisuje `QuestionAsked`], [Inbox + render strony + WebDAV], [Właściciel odpowiada (panel lub ink)], [`confirmanswer` -> plik specyfikacji], [`deliveranswer` budzi agenta])

Są dwie drogi odpowiedzi: bezpośrednio w panelu (ADR 0012) i odręcznie na czytniku. Droga odręczna kończy się OCR-em, który dziś używa silnika `stub`. Wybór prawdziwego silnika rozpoznawania to największa luka funkcjonalna (sekcja 13).

== Kontrakty

W `contracts/` leży siedemnaście schematów JSON. Lustrzany rejestr nazw jest w `contracts/contracts.go` i `worker/inkworker/contracts.py`.

- Pytania i odpowiedzi: `question`, `answer`, `ocr`, `page`, `zones`
- Przepływ i zdarzenia: `event`, `workflow`, `decision-pack`, `skills`, `profiles`
- Światy i mapa: `world`, `empire-map`, `landmarks`, `characters`, `campaigns`, `explorers`
- Wnioskowanie: `inference`

= Hub i CLI

== `agentink-service`

Jedna binarka Go. Przy starcie otwiera katalog danych i odbudowuje indeks DuckDB z logów zdarzeń. Potem obsługuje:

- HTTP (domyślnie `127.0.0.1:11975`, wartość `off` wyłącza),
- gniazdo Unix do lokalnego IPC,
- opcjonalny udział WebDAV dla czytników,
- własne workery asynchroniczne.

=== Zależności

Go 1.27.5 — zależności bezpośrednie (`go.mod`):

- `duckdb-go/v2 v2.20001.0`: indeks, analityka, DuckPGQ (wymaga `CGO_ENABLED=1` i kompilatora C),
- `oklog/ulid/v2 v2.1.2`, `santhosh-tekuri/jsonschema/v6 v6.0.3`, `skip2/go-qrcode da1b6568686e`,
- `golang.org/x/net v0.65.0`: WebDAV.
- `google.golang.org/grpc v1.86.0`, `protobuf v1.36.12`,
  `genproto/googleapis/rpc` (`b14227669459`): połączenie demona hosta z hubem.

Klient SSE korzysta z biblioteki standardowej (ADR 0018).

=== Flagi

Każda flaga ma odpowiednik w środowisku (dodatek A).

#tbl((auto, 1fr),
  [Flaga], [Znaczenie],
  [`--data`, `--socket`], [katalog danych, gniazdo Unix],
  [`--http-listen`, `--webdav-listen`], [adresy nasłuchu panelu i udziału],
  [`--render`, `--rex-bin`], [render stron, orkiestrator Rex],
  [`--enable-agent-launch`], [zgoda na żywy start agentów i piaskownic],
  [`--max-active-missions`], [limit równoległych misji (domyślnie 4)],
  [`--obsidian-backup`, `--watch urządzenie=ścieżka`], [kopia vaultu, odpytywane katalogi urządzeń],
  [`--profiles-file`, `--skills-file`, `--skill-dir`], [lista agentów, reguły i katalogi skilli],
  [`--steward-offline`], [Zarządca bez wywołań do modeli],
  [`--log-level`, `--log-format`], [poziom `slog`, `text` lub `json`],
  [`--web-dir`], [panel z dysku (tylko development)],
)

=== Cykl życia

Hub trzyma się zasad projektu: zarządzane `lifecycleUnit`, idempotentne `Close()`, ograniczony kontekst zamykania, `/healthz/live` i `/healthz/ready`, odzyskiwanie po panice oraz logi dostępu bez treści i parametrów zapytań.

== `agentink-cli`

Klient, nigdy drugi demon.

#tbl((auto, 1fr),
  [Grupa], [Polecenia],
  [Pytania], [`ask`, `answer`, `inbox`, `withdraw`],
  [Specyfikacje], [`spec` (`ls`, `show`, `new`, `move`, `level`, `log`, `sync`), `plan`],
  [Misje], [`mission` (`ls`, `preview`, `launch`, `show`, `resume`, `reopen`, `focus`, `stop`)],
  [Wiedza], [`graph`, `report`, `scout`, `module ls`],
  [Maszyny zdalne], [`host` (`add`, `ls`, `ssh`, `allow`, `revoke`, `join`, `run`, `status`, `retry`)],
  [Projekty], [`project` (`add` z `--place`, `list`), `village`, `device`],
  [Integracja], [`hook`, `hook install`, `mcp`, `status`],
)

Hooki zawsze kończą się kodem 0 w ciągu sekundy i maskują sekrety. `agentink-cli hook install` zapisuje hooki dla Claude Code, Pi i dialektu Codex.
=== Kolejka i izolacja misji (ADR 0033)
`inkd.lock` chroni katalog danych przed drugim hubem. Po restarcie hub odtwarza kolejkę z dzienników zdarzeń, nie z DuckDB. Czeka na nasłuch i gotowość Rex. Misja rezerwuje rzeczywisty katalog projektu wraz z podkatalogami aż do potwierdzenia końca.

`folder` oznacza zajęty katalog, `folder_unsure` — brak potwierdzenia końca poprzedniej misji. Pozostałe przyczyny to brak miejsca (`slots`), niedostępny Rex (`runtime`) lub wyłączone uruchamianie (`launching_off`).

`agentink-cli mission launch --worktree` tworzy z HEAD projektu gałąź `agentink/<mission-id>` w `.agentink/worktrees/<mission-id>`. Misje prowadzące specyfikację nie obsługują tej opcji. Sprzątanie chroni aktywne i niepotwierdzone misje oraz niezapisane, nieśledzone lub niescalone zmiany. `--share-folder` przy `launch` lub `reopen` świadomie dopuszcza wspólny katalog.

=== Zmiany i recenzja (ADR 0034)
`recordchanges` i `gitrepo` dostarczają dowodów autorstwa. `mission_changes.go` rozróżnia zmiany misji (`mission`), inne od startu (`other`) i wcześniejsze (`before`). Sam czas zmiany nie dowodzi autorstwa. Panel zapisuje jedną otwartą recenzję na misję. Po zmianie wiersza komentarz może być nieaktualny.

*Send Back* przekazuje identyfikatory i polecenie `agentink-cli review show <review-id>`, nie treść uwag. Po `ReviewDeliveryFailed` ponów wysyłkę ręcznie. *Accept* domyślnie zatrzymuje misję, ale nie zmienia plików ani nie scala gałęzi.

== Maszyny zdalne

ADR 0022, INK-19, propozycja w trakcie wdrażania. Agenci Claude Code mogą działać na wynajętej maszynie (VPS), a hub zostaje lokalnie.

- Demon `agentink-cli host run` na maszynie łączy się z hubem przez tunel SSH i gRPC. Hub nasłuchuje na `--host-listen 127.0.0.1:PORT` (domyślnie wyłączone).
- Maszynę rejestruje `agentink-cli host add`, a jednorazowy kod wymienia na token `host join`. Dostęp do projektów nadaje `host allow`, cofa `host revoke`.
- Przy przerwie w łączu demon trzyma kolejki w pliku (limit `--spool-mb`, domyślnie 256) i wysyła je po powrocie.
- Wynik wraca jako gałąź w repozytorium, którą wypycha lokalna maszyna.
- Hub nie zmienia zasady jednego zapisującego: kopia zdarzeń jest tylko u niego.

== Mapa modułów

ADR 0021 (zaakceptowany), INK-17. Właściciel oznacza w panelu ścieżki projektu jako moduły z ważnością i priorytetem. Mapę zapisuje wyłącznie panel. Agent dostaje ją w poleceniu startowym (informacyjnie), a `agentink-cli module ls` ją odczytuje. Moduł może wskazywać ścieżkę w innym projekcie.

== Integracja z agentami

- Skille (`spec-flow`, `spec*`, `agentink-cli`) są wbudowane i synchronizowane przez `agentink-cli spec sync` do celów `claude`, `pi` i `codex`.
- Zarządca Włości używa lokalnych CLI (Claude Code, Antigravity `agy`, Pi, Codex) albo bramek zgodnych z OpenAI (OpenRouter, Cloudflare Workers AI, Gemini, LM Studio, własny adres).
- Zapytania do modeli zawsze przechodzą przez `agentink-service`, nigdy z przeglądarki. Klucze leżą w `<data>/steward.json` z uprawnieniami `0600`.

= Panel WWW

Panel to zestaw statycznych modułów ES w `internal/web/assets`, osadzonych w `agentink-service`.

- Nie ma bundlera ani `node_modules`. Node służy tylko do `node --test` (101 testów) i `node --check`.
- Wbudowane biblioteki: PixiJS 8.9.2 (wieś i mapy), CodeMirror 6 (diffy przeglądu, podgląd JSON, Markdown), własny renderer Mermaid do SVG oraz fonty Vollkorn, Nunito i Caveat.
- Ścisłe CSP (`default-src 'self'`) zabrania stylów inline i dynamicznego HTML. DOM buduje się funkcjami typu `el(tag, props, ...children)`.

== Widoki

#tbl((auto, 1fr),
  [Widok], [Przeznaczenie],
  [World Map], [projekty jako miasta; w światach z mapą imperium to jedyna mapa (zoom, przesuwanie, etykiety odsłaniane wg ważności i zoomu); karta miasta z *Open city*, *New mission* albo *Found a city here*],
  [Village], [wyspa projektu z budynkami powiązanymi z etapami przepływu; Build Mode; pięć stylów układu],
  [Missions, Inbox, Board], [żywe misje z osią czasu i przeglądem zmian w CodeMirror; pytania grupowane na pięć sposobów; tablica zadań ze specyfikacjami],
  [Zen Mode], [Ctrl+\\ lub przycisk *Zen*: aktywni agenci w poziomych kartach z przełącznikiem Chat, Stream, Diff, pięcioma stanami i skrótami w stylu Neovima (INK-23, zamknięte)],
  [Orders, Plans, Knowledge], [biblioteka promptów, plany bazowe (`docs/plans/*.md`), graf decyzji i wznowienie sesji],
  [Expeditions], [wyprawy Scout z piaskownicą i Marimo; *+ New Expedition* to formularz własnej misji],
  [Campaigns], [kampanie i postacie świata (osobna zakładka od INK-48)],
  [Settings], [widok z własnym adresem i szyną kotwic (ADR 0026), reguły AI, routery i bramki (ADR 0028)],
)

Język (polski, angielski) i motyw (jasny, ciemny) przełącza się w oknie profilu. Polskie teksty leżą w `steward/i18n.js` i są nakładane przez atrybuty `data-i18n*`.

= Światy, mapa, miasta i kampanie

== Światy

*Świat* to paczka danych, nie kod (ADR 0029). Plik `worlds/<id>/world.json` jest walidowany przez `world.schema.json` i deklaruje słownik, motyw, grafikę, charakterystyczne budynki, postacie, kampanie oraz opcjonalnie mapę imperium.

- Paczka ma limit 100 MiB (`TestWorldPacks`). W repozytorium są trzy: Forest, Edo i Rome (ok. 3,6 MB).
- Aktywny jest dokładnie jeden świat. Wybór należy do serwera (`PUT /v1/world`, zdarzenie `WorldSelected`), bo wybór po stronie przeglądarki raz ścigał się ze zdarzeniami SSE (INK-43).
- Od 21 grudnia domyślny jest Rome.
- Scout to zdolność, nie świat. Świat tylko zmienia jego nazwy.

== Mapa imperium

Plik `worlds/rome/empire-cities.json` zawiera 316 miejsc. Każde ma identyfikator, nazwę po polsku i angielsku, długość i szerokość geograficzną, rodzaj, rangę i współrzędne w pikselach na obrazie 3652x2319.

Przeglądarka (`map-viewport.js` z rachunkiem, `empire-map-view.js` z DOM) startuje z 0,8x skali dopasowania. Centruje oś, której obraz nie wypełnia, i nie pozwala oddalić poniżej tego minimum.

== Miasto to projekt

ADR 0032, INK-48. Projekt może mieć opcjonalny identyfikator `place` (małe litery `[a-z0-9-]`, do 64 znaków).

- Zapisują go `POST /v1/projects` i `agentink-cli project add --place`.
- Okno *Add City* daje listę z wyszukiwaniem (zajęte miejsca są oznaczone) albo kliknięcie na mapie.
- Karta miasta oferuje *Open city* i *New mission* dla powiązanego projektu.

== Kampanie

ADR 0030. Kampanie zamieniają wyprawy Scout w zadania w klimacie świata. Mają własną zakładkę. Zestaw grafik „explorers" Rzymu usunięto, ogólny kontrakt `explorers` został.

= Powłoki desktopowe

#tbl((1.8cm, 4cm, 3cm, 1fr),
  [Powłoka], [Technologia], [Status], [Uwagi],
  [Tauri 2], [Rust, `tauri 2`, `tauri-plugin-shell`, Tokio, systemowy WebView], [podstawowa (ADR 0041)], [`just tauri-build`; startuje sidecar `agentink-service`, ładuje jego zweryfikowany adres na pętli zwrotnej, własny proces potomny zatrzymuje przez pidfd na Linuksie],
  [Wails 3], [Go, `wails/v3 v3.1.0`], [eksperymentalna, Linux (ADR 0024)], [GTK 4 i WebKitGTK 6; `just wails-build`],
  [GPUI], [Rust, `gpui-kit`, `gpui-webview`, `wry`], [eksperymentalna, Linux (ADR 0025)], [`just gpui-build`],
)

- Żadna powłoka nie otwiera DuckDB ani nie duplikuje panelu.
- Tryb podglądu (`--preview`) używa profilu tymczasowego i nigdy nie dołącza do zwykłej sesji.
- Windows nie jest celem produkcyjnym: hub nie ma jeszcze transportu named pipe dla lokalnego IPC.

= Dane, profile i przechowywanie

#tbl((3cm, 1fr, 3.6cm),
  [Element], [Miejsce (względem katalogu danych)], [Postępowanie],
  [Logi zdarzeń], [`projects/<slug>/events.jsonl`], [źródło prawdy; w kopii],
  [Indeks], [`hub.duckdb`], [odbudowywany przy starcie; nie jest kopią; tryb 0600],
  [Konfiguracja], [`profiles.json`, `skills.json`, `steward.json`, `scout-equipment.json`, `orders.json`], [sekrety 0600; nigdy do repozytorium],
  [Generowane lub importowane], [`pages/`, `dav/`, `render/`, `attachments/`, `workflows/`, `activity/<misja>/`], [zachować to, czego nie da się odtworzyć],
  [Laboratoria Scout], [`scouts/<id>/lab/`], [zachować notatniki i wyniki],
  [Gniazdo], [`$XDG_RUNTIME_DIR/agentink.sock`, zapas `<data>/agentink.sock`], [zasób sesji; nie kopiować],
)

- Repozytoria użytkownika leżą poza katalogiem danych i pozostają źródłem projekcji specyfikacji i planów.
- Profil może mieć tylko jeden proces zapisujący.
- Kopię robi się przy zatrzymanym hubie.

== Stan dzisiejszy

Położenie danych zależy od sposobu uruchomienia huba, więc zmiana interfejsu może wyglądać jak utrata danych:

#tbl((1fr, 1fr),
  [Sposób uruchomienia], [Domyślny katalog danych (Linux)],
  [Bezpośredni `agentink-service`], [`~/.local/share/agentink`],
  [Tauri / Wails / GPUI], [`~/.local/share/com.aispiritlabs.agentink[.wails|.gpui]/hub/data`],
  [Web jako usługa użytkownika], [`~/.local/state/agentink-web`],
  [Web z DEB (systemowy)], [`/var/lib/agentink-web`],
  [Ręczna usługa systemowa], [`/var/lib/agentink`],
)

== Kierunek: nazwane profile

INK-49, ADR 0043, propozycja. Jeden użytkownik systemu ma wiele nazwanych profili w `…/agentink/profiles/<nazwa>/`. Każdy profil jest samodzielny i ma jeden hub.

- Kolejność wyboru: `--profile`, `AGENTINK_PROFILE`, zapisany `active-profile`, potem `default`.
- `--data` oznacza własny profil bez nazwy. Podgląd to profil efemeryczny. Import kopiuje jawnie i nigdy nie scala.
- Osobny, opcjonalny pakiet `agentink-server` uruchamiałby dedykowaną tożsamość usługi, bez domniemanej obsługi wielu użytkowników.
- Układ osobisty idzie za XDG (config, data, state, cache, runtime). Przeniesienie `hub.duckdb` do cache wymaga zmian w kodzie i sprawdzonej pełnej odbudowy.
- Istniejące instalacje Web DEB zachowują dotychczasowy tryb do świadomej decyzji administratora.

Otwarte pytania Clarify Q1-Q4 dotyczą układu, losu dwóch istniejących katalogów, miejsca zapisu aktywnego profilu i profili równoległych.

= Scout i cykl życia piaskownicy

`agentink-service` steruje laboratorium z hosta. NVIDIA OpenShell uruchamia w kontenerze edytor Marimo i notatnik Pythona 3.14. Agent badawczy Scout jest osobnym procesem, więc zatrzymanie wyprawy nie zatrzymuje jej laboratorium.

Trzy sygnały znaczą różne rzeczy:

- `config.status`: przygotowanie,
- `runner_state`: ostatnia operacja zarządzana lub stan wywnioskowany z sondy portu,
- `marimo_reachable`: ostatnia odpowiedź HTTP na pętli zwrotnej.

#flow([Przygotowanie: pliki na hoście, zdarzenie `ScoutSandboxProvisioned`], [Start: docker build, OpenShell create + forward], [Sonda portu 2718, 35 s], [Edycja: zapis na hoście, próba wysłania], [Stop: piaskownica zostaje])

== Przygotowanie

`POST …/sandbox/init` tworzy `<data>/scouts/<id>/lab/` z Dockerfile, `pyproject.toml`, polityką OpenShell, notatnikiem, testami i kopią raportu. Kontener nie startuje. Odświeżenie szablonu nadpisuje wygenerowane pliki.

== Start

Wymaga `--enable-agent-launch`, przygotowanego laboratorium, Dockera i OpenShell.

- Limity: budowa obrazu 5 min, utworzenie 2 min, gotowość 35 s przy sondzie co 500 ms.
- HTTP 200-499 uznaje się za osiągalność. Nie dowodzi to tożsamości usługi.
- Przekroczenie czasu gotowości zostawia już utworzoną instancję odłączoną.

== Edycja

`PUT …/sandbox/file` zapisuje plik na hoście, potem próbuje go wysłać. Błąd wysyłki zwraca ostrzeżenie i nie cofa zapisu. Nie ma ciągłej synchronizacji dwukierunkowej.

== Stop

Stop przerywa start, zdejmuje przekierowanie i zatrzymuje piaskownicę, zostawiając ją oraz katalog roboczy. Ponowny start używa istniejącej instancji zamiast wdrażać nowy obraz.

- Zamknięcie przeglądarki niczego nie zatrzymuje.
- Łagodne zamknięcie huba nie zatrzymuje odłączonych instancji.
- Po restarcie huba nic nie jest uzgadniane z OpenShell.

== Izolacja

Wynika z polityki laboratorium:

- UID/GID 1500, `/app` tylko do odczytu,
- zapis tylko w `/sandbox`, `/home/sandbox`, `/tmp`, `/dev/shm`,
- Landlock w trybie `best_effort`,
- ruch wychodzący ograniczony do PyPI (odczyt) i API GitHub (arXiv opcjonalnie).

#note([Czego nie sprawdzono], [Powyższe wynika z lektury kodu. Nie uruchamiano piaskownicy, żeby potwierdzić egzekwowanie, przekierowanie ani restart. OpenShell nie jest teraz zainstalowany na maszynie deweloperskiej (stabilna 0.1.13 służy tylko zadaniu enkodera).])

= Serwer enkoderów i wybór modeli

INK-46/47 i ADR 0031 dodają działającą na CPU usługę FastAPI. Zwraca wektory (bi-encodery) i oceny par (cross-encodery) dla czterech przypiętych modeli z Hub. To infrastruktura w `deploy/encoder-inference/{server,k8s,openshell}` z kontraktem `contracts/inference.schema.json`, bez zmian w `internal/`.

== Działanie usługi

- `ModelRegistry` ładuje leniwie, wypiera wg LRU i trzyma najwyżej dwa modele.
- W czasie pracy `HF_HUB_OFFLINE=1`. Wagi leżą na PVC wypełnianym raz przez Job pobierający.
- Dostęp: token bearer z Secret, NetworkPolicy wpuszczająca tylko oznaczone pody klientów.
- Proces działa bez roota, na systemie plików tylko do odczytu.
- Piaskownice OpenShell docierają do usługi przez providera wstrzykującego token.

== Wybór modeli

#tbl((2.3cm, 4.6cm, 2.6cm, 2cm, 1fr),
  [Rola], [Model], [Rozmiar], [Licencja], [Dlaczego],
  [Domyślny bi-encoder], [`OPI-PIB/PolDense-150M`], [149 M, 596 MB], [gemma], [PIRB NDCG\@10 61,07, najlepszy poniżej 200 M],
  [Domyślny cross-encoder], [`sdadas/polish-reranker-base-ranknet`], [124 M, 498 MB], [Apache-2.0], [PIRB-Rerankers 60,32],
  [Para „angielska"], [`Qwen3-Embedding-0.6B`, `Qwen3-Reranker-0.6B`], [po 596 M], [Apache-2.0], [czysta licencja; PIRB tylko 50,71, więc nie domyślna dla polskiego],
  [Zapas (bez Gemmy)], [`multilingual-e5-base` + `bge-reranker-v2-m3`], [279 MB int8 + 2,3 GB], [MIT / Apache-2.0], [dojrzałe, ONNX; słabszy polski],
)

Odrzucone jako domyślne:

- `jina-*` (CC-BY-NC-4.0),
- EmbeddingGemma (dostęp bramkowany),
- `bge-m3` jako bi-encoder (duży jak na wynik),
- modele wymagające `trust_remote_code`.

Ryzyka do rozstrzygnięcia na własnych danych:

- PolDense deklaruje tylko polski, a dokumenty właściciela mieszają polski z angielskim.
- Licencja `gemma` nie jest licencją OSI, a jej zasady użycia przechodzą na pochodne. Przed dystrybucją potrzebny jest ADR i wpis w `ACKNOWLEDGMENTS.md` (INK-22, pytanie 2).
- Liczby pochodzą głównie od autorów modeli. Opóźnień i pamięci *nie zmierzono*, bo w środowisku badawczym nie było `torch`.

== Uczenie

Wagi bazowe pozostają zamrożone. Uczenie tworzy adapter lub nową wersję obok.

- Bi-encoder: `MultipleNegativesRankingLoss` (wariant z cache dla małej pamięci), `MatryoshkaLoss` tam, gdzie model go wspiera.
- Cross-encoder: BCE lub RankNet z twardymi negatywami z bi-encodera.
- Najtańszy start: regresja logistyczna lub mały MLP na zamrożonych wektorach (`partial_fit`), centroidy klas i kNN albo ranker LightGBM na cechach BM25, wyniku i świeżości.

Zabezpieczenia:

- niski krok uczenia lub LoRA, dane replay, interpolacja wag,
- po każdym uczeniu ponowne wektoryzowanie; wektory wersjonowane jako `model_id + adapter_id + prefix`,
- uczenie tylko na parach tekstów; treści odręcznych nie podaje się do promptu agenta,
- podział ewaluacji po dokumencie,
- adapter promowany tylko, gdy nDCG\@10 rośnie o próg, a ogólny zbiór kontrolny nie spada.

== Plan oceny

- *Dane:* ok. 120 zapytań (połowa polskich, połowa angielskich, część mieszana, 20 trudnych międzyjęzykowych) nad fragmentami własnych dokumentów repozytorium. Podział 70/30 po dokumencie.
- *Metryki:* nDCG\@10, Recall\@5/20, MRR\@10 osobno dla języków oraz zysk z rerankera. Do tego opóźnienia p50/p95, czas indeksowania, szczytowa pamięć i dysk.

Reguła wyboru:

+ Odrzucić modele ponad budżet (p95 powyżej 1 s bez rerankera lub pamięć ponad 4 GB).
+ Uszeregować wg 0,6 PL + 0,4 EN, przy angielskim nie gorszym niż 3 pkt od `multilingual-e5-base`.
+ Przy różnicy poniżej 1,5 pkt wybrać mniejszy model i lepszą licencję.
+ Reranker włączyć tylko przy zysku co najmniej 2 pkt.

= Bezpieczeństwo, sekrety i tożsamość

== Model zagrożeń

Źródło: `docs/architecture/security.md`. Pismo odręczne i wszystko z czytnika to dane niezaufane.

- Kroki krytyczne wymagają strefy `stamp`.
- Udział nasłuchuje wyłącznie na Tailscale lub pętli zwrotnej, z haszowanym tokenem na urządzenie.
- Uprawnienia agentów pozostają niezależne od huba.
- Aktywność misji (pliki `0600`, katalogi `0700`), zamówienia i tokeny urządzeń mają jawne reguły przechowywania.

Wdrożone zabezpieczenia: ścisłe CSP, `RecoverPanic` i `LogAccess` ze znormalizowanymi wzorcami, maskowanie sekretów w hookach i logach oraz idempotentne klucze startu misji.

== Sekrety i IAM

Propozycja, niewdrożona. Rozdziela dwa rodzaje kont: tożsamość osób logujących się do AgentInk (IAM) i poświadczenia, których AgentInk używa do innych systemów (sekrety).

- Sekrety nigdy nie trafiają do DuckDB, PostgreSQL, plików JSON, historii zdarzeń ani logów.
- Magazyn: Defne (sejf SQLCipher) jako podstawowy dla Personal. Dla Server dopiero po wykazaniu bezobsługowego startu z odrębną tożsamością usługi. Alternatywy: Secret Service, Keychain, Credential Manager, `pass`, Bitwarden Secrets Manager, HashiCorp Vault.
- `agentink-service` sprawdza tożsamość, profil, projekt, operację i cel, domyślnie odmawia, po czym zleca operację lokalnemu pośrednikowi. Agent, model i panel widzą tylko wynik.
- Audyt zapisuje czas, podmiot, zasób, operację i wynik, bez treści.
- Personal wyprowadza właściciela z konta systemowego. Server rozpoznaje użytkowników po OIDC `iss` + `sub` i potrzebuje źródła grup (mapowanie lub SCIM).
- Polityki leżą w trwałym `iam/policies.json`, zapisywanym wyłącznie przez hub, nigdy w odtwarzalnym indeksie.

#note([Do zrobienia], [`steward.json` może dziś zawierać klucze. Migrować za zgodą właściciela, zastąpić wartości referencjami i obrócić klucze, jeśli mogły zostać ujawnione.])

== authentik

Wersję 2026.11.1 zbadano jako opcjonalnego dostawcę tożsamości dla Server, nie jako wymaganie.

- Samohostowany IdP (Python 3.14 i Rust, PostgreSQL 14-18, bez Redisa) z przepływami i etapami, politykami, OIDC, SAML, outpostami LDAP/RADIUS/proxy i SCIM.
- Wdrażany przez Compose, Helm lub AWS.
- W połączeniu z OpenShell: authentik potwierdza tożsamość (OIDC z PKCE), brama sprawdza dostęp, piaskownica egzekwuje izolację.
- To była analiza statyczna kodu. Authentik, Helm ani bramy nigdy nie uruchamiano.

= Narzędzia, bramka jakości i przebieg pracy

#tbl((auto, 1fr),
  [Obszar], [Narzędzia (wersje z `go.mod`, `mise.toml`, `Cargo.toml`)],
  [Języki], [Go 1.27.5 (CGO), Rust stable 1.100.1, Python 3.14.11 (worker wymaga 3.12+), Node 26 tylko do testów panelu],
  [Runner], [`just` 1.59.0 to jedyne wejście: `build`, `test`, `gate`, `race`, `e2e`, `provenance`, `tauri-build`, `wails-build`, `gpui-build`, `packages`, `package-arch`; `mise` przypina narzędzia, w tym `terraform-lsp`, `antigravity-cli`, `oh-my-pi`, `pi` (latest, bez pinu)],
  [Jakość Go (ADR 0040)], [golangci-lint v2.16.0, gopls v0.25.0, Delve v1.28.0, benchstat, govulncheck; instalowane do ignorowanego `.bin/go-tools`; opcjonalnie SonarQube z `infrastructure/compose.sonar.yml`],
  [Python], [uv 0.14.0, ruff, mypy, pytest; obraz Scout Lab `python:3.14-slim-bookworm`],
  [Kontenery i klaster], [Docker, Podman, k3d 5.9, kubectl, Helm, Terraform],
  [Nieużywane], [PostgreSQL, SQLite, Redis, Qdrant, React/Vite/Tailwind, Chromium (odrzucone lub odroczone w ADR)],
)

== Gdzie leżą wyniki

- `.bin/`: lokalne binarki (ignorowane przez git),
- `.artifacts/`: paczki i artefakty wydań,
- `ui/tauri/target/`: wyniki budowy Tauri.

== Przebieg pracy

Spec-flow: analityk, badacz, architekt, deweloper, qa.

- Specyfikacje: `docs/specs/`. ADR: `docs/adr/`. Notatki architektury: `docs/architecture/`. Wszystko po angielsku.
- `docs/research/` może być po polsku.
- `just gate` (testy, lint, proweniencja) działa przed każdym commitem.
- `just e2e` kończy każdą fazę, a `just race` obejmuje prace nad współbieżnością.

== Programy zewnętrzne

Wywołuje je `agentink-service`: `typst` (0.15.x, przypięte do `major.minor`, wymagany do renderu stron), `git`, `rex`, `openshell`, `docker`, `uv`, `obsidian`, CLI agentów, `ps` oraz natywny wybór folderu (`osascript`, `zenity` lub `kdialog`). Silniki OCR, jak `tesseract`, nie są wywoływane.

= Dystrybucja i wdrożenie

== Instalatory

Katalog `installer/` jest pogrupowany wg systemu i dystrybucji. Pliki wspólne leżą w `common/`.

#tbl((auto, 1fr),
  [Ścieżka], [Zawartość],
  [`common/`], [`agentink.env`, `install-release.sh`, `openshell-upgrade.sh`],
  [`linux/`], [`build.sh` (archiwa curl, DEB, AppImage, `install.sh`), `install-user.sh`, jednostki systemd, `agentink-web-cli`],
  [`linux/debian`, `linux/archlinux`, `linux/appimage`], [`build-deb.sh` z `postinst`, `prerm`, `postrm`; `PKGBUILD` z `build.sh`; `AppRun` i licencja runtime (runtime Type 2 przypięty skrótem)],
  [`macos/`, `windows/`], [tylko notatki; binarki przez `just release-mac` i `just release-windows`],
)

== Edycje

- *Web*: hub jako usługa, port 11975.
- *Tauri*: desktop.

Instalacje Web wzajemnie się wykluczają: usługa użytkownika przez `systemctl --user` albo DEB z `DynamicUser` i `ProtectHome=yes`. Zmiana edycji nie migruje danych (ADR 0042).

Pliki wykonywalne trafiają do `.bin/`. Instalatory: `installer/common/`, `installer/linux/`. Systemd: `infrastructure/agentinkd.service`. Scout Lab: `sandboxes/scout-lab/`. Docker/Kubernetes: `deploy/`.

== Kubernetes

ADR 0027, INK-40. `deploy/k8s/base` (StatefulSet, Service, Ingress, NetworkPolicy) z overlayami `k3d` i `cluster`, Traefik z przodu i tryb zaufanego proxy w `agentink-service`.

== Macierz platform

#tbl((auto, auto, auto, auto),
  [Wariant], [Linux], [macOS], [Windows],
  [`agentink-service` + `agentink-cli`], [gotowy], [gotowy (CGO)], [wymaga transportu pipe],
  [Usługa Web], [gotowa (ADR 0042)], [nie dotyczy], [nie dotyczy],
  [Desktop Tauri], [build i podgląd], [build i podgląd], [możliwy, brak IPC],
  [Wails / GPUI], [eksperymentalne], [nie zaimplementowano], [nie zaimplementowano],
  [Worker Python], [opcjonalny], [opcjonalny], [do weryfikacji],
  [Scout przez OpenShell], [nastawiony na Linux], [opcjonalnie Docker], [nie zakładać],
)

== Wymagania budowy

- *Linux:* `build-essential`, `pkg-config`, pakiety deweloperskie GTK 3 i WebKitGTK 4.1 (Tauri) oraz `desktop-file-utils`, `binutils`, `squashfs-tools` dla AppImage. Wails potrzebuje GTK 4 i WebKitGTK 6.
- *macOS:* Xcode Command Line Tools, Rust, Go z CGO. `agentink-service` budować dla tej samej architektury co powłoka.
- *Windows:* Go z MinGW-w64 lub MSVC, Rust MSVC, Visual Studio Build Tools, WebView2.

Odbiór na czystym systemie: okno startuje, panel i zdarzenia się ładują, profil przetrwa ponowne otwarcie i żaden drugi proces nie zapisuje do tego samego katalogu. Dziś budowane jest tylko `amd64`.

= Stan, ryzyka i sprawy otwarte

== Stan specyfikacji

#tbl((auto, 1fr),
  [INK], [Status · 2026-12-23],
  [2, 5, 9, 24, 25, 26, 28, 29, 40, 42, 46, 47, 49, 50], [todo],
  [19, 41, 43, 44, 45, 48], [doing],
  [15], [blocked],
  [27 · archive], [`step: done`, `status: doing`],


)

== Sprawy otwarte

+ Brak prawdziwego silnika OCR, tylko `stub` (ADR 0007).
Po scaleniu przeszły `just gate` i `just race` (Scout Lab: izolowane środowisko uv).


+ `ACKNOWLEDGMENTS.md` trzeba zsynchronizować z `go.mod` i nowszymi zasobami (Pillow, numpy, FastAPI, sentence-transformers, Tauri, Wails, GPUI).
+ Kierunek sandboxa (Scout/OpenShell a enkodery) nie jest rozstrzygnięty.
+ Profile (INK-49) oraz sekrety i IAM to na razie projekty.
+ Pin `uv` różni się w czterech miejscach (`mise.toml` i Dockerfile 0.14.0, zakres w Scout Lab, ADR 0015 `<0.14`).
+ Pytanie o licencję `gemma` dla PolDense.

== Odroczone i odrzucone

- *Odrzucone:* SQLite, render przez Chromium, React i Vite, dwukierunkowa synchronizacja Obsidian.
- *Odroczone:* Qdrant i embeddingi poza krokiem DuckDB, `supernotelib`, `pypdf`, `opencv`.
- *Wstrzymane:* adaptery `herdr` i `tmux`.
- *Planowane:* klient Unbrainrot, ścieżki urządzeń BOOX i Supernote, `APIRuntime`, własne przepływy użytkownika.

= Rejestr decyzji

#tbl((auto, 1fr, auto),
  [ADR], [Decyzja], [Status],
  [0001-0002], [Konteksty ograniczone, rdzeń zdarzeniowy, vertical slices; układ monorepo], [proposed],
  [0003], [Odbudowa clean-room i proweniencja], [proposed],
  [0004], [Ścieżka modułu Go], [proposed],
  [0005-0008], [Format logu zdarzeń; render stron w Typst; nadzorowany worker Python; kontrakty JSON Schema], [proposed],
  [0009], [`just` jako runner zadań], [accepted],
  [0010-0011], [Kontroler Go dla przepływu opartego na dowodach; samodzielny hub integrujący się z Unbrainrot przez kontrakt], [proposed],
  [0012], [Hub zorientowany na przeglądarkę, odtwarzalny indeks DuckDB, odpowiedzi bezpośrednie], [accepted],
  [0013], [Uogólnione przepływy, dyspozycja niezależna od runtime, wsadowe rundy Clarify], [accepted],
  [0014-0015], [Wyprawy Scout, sejf wyposażenia, mapa PixiJS; piaskownica OpenShell + Marimo], [proposed],
  [0016], [Aktywność misji z hooków agentów], [accepted],
  [0017-0019], [Przegląd w CodeMirror; Zarządca Włości i dostawcy AI; baza wiedzy i DuckPGQ], [proposed],
  [0020], [Kontekst Orders i zapisywalne plany bazowe], [accepted],
  [0021 (moduły)], [Mapa modułów żyje w hubie i zapisuje ją tylko panel], [accepted],
  [0022 (host)], [Demon na wynajętej maszynie łączy się z hubem przez gRPC; hub trzyma jedną kopię], [proposed],
  [0023 (Zarządca)], [Długie sesje CLI Zarządcy, telemetria misji i widoczność `DeliveryFailed`], [accepted],
  [0024–0025], [Wails, GPUI], [proposed],
  [0026-0028], [Widok Settings, Kubernetes za Traefik, reguły i routery AI], [proposed],
  [0029-0031], [Paczki światów; kampanie; serwer enkoderów], [proposed],
  [0032], [Miasta na mapie], [proposed],
  [0033–0034], [Izolacja misji, autorstwo zmian i recenzje], [accepted],
  [0035–0036], [Menedżer i szablony sandboxów], [proposed],
  [0040–0044], [Go, Tauri, Linux, profile, nazwy programów], [proposed],
)



= Dodatek A: konfiguracja

#tbl((auto, 1fr),
  [Zmienna], [Działanie],
  [`AGENTINK_DATA`, `AGENTINK_SOCKET`, `AGENTINK_HTTP`], [katalog danych, gniazdo Unix, nasłuch panelu (flagi mają pierwszeństwo)],
  [`AGENTINK_RENDER`, `AGENTINK_TYPST`], [render stron włączony lub nie; ścieżka do Typst],
  [`AGENTINK_WEBDAV`, `AGENTINK_WATCH`], [adres udziału dla czytników; synchronizowane katalogi do odpytywania],
  [`AGENTINK_REX`, `AGENTINK_REX_SERVER`, `AGENTINK_ENABLE_AGENT_LAUNCH`], [binarka orkiestratora (`auto`, `off`, ścieżka); etykieta serwera; zgoda na żywy start misji],
  [`AGENTINK_PROFILES_FILE`, `AGENTINK_SKILLS_FILE`, `AGENTINK_SKILL_DIRS`], [lista dozwolonych binarek agentów; reguły skilli; zatwierdzone katalogi skilli],
  [`AGENTINK_OBSIDIAN_*`, `AGENTINK_STEWARD_OFFLINE`], [przełączniki kopii vaultu; tryb offline Zarządcy],
  [`AGENTINK_MAX_ACTIVE_MISSIONS`, `AGENTINK_LOG_LEVEL`, `AGENTINK_LOG_FORMAT`], [limit misji (4); poziom `slog`; `text` lub `json`],
    [`AGENTINK_HOST_LISTEN`], [adres nasłuchu dla maszyn zdalnych (domyślnie wyłączony)],
[`AGENTINK_PROFILE` (planowana)], [nazwany profil (INK-49)],
)

= Dodatek B: źródła i weryfikacja

== Źródła

Notatki z `docs/research/archive/` (katalog usunięto z drzewa w commicie `0d31b22`, treść jest w historii git):

- aktualny stack architektoniczny (21.12) i zestawienia narzędzi i zależności (18.12),
- rekonesans modeli enkoderowych (21.12),
- refaktoryzacja profili i danych (20.12),
- sekrety i IAM, cykl życia piaskownicy Scout,
- rekonesans światów (20.12),
- PDF o architekturze desktopu z 19.12 wraz z diagramami,
- dokumentacja authentik 2026.11.1.

Aktualne fakty odczytano ponownie z `README.md`, `go.mod`, `justfile`, `mise.toml`, `installer/`, `docs/adr`, `docs/specs`, `docs/architecture` i `./.bin/agentink-cli --help`.

== Niezweryfikowane

- działanie Kubernetes, serwera enkoderów i piaskownicy w klastrze,
- wersje bibliotek wewnątrz vendorowanego JavaScriptu,
- zachowanie instalatorów macOS i Windows,

- opóźnienia i jakość modeli na danych właściciela.
