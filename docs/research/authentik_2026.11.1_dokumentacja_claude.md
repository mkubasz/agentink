# authentik 2026.11.1 — dokumentacja funkcjonalna i techniczna (wersja Claude)

Wydanie: `version/2026.11.1`, commit `c306447fdeff77b34c2600f70bc0c47d5edec516` (ten sam co w opracowaniu PDF).
Data przeglądu: 18 grudnia 2026. Język: polski. Autor: Claude (Sonnet 5.5).

> **Interpretacja zadania.** Polecenie mówiło o „repository authenitk". Przyjąłem, że chodzi o `goauthentik/authentik`,
> bo opracowanie w `docs/research/` (`authentik_2026.11.1_dokumentacja_PL.pdf`, 69 stron) dotyczy właśnie jego, a lista
> tematów (funkcje, architektura, wzorce, baza, deploy, OpenShell) pokrywa się z jego spisem treści. To nie jest repozytorium
> `agentink`, w którym leży ten plik. Jeśli chodziło o `agentink`, trzeba to powtórzyć dla niego.

## 0. Metoda i granice

| Co | Jak |
|---|---|
| Źródło | Płytki klon taga `version/2026.11.1` w katalogu tymczasowym. Lokalnej kopii authentik w workspace nie było. |
| Zakres | `authentik/` (Django), `src/` i `packages/` (Rust), `internal/` i `cmd/` (Go), `web/`, `lifecycle/`, `blueprints/`, `schema.yml`, `website/docs/`, `.github/workflows/`. |
| Helm | Chart nie leży w tym repozytorium. Sprawdziłem `goauthentik/helm`, `charts/authentik/Chart.yaml` i `values.yaml` (wersja chartu 2026.11.1). |
| OpenShell | Sklonowałem `ai-openshell/openshell` w tagu `v0.1.13` (`18fae6b`) i przeczytałem dokumentację uwierzytelniania, architekturę i kod flag CLI bramy. |
| Porównanie | Tekst PDF wyciągnięty `pdftotext`. Rozdziały 1–38 przeczytałem w całości. Dodatków A i B nie czytałem wiersz po wierszu, sprawdziłem tylko ich zbiorcze liczby. |
| Czego nie robiłem | Nie uruchamiałem authentik, testów, migracji ani Helma. Nie czytałem kodu AIWatchera ani Eridne, więc rozdział PDF o nich oceniam wyłącznie jako projekt. Wszystko poniżej to analiza statyczna. |

Konwencja: `ścieżka:linia` wskazuje dowód w kodzie. „PDF" oznacza opracowanie w `docs/research/`.

---

# CZĘŚĆ I — DOKUMENTACJA

## 1. Funkcje

### 1.1. Czym jest authentik

Samohostowany dostawca tożsamości (IdP) i broker SSO. Mówi SAML 2.0, OAuth2/OIDC, LDAP, RADIUS, SCIM, a także WS-Federation
i SSF (enterprise). Produkt firmy Authentik Security, Inc.; nazwa zawsze małymi literami (`AGENTS.md`).
Licencja: MIT z wyjątkami. `authentik/enterprise/` ma własną licencję, `website/` to CC BY-SA 4.0, kliencki JavaScript to MIT Expat (`LICENSE`).

Trzy osobne decyzje, które authentik rozdziela (i które trzeba rozdzielać w projektach integracyjnych):

1. **Uwierzytelnienie**: kim jest użytkownik. Realizują je flow, stage, źródła i urządzenia MFA.
2. **Wejście do aplikacji**: czy wolno mu wejść. Decyduje silnik polityk na `Application`.
3. **Operacja w aplikacji**: to już poza authentik. Egzekwuje ją sama aplikacja.

### 1.2. Katalog tożsamości

| Obiekt | Znaczenie | Dowód |
|---|---|---|
| `User` | Typy: `internal`, `external`, `service_account`, `internal_service_account`. Pole `path` porządkuje drzewo. | `authentik/core/models.py:130-142`, `:392` |
| `Group` | Wiele-do-wielu z użytkownikami (`UserGroup`), rodzice przez `GroupParentageNode`, widok zmaterializowany `GroupAncestryNode`. | `:198`, `:283`, `:311` |
| `Role` (`authentik_rbac`) | Przypisywana użytkownikowi lub grupie, nosi uprawnienia. Backend uprawnień obiektowych to `ak-guardian`. | `settings.py:51`, `:141-143` |
| `Source` | Zewnętrzne źródło tożsamości. `UserSourceConnection` i `GroupSourceConnection` wiążą obiekt z jego identyfikatorem w źródle. | `core/models.py:972`, `:1150`, `:1175` |
| `Token` | Intencje: `verification`, `api`, `recovery`, `app_password`. | `:1196-1212` |
| `Actor` / `Agent` | Tożsamość działająca w imieniu rodzica (zob. 1.9). | `:1663`, `enterprise/agents/models.py:31` |
| `ObjectAttribute` | Zdefiniowane schematem atrybuty obiektów (nowość: pola typowane, wymagane, z regexem). | `:1565` |

### 1.3. Flow i stage

`Flow` to definicja procesu, `Stage` pojedynczy krok, `FlowStageBinding` łączy je i ma `order` oraz własne polityki.
Stage może być współdzielony przez wiele flow, więc zmiana stage'a dotyka wszystkich flow, które go używają.

* Przeznaczenie (`FlowDesignation`): `authentication`, `authorization`, `invalidation`, `enrollment`, `unenrollment`, `recovery`, `stage_configuration` (`flows/models.py:71-81`).
* Wymóg wejścia (`FlowAuthenticationRequirement`): `none`, `require_authenticated`, `require_unauthenticated`, `require_superuser`, `require_redirect`, `require_outpost`, `require_token` (`:35-44`).
* Reakcja na błąd: `retry`, `restart`, `restart_with_context` (`InvalidResponseAction`). Reakcja na brak konfiguracji MFA: `skip`, `deny`, `configure` (`NotConfiguredAction`).

**22 aplikacje stage'ów w rdzeniu** (`settings.py:114-135`):

| Grupa | Stage'e |
|---|---|
| Identyfikacja i hasło | `identification`, `password`, `prompt`, `user_write`, `user_login`, `user_logout`, `user_delete`, `invitation`, `email`, `captcha`, `consent`, `redirect`, `deny`, `dummy` |
| Authenticatory | `authenticator_validate` (walidacja), `authenticator_totp`, `authenticator_webauthn`, `authenticator_static`, `authenticator_duo`, `authenticator_email`, `authenticator_sms` |
| Wspólne | `authenticator` (baza urządzeń) |

Enterprise dokłada: `account_lockdown`, `authenticator_endpoint_gdtc`, `mtls`, `password` (blokada po błędnych próbach), `source`.

Domyślne flow zasiewają blueprinty z `blueprints/default/` (authentication, invalidation, user-settings, authorization z milczącą i jawną zgodą, enrollment i authentication źródeł, password-change, `flow-oobe`).

### 1.4. Polityki i dostęp do aplikacji

* `PolicyBindingModel` jest bazą dla `Application`, `Flow`, `FlowStageBinding`, `Source` i innych celów. `PolicyBinding` wskazuje politykę, grupę albo użytkownika, ma `order`, `negate`, `timeout`, `failure_result` i (od 2026.11) `dry_run` (`policies/models.py:70-113`).
* Tryb silnika: `any` (domyślny) lub `all` (`:22-40`).
* Polityki wbudowane: `dummy`, `event_matcher`, `expiry`, `expression` (Python), `geoip`, `password`, `reputation`. Enterprise: `unique_password`.
* Pusty zestaw wiązań przechodzi: `empty_result = True` „dla zgodności wstecznej" (`policies/engine.py`, `_init_defaults`). Aplikacja bez żadnego wiązania jest więc dostępna dla każdego zalogowanego.
* Ocena odbywa się równolegle w procesach potomnych (`multiprocessing.Pipe`), z cache wyniku per (binding, user).
* `Actor` w trybie `MIRROR` jest oceniany jako rodzic (`effective_policy_user`).

### 1.5. Dostawcy (Provider) — authentik jako IdP / bramka

| Provider | Rola | Uwagi |
|---|---|---|
| `oauth2` | OAuth2/OIDC | Granty: authorization_code, implicit, hybrid, refresh_token, client_credentials, password, device_code, token-exchange (RFC 8693). DPoP (`dpop.py`), DCR (`views/dcr.py`). |
| `saml` | SAML 2.0 IdP | Od 2026.11 weryfikacja podpisów żądań wylogowania, gdy provider ma certyfikat. |
| `proxy` | Reverse proxy / forward auth | Tryby: `proxy`, `forward_single`, `forward_domain` (`providers/proxy/models.py:65`). |
| `ldap` | LDAP przez outpost | Go. |
| `radius` | RADIUS przez outpost | Go. |
| `rac` | Zdalny pulpit (SSH/RDP/VNC) | Od 2026.11 „endpointy" to urządzenia (`Device`). |
| `scim` | Outbound provisioning | Zadania workera, pełna synchronizacja cykliczna. |
| enterprise | `google_workspace`, `microsoft_entra`, `ws_federation`, `ssf` | Licencja enterprise. |

### 1.6. Źródła (Source) — authentik jako SP / broker

`ldap`, `oauth` (m.in. Entra ID), `saml`, `kerberos`, `plex`, `telegram`, `scim` (przyjmuje dane) (`settings.py:107-113`). Dopasowanie konta do źródła:
tryby `SourceUserMatchingModes` i `SourceGroupMatchingModes` (`core/models.py:924-955`). Źródło ma własny flow uwierzytelnienia i enrollment.

### 1.7. Outposty

Typy: `proxy`, `ldap`, `radius`, `rac` (`outposts/models.py:111-117`). Sterowanie wdrożeniem przez `DockerServiceConnection` albo
`KubernetesServiceConnection`; kontrolery tworzą deployment, service, secret i ServiceMonitor (`outposts/controllers/`).
Outpost łączy się z rdzeniem po API i websocketem (`outposts/consumer.py`, `internal/outpost/ak/api_event.go`).
Wbudowany outpost proxy działa wewnątrz kontenera `server` (kod w `src/outpost/`).

### 1.8. Zdarzenia, powiadomienia, audyt

`Event` ma ponad 30 akcji: logowania, `model_created/updated/deleted`, `policy_execution`, `configuration_error`, `impersonation_*`, `access_request_*`, `review_*` i inne (`events/models.py:100-159`).
`NotificationRule` (sama jest `PolicyBindingModel`) wybiera zdarzenia, a `NotificationTransport` dostarcza: `local`, `webhook`, `webhook_slack`, `email` (`:379-385`).
Retencja zdarzeń: ustawienie systemowe `event_retention`.

### 1.9. Konta Agent, MCP, żądania dostępu (enterprise)

* `Agent` dziedziczy po `Actor`, a `Actor` po `User` (multi-table inheritance). To konto typu `service_account` z `parent` (właściciel), terminem ważności i `policy_behavior`: `MIRROR`, `COPY` albo `NONE` (`core/models.py:1656-1713`).
* `policy_behavior` ustawia się tylko przy tworzeniu; zmiana zgłasza `ValidationError` (`:1678-1688`).
* Tworzenie samoobsługowe (`enterprise/agents/api.py:100-150`): wymaga uprawnienia `add_agent_self_service` i konta `internal`, agent zawsze `NONE`, wygasa po domyślnym czasie tokenu (1 dzień), a właściciel dostaje uprawnienia do agenta i jego tokena. Tworzenie dla innego użytkownika to akcja administracyjna.
* `ak mcp` (część authentik Agent, nie tego repozytorium) udostępnia 11 narzędzi (`list_applications`, `create_agent`, `request_access`, `grant_status`, `token_exchange`, `http_fetch`, `http_send`, `api_search`, `api_describe`, `api_call`, `api_call_dangerous`). Opis: `website/docs/endpoint-devices/authentik-agent/mcp-server.mdx`.
* Żądanie dostępu wygasa po 1 godzinie, zatwierdzony dostęp trwa 1 godzinę i nie dłużej niż konto agenta. Token aplikacji ma użytkownika w `sub` i agenta w `act` (RFC 8693) (`providers/oauth2/id_token.py`, fragment o `actor`).

### 1.10. Co przyniosło wydanie 2026.11 (z `website/docs/releases/2026/v2026.11/index.mdx`)

Zmiany łamiące:

1. RAC: endpointy zastąpione urządzeniami; usunięte `/rac/endpoints/`.
2. **Base URL jest wymagany**; bez niego authentik nie startuje po konfiguracji początkowej.
3. Bazy GeoIP: DB-IP Lite zamiast MaxMind (z fallbackiem).
4. Mapowania właściwości (źródła, scope'y, SCIM, RAC, Google, Entra) muszą zwracać `dict` albo `None`.
5. SAML source weryfikuje audience; SAML provider wymaga podpisu wylogowania.
6. Hash hasła musi pasować do ustawień importu.
7. `sub` w Platform SSO to ID użytkownika, nie nazwa.
8. Komunikaty flow wracają w odpowiedziach HTTP; `/ws/client/` wymaga uwierzytelnienia.
9. `GET /core/applications/` nie ocenia polityk; od tego jest `GET /core/applications/@accessible/`.
10. **Hasła są przechowywane jako `PasswordDevice`**; `user.set_password()` rzuca błąd.
11. **Multi-tenancy usunięte**; przy dodatkowych schematach migracja zatrzymuje upgrade.
12. Rola `authentik Read-only` dostaje wejście do panelu admina.

Nowości: kryptografia postkwantowa (ML-DSA), macOS 27 Platform SSO, konektor Intune, blokada hasła po próbach, wymagane akcje, `dry_run` wiązań, walidacja blueprintów, ścieżki URL bez `#`, edytowalny diagram flow, narzędzie `akbench`.

---

## 2. Architektura

### 2.1. Procesy i ruch

```
Klient/przeglądarka ──HTTPS──► Ingress / reverse proxy
                                   │ HTTP/1.1+, X-Forwarded-*, Upgrade
                                   ▼
        ┌──────────── kontener server (binarka Rust `authentik server`) ───────────┐
        │  axum :9000 / :9443 (TLS) / :9300 (metryki)                                │
        │   ├─ /-/health/{live,ready}/, statyka, wbudowany outpost proxy (src/outpost)│
        │   └─ reszta ──► gniazdo Unix /tmp/authentik-gunicorn.sock                   │
        │                    └─ gunicorn + UvicornWorker ─► Django ASGI (Channels)    │
        └────────────────────────────────────────────────────────────────────────────┘
        ┌──────────── kontener worker (`authentik worker`) ────────────────────────┐
        │  Rust nadzoruje `python -m lifecycle.worker_process <id> <sock>` (Dramatiq)│
        └────────────────────────────────────────────────────────────────────────────┘
                 │ psycopg / sqlx                       ▲ websocket + API v3
                 ▼                                      │
          PostgreSQL 14–18                    Outposty zewnętrzne (Go: ldap, radius, rac;
          (dane, sesje, cache, kolejka,        Rust: proxy) lub wbudowany proxy
           kanały, blokady)
```

Fakty:

* `ak` (`lifecycle/ak.py`) tylko przekazuje argumenty do binarki `authentik` (podkomendy `allinone`, `server`, `worker`, `proxy`, `healthcheck`, `manage`, …) (`src/main.rs:21-57`).
* Proces Rust inicjuje wbudowanego Pythona (`pyo3::Python::initialize()`, `src/main.rs:112`), potrzebnego m.in. do metryk Pythona (`src/metrics/handlers.rs:47`).
* `server` uruchamia gunicorn na gnieździe Unix (`src/server/mod.rs:122-146`) i sam odpowiada za TLS, hosty, zaufane proxy (`trusted_proxy_middleware`), limit rozmiaru body dla rdzenia i proxy WebSocket (`src/server/core.rs`). Idle timeout gunicorna to `keepalive = 5` s, a klient Rust zamyka połączenia wcześniej (`lifecycle/gunicorn.conf.py`).
* Domyślne porty (`authentik/lib/default.yml`): HTTP `9000`, HTTPS `9443`, LDAP `3389`, LDAPS `6636`, RADIUS `1812`, metryki `9300`. Zaufane sieci proxy: `127/8`, `10/8`, `172.16/12`, `192.168/16`, `fe80::/10`, `::1`.
* Start (`src/boot.rs:257-278`): jeśli proces jest rootem, zmienia właściciela `/data` i `/certs`, **schodzi do użytkownika `authentik`** (dołącza grupę gniazda Dockera, jeśli jest), potem `wait_for_db` i **migracje przy każdym starcie** (`lifecycle/migrate.py`, z blokadą doradczą `ADV_LOCK_UID = 1000`).
* Zdrowie: `/-/health/live/` sprawdza proces i upstream, a `/-/health/ready/` wykonuje `SELECT 1` na bazie i pyta gunicorn oraz workery (`src/server/core.rs:305-400`). Worker ma własny mały serwer HTTP na `/-/health/ready/` i `/-/metrics/` (`lifecycle/worker_process.py`).

### 2.2. Ścieżka logowania (flow) w kodzie

1. Przeglądarka: `/if/flow/<slug>/`, UI Lit (`web/src/flow/FlowExecutor.ts`).
2. API: `/api/v3/flows/executor/<slug>/` → `FlowExecutorView` (`flows/views/executor.py:104`).
3. `dispatch` ładuje lub buduje plan; `FlowPlanner.plan()` sprawdza wymóg uwierzytelnienia i polityki flow, buduje `FlowPlan` z kolejką `FlowStageBinding` (`flows/planner.py:196-318`). Plan siedzi w sesji.
4. `get` zwraca `Challenge` bieżącego stage'a; `post` przekazuje odpowiedź do stage'a. Wynik: `stage_ok` (następny krok), `stage_invalid` (powtórka z błędem), `restart_flow`, `cancel` (`executor.py:342-495`).
5. Po ostatnim kroku `user_login` tworzy sesję i flow przekierowuje do protokołu (np. autoryzacja OIDC).

### 2.3. Komunikacja wewnętrzna

* **Server ↔ Django**: gniazdo Unix, HTTP, WebSocket z mapowaniem nagłówków.
* **Django ↔ outposty**: WebSocket przez Channels. Warstwa kanałów to PostgreSQL (`django_channels_postgres`, LISTEN/NOTIFY), nie Redis (`settings.py` `CHANNEL_LAYERS`).
* **Rdzeń ↔ wbudowany outpost / Rust**: uwierzytelnianie kluczem IPC z `authentik-core-ipc.key` albo samym `SECRET_KEY` (`api/authentication.py:68-170`).
* **API v3**: kolejność uwierzytelnienia tokenu Bearer: `Token(intent=api)` → JWT `AccessToken` ze scope `goauthentik.io/api` → `SECRET_KEY` (outpost wbudowany) → klucz IPC. Dodatkowo `SessionAuthentication` dla UI.

---

## 3. Wzorce projektowe

Nazwy wzorców to interpretacja; kolumna „dowód" wskazuje konstrukcję do prześledzenia.

| Wzorzec | Gdzie | Konsekwencja |
|---|---|---|
| Planner + Executor | `FlowPlanner` / `FlowExecutorView` | Plan jest policzony raz i trzymany w sesji. Zmiana polityk w trakcie flow może nie zadziałać, dopóki marker `ReevaluateMarker` nie każe przeliczyć. |
| Strategia + fabryka | `route_token_request` + `parse_token_request` (`providers/oauth2/token/router.py`) | Nowy grant to nowa klasa. Uwaga: grant `password` jest obsłużony przez `ClientCredentialsTokenRequest`. |
| Specyfikacja reguł | `PolicyBinding`, `PolicyEngine`, `FilterPolicyEngine` | `FilterPolicyEngine` ocenia kolekcję użytkowników. Silnik rozdzielony na wspólną bazę (kompozycja), nie dziedziczenie (`engine.py`, komentarz przy `_PolicyEngineBase`). |
| Model łącznikowy | `FlowStageBinding`, `UserGroup`, `PolicyBinding`, `*PropertyMapping` | Kolejność i parametry należą do relacji, nie do obiektów. |
| Adapter | Źródła i providery mapują protokoły na wspólny `User`/`Group` | Zmienność protokołu zamknięta w module. |
| Dziedziczenie wielotabelowe | `Provider`, `Stage`, `Policy`, `PropertyMapping`, `Actor → User` | Zapytania z `select_subclasses()`; `InheritanceForeignKey`. Łatwo o zapytania N+1, więc kod ładuje podtypy zbiorczo (`_select_policies`). |
| Rejestracja modułów | `INSTALLED_APPS` + `api/v3/urls.py` zbiera `urls` aplikacji | Dodanie funkcji = nowa aplikacja Django plus serializer, trasa, schemat i klient. |
| Sygnały Django | `signals.py` w większości aplikacji | Efekty uboczne trudniejsze do prześledzenia. |
| Durable queue w bazie | `django-dramatiq-postgres` | Zob. 6.4. Gwarancja „co najmniej raz". |
| Cache w bazie | `django-postgres-cache` | Brak Redisa, ale cache dzieli zasób z logowaniem. |
| Cienki interpreter wyrażeń | `lib/expression/evaluator.py` | Polityki i mapowania to kod Python wykonywany w procesie. Zaufanie = uprawnienie do edycji. |
| Deklaratywne zarządzanie | Blueprints (YAML, `!Find`, `!KeyOf`) | Idempotentny import, ale pole może mieć dwóch „właścicieli" (UI i blueprint). |
| Generowany kontrakt | `drf-spectacular` → `schema.yml` → klienci Go/Rust/TS | Nie edytuje się `schema.yml` ani `packages/client-*` ręcznie (`AGENTS.md`). |
| Nadzorca procesów | Rust (`Arbiter`, `Tasks`) zarządza gunicornem i workerami | Spójne wyłączanie (30 s) i health. |

---

## 4. Implementacja

### 4.1. Stos i wersje

| Warstwa | Technologia | Dowód |
|---|---|---|
| Rdzeń | Python `==3.14.*`, Django 5.2.20, DRF 3.18.3, Channels 4.3.2, gunicorn 26.2.0 | `pyproject.toml` |
| Kolejka | Dramatiq + PostgreSQL | `packages/django-dramatiq-postgres` |
| Natywne usługi | Rust, edycja 2024, toolchain 1.100.0; axum 0.8.9, aws-lc-rs (FIPS) | `Cargo.toml`, `rust-toolchain.toml` |
| Outposty | Go (`go 1.27.5` w `go.mod`; `AGENTS.md` mówi o 1.26, czyli dokumentacja jest nieaktualna): LDAP, RADIUS, RAC | `go.mod`, `cmd/` |
| UI | TypeScript, Lit 3, PatternFly 4, Vitest, Playwright, Storybook | `web/package.json` |
| Dokumentacja | Docusaurus 3 | `website/` |
| Narzędzia | `uv`, black, ruff, mypy `--strict`, bandit, pnpm 12.23, golangci-lint, cargo deny | `Makefile`, `AGENTS.md` |
| API | OpenAPI 3.0.3, `drf-spectacular`, serializacja `msgspec` | `settings.py` (`REST_FRAMEWORK`) |

Wielkość (przybliżona, `wc -l`): Python ok. 106 tys. linii (bez testów i migracji), TypeScript w `web/src` ok. 132 tys., Rust (`src/` + `packages/` bez klienta) ok. 17,6 tys., Go (`internal/` + `cmd/`) ok. 8 tys. Plików `models.py`: 81. Migracji: 606.

### 4.2. Układ repozytorium

```
authentik/   Django: core, flows, policies, providers, sources, stages, outposts, events, rbac, blueprints,
             tasks, brands, endpoints, enterprise, api, root (settings, db router, middleware), lib
src/         binarka Rust `authentik` (server, worker, outpost proxy, metrics, boot)
packages/    ak-axum, ak-common (Rust), django-*-postgres, ak-guardian, client-{go,rust,ts}, theme…
internal/    Go: outpost (ak, flow, ldap, radius, rac), config, crypto
cmd/         Go: ldap, radius, rac
web/         UI admin / user / flow / rac (TypeScript, Lit)
blueprints/  default, system, example, testing
lifecycle/   ak, gunicorn.conf.py, migrate.py, worker_process.py, container/*, aws/*, system_migrations/*
website/     dokumentacja
schema.yml   OpenAPI 3.0.3 (wersja 2026.11.1)
```

### 4.3. API v3

`schema.yml` zawiera **624 ścieżki i 1212 operacji** (GET 566, POST 195, DELETE 166, PUT 142, PATCH 143), policzone przeze mnie. Największe grupy po pierwszym segmencie ścieżki:
`stages` 210, `sources` 173, `providers` 131, `propertymappings` 111, `authenticators` 85, `endpoints` 80, `core` 79, `policies` 76.
Domyślne: paginacja własna, filtry `QLSearch` (DjangoQL), `ObjectFilter` (uprawnienia obiektowe), uprawnienia `ObjectPermissions`, throttling `anon = 1000/second` (lokalny cache, więc limit rośnie z liczbą podów i procesów) (`settings.py`, `REST_FRAMEWORK`, `CACHES.throttle`).

### 4.4. Wyrażenia Python

Polityki wyrażeń, mapowania właściwości i niektóre stage'e wykonują kod Python (`BaseEvaluator`, `exec`). Dla `PolicyBinding` z `dry_run` polityka wykonuje się w całości, więc skutki uboczne wyrażeń też.

### 4.5. Jakość i CI

`.github/workflows/`: `ci-main.yml` (lint, testy), `ci-outpost.yml`, `ci-web.yml`, `ci-docs.yml`, `ci-migrations-cross-branch.yml`, `qa-codeql.yml`, `qa-semgrep.yml`, `qa-dependency-review.yml`, kompilacja i retencja obrazów, publikacja wydań, ekstrakcja tłumaczeń.
Lokalnie: `make lint` (bandit, mypy strict, golangci-lint, cargo deny/machete), `make test` (Django), `make go-test`, `make rust-test`, `make web-test`, `make gen` (schemat + klienci).

---

## 5. Usługi zewnętrzne

| Usługa | Rola | Obowiązkowa | Konfiguracja |
|---|---|---|---|
| **PostgreSQL 14–18** | Wszystko: dane, sesje, cache, kolejka, kanały, blokady | **tak** | `AUTHENTIK_POSTGRESQL__*` (`website/docs/install-config/configuration/configuration.mdx:74`) |
| SMTP | Stage e-mail, powiadomienia | nie (ale praktycznie tak) | `AUTHENTIK_EMAIL__HOST/PORT/USERNAME/PASSWORD/USE_TLS/USE_SSL/FROM` |
| S3 / wolumen `/data` | Media, raporty | wolumen albo S3 | `AUTHENTIK_STORAGE__BACKEND=file|s3` |
| Docker socket / Kubernetes API | Zarządzanie outpostami | tylko przy zarządzanych outpostach | `DockerServiceConnection`, `KubernetesServiceConnection` |
| IdP/katalogi: LDAP, AD, Kerberos, OAuth, SAML, Plex, Telegram | Źródła | nie | obiekty `Source` |
| Odbiorcy SCIM, Google Workspace, Entra | Provisioning | nie | providery |
| Sentry / OTLP | Raportowanie błędów i ślady | nie | `error_reporting.*` (domyślnie wyłączone; domyślny DSN w `default.yml` wskazuje serwer producenta) |
| GeoIP (DB-IP Lite w obrazie) | Kontekst zdarzeń | nie | `events.context_processors.*` |
| Duo, SMS, WebAuthn MDS (workflow `gen-update-webauthn-mds`) | MFA | nie | stage'e |
| Bitnami PostgreSQL (podchart) | Tylko demo w Helmie | nie | `postgresql.enabled` |

**Redis nie jest używany.** Cache, sesje, kolejka i warstwa kanałów są w PostgreSQL.

---

## 6. Model danych i baza

### 6.1. Aplikacje i tabele

Aplikacje z modelami: `admin`, `blueprints`, `brands`, `core`, `crypto`, `endpoints` (+ `connectors/agent`), `events`, `flows`, `outposts`, `policies/*`, `providers/*`, `rbac`, `recovery`, `sources/*`, `stages/*`, `tasks` (+ `schedules`), `tenants` (pusty szkielet migracji, `# TODO: remove in 2027`, `settings.py:137`), `enterprise/*`.
Migracji na aplikację (największe): `stages` 161, `providers` 108, `sources` 62, `core` 56, `policies` 51, `enterprise` 45, `events` 22, `flows` 20.

Kluczowe relacje:

* `Flow` ⟷ `Stage` przez `FlowStageBinding(order)`; oba mają `PolicyBinding` na swoim `PolicyBindingModel`.
* `Application` 1:1 `Provider` (główny) oraz M2M `backchannel_providers` (SSO + provisioning).
* `Provider` ⟷ `PropertyMapping` przez `ProviderPropertyMapping`; `Source` tak samo (osobno dla użytkowników i grup).
* `User` 1:1 `PasswordDevice` (nowość 2026.11), `AuthenticatedSession` → `Session`.
* `Outpost` ⟷ `Provider` przez `OutpostProvider`.
* `Brand` wskazuje flow: authentication, invalidation, recovery, unenrollment, user_settings, device_code, lockdown, request, user_switch (`brands/models.py:40`).
* `SystemSettings` (admin) trzyma m.in. `base_url`, `event_retention`, `default_token_duration`, flagi, paginację.

Różne identyfikatory: `uuid`, `pk` liczbowe, `slug`. Nie zakładaj, że każde `id` to UUID (to samo mówi PDF).

### 6.2. Do czego authentik używa PostgreSQL

| Funkcja | Mechanizm |
|---|---|
| Sesje | `SESSION_ENGINE = authentik.core.sessions` (model `Session`; dane serializowane `pickle`, `core/sessions.py` ma `# nosec`) |
| Cache | `django_postgres_cache.DatabaseCache`, tabela `CacheEntry(cache_key, value, expires)` |
| Kolejka zadań | `django_dramatiq_postgres`: `TaskBase` (`message_id`, `queue_name`, `actor_name`, `message`, `state`, `retries`, `eta`), trigger `pgtrigger` robi `pg_notify` przy wstawieniu stanu `queued` |
| Warstwa kanałów | `django_channels_postgres`: tabele `Message`, `GroupChannel`, kanał `channels_messages` |
| Harmonogram | `Schedule` + `Scheduler` w workerze (interwał domyślnie 60 s) |
| Blokady | `django-pglock`, `pg_try_advisory_lock` (konsument, migracje) |
| Widok zmaterializowany | `GroupAncestryNode` (`psqlextra`) |
| Identyfikator instalacji | tabela `authentik_install_id`; z niej liczony `User.uid` |

Stany zadania: `waiting_for_dependencies`, `queued`, `consumed`, `preprocess`, `running`, `postprocess`, `rejected`, `done`.
Domyślne parametry workera (`default.yml`): 1 proces × 2 wątki, `task_max_retries: 5`, limit czasu zadania 10 min, wygaśnięcie zadania 30 dni, interwał schedulera 60 s.

### 6.3. Routing połączeń

`FailoverRouter` (`authentik/root/db/router.py`):

* zapis i migracje → alias `default`;
* odczyt → `default`, gdy brak replik **albo** trwa transakcja (`in_atomic_block`), albo instancja pochodzi z konkretnej bazy; inaczej losowa replika;
* alias `direct` (gdy skonfigurowany `postgresql.direct.*`) jest wykluczony z replik i migracji i służy do LISTEN/NOTIFY oraz blokad doradczych za poolerem transakcyjnym.

Za PgBouncerem w trybie transakcyjnym potrzebne są: `CONN_MAX_AGE=0`, `DISABLE_SERVER_SIDE_CURSORS=true` i osobny `DIRECT` na primary. Lista i znaczenie kluczy zgadzają się z PDF.

### 6.4. Gwarancje kolejki

Zadanie jest wierszem; `NOTIFY` tylko przyspiesza wykrycie, a konsument okresowo skanuje tabelę (timeout nasłuchu 30 s). Konsument bierze blokadę doradczą na zadanie (`pg_try_advisory_lock`), co ogranicza równoległe wykonanie. Dostarczenie jest „co najmniej raz": po awarii zadanie może wykonać się ponownie, więc zewnętrzne skutki (SMTP, SCIM) trzeba traktować jako idempotentne.

### 6.5. Pliki

Domyślnie `./data` (w kontenerze `/data`), alternatywnie S3 (`storage.backend`). Adresy plików są podpisywane kluczem pochodnym od `SECRET_KEY` i użyciem (`admin/files/backends/file.py:94`), ważne 15 min.

### 6.6. Tożsamość `sub` i klucze

* Domyślny `sub_mode` providera OIDC to `hashed_user_id`: `sha256(f"{user.id}-{install_id}")`, gdzie `install_id` pochodzi z tabeli w bazie (`core/models.py:619-622`, `root/install_id.py`).
  Konsekwencje: przywrócenie dumpu do nowej bazy zachowuje `sub` (tabela jest w dumpie), ale świeża instalacja z ręcznie odtworzonymi użytkownikami da inne `sub`.
* `SECRET_KEY` służy do podpisywania ciasteczek i URL-i plików, a także jako token wbudowanego outpostu (`api/authentication.py`). Helm oznacza go „don't change this after the first install".
* Domyślne hashery haseł: nowe hasła PBKDF2, pozostałe (Argon2, bcrypt, scrypt, PBKDF2-SHA1) tylko do weryfikacji istniejących (`settings.py:381-392`).

---

## 7. Deploy

### 7.1. Obraz

`lifecycle/container/Dockerfile`: wieloetapowy (node → rust-toolchain → python-base → rust-builder → python-deps → runtime-assemble), bazy `fips-debian` i `fips-python 3.14.11`, wariant `distroless`, `USER 1000`, `ENTRYPOINT dumb-init -- ak`, `HEALTHCHECK ak healthcheck` co 30 s (start-period 120 s). Osobne obrazy outpostów: `ldap`, `radius`, `rac` (Go, `EXPOSE 3389 6636 9300` itd.) i `proxy` (Rust, `EXPOSE 9000 9300 9443`).

### 7.2. Docker Compose (`lifecycle/container/compose.yml`)

* Usługi: `postgresql` (`postgres:16-alpine`, wolumen `database`, healthcheck `pg_isready`), `server` (porty 9000/9443, `./data`, `./custom-templates`), `worker` (**`user: root`**, montuje `/var/run/docker.sock`, `./data`, `./certs`, `./custom-templates`).
* Wymagane zmienne: `PG_PASS`, `AUTHENTIK_SECRET_KEY`; obraz `ghcr.io/goauthentik/server:2026.11.1`; `shm_size: 512mb`.
* Minimum z dokumentacji: 2 rdzenie CPU, 2 GB RAM. Redisa nie ma.
* Brak jawnych limitów zasobów, sieci wewnętrznej i `read_only`; to konfiguracja startowa, nie produkcyjna.

### 7.3. Kubernetes / Helm

* Chart `authentik/authentik` 2026.11.1 z repozytorium `goauthentik/helm`, zależności: Bitnami `postgresql` 18.8.17 (OCI, `postgresql.enabled`) i `authentik-remote-cluster` 2.1.0 (konto serwisowe do zarządzania outpostami).
* Domyślnie 1 replika server i 1 worker, HPA wyłączone, ingress wyłączony; jest też `route.main` (Gateway API `HTTPRoute`, bez tworzenia `Gateway`).
* Sondy serwera: liveness i startup na `/-/health/live/`, readiness na `/-/health/ready/` (`values.yaml:420-465`). Sondy workera to `exec`.
* `authentik.existingSecret.secretName`: wartości `authentik.*` z chartu są wtedy ignorowane; sekret musi zawierać pełne klucze `AUTHENTIK_*`.
* Chart **nie montuje** trwałego storage; trzeba `global.volumes` albo S3. Wbudowany PostgreSQL jest tylko do demo; produkcyjnie CloudNativePG lub inny operator (`website/docs/install-config/install/kubernetes.mdx`, `cloudnative-pg.mdx`).
* Metryki: Service i `ServiceMonitor` w chart (domyślnie wyłączone), port `9300`.

### 7.4. AWS

`lifecycle/aws/` zawiera CloudFormation (`template.yaml`) i CDK: RDS PostgreSQL (domyślnie wersja 17, `m5.large`), ECS (task definition, service), role IAM, grupy logów. PDF tego nie opisuje.

### 7.5. Operacje

| Temat | Fakty |
|---|---|
| Skalowanie | Server i worker są bezstanowe; pliki trzeba współdzielić albo użyć S3 (`high-availability.mdx`). Dostępny jest tryb active-passive. |
| Monitoring | `/-/health/live|ready/`, metryki Prometheus na `9300` **bez uwierzytelnienia**, `ak healthcheck`. |
| Logi | `structlog`; zdarzenia audytowe w tabeli `Event`. |
| Kopia | `pg_dump`/PITR bazy plus `/data` (lub S3), blueprinty, szablony, **`AUTHENTIK_SECRET_KEY`**. |
| Aktualizacja | Seria po serii, ostatni patch bieżącej serii przed skokiem. Migracje lecą automatycznie przy starcie. Outposty aktualizuje się razem z serwerem. W 2026.11 dodatkowe schematy tenantów blokują migrację (`lifecycle/migrate.py:124-160`). |
| Awaria admina | Link odzyskiwania z konsoli (`recovery`). |

---

## 8. OpenShell

### 8.1. Co to jest i czy jest w authentik

NVIDIA/CNCF OpenShell to osobny runtime dla autonomicznych agentów AI: brama (gateway) jako płaszczyzna sterowania, supervisor po zaufanej stronie granicy, sandbox z agentem, polityki (pliki, procesy, sieć), dostawcy poświadczeń i prover polityk. Repozytorium przeniesiono do `ai-openshell/openshell` (Apache-2.0); najnowsze wydanie na dzień przeglądu to `v0.1.13` (16 grudnia 2026).
**W drzewie authentik nie ma ani jednego trafienia na „openshell"** (`grep -rIil openshell` pusty). Powiązanie to wyłącznie integracja przez standardowy OIDC.

### 8.2. Co daje authentik, a co OpenShell

| Warstwa | Odpowiada | Czego NIE daje |
|---|---|---|
| authentik | Kto się loguje, MFA, grupy, token JWT z rolami | Izolacji procesu, sieci i systemu plików |
| Brama OpenShell | Weryfikuje JWT, role, członkostwo w workspace | Zarządzania kontami |
| Supervisor + sandbox | Polityki, credential injection, fail-closed | Uwierzytelniania człowieka |

### 8.3. Konfiguracja, którą zweryfikowałem po obu stronach

Po stronie OpenShell v0.1.13 (`docs/how-it-works/gateways/authentication.mdx`, `crates/openshell-server/src/cli.rs:249-332`):

| Klucz (`gatewayConfig."openshell.gateway.oidc"`) | Domyślnie |
|---|---|
| `issuer` | brak; brama pobiera `/.well-known/openid-configuration` |
| `audience` | `openshell-cli` |
| `roles_claim` | `realm_access.roles` |
| `admin_role` / `user_role` | `openshell-admin` / `openshell-user` |
| `scopes_claim` | puste = brak egzekwowania scope'ów |
| `jwks_ttl` | 3600 s; odświeżenie przy nieznanym `kid` (nie częściej niż 1/s) |

Wymagania bramy: HTTPS dla discovery i JWKS, **brak przekierowań**, algorytm wyprowadzany z JWK (RSA → RS256…PS512, EC P-256/P-384, Ed25519), w JWK bez `alg` RSA domyślnie RS256, tokeny muszą mieć `iss`, `aud`, `exp`, `sub`.

Po stronie authentik:

* Issuer w trybie `per_provider` to adres zależny od sluga aplikacji (`/application/o/<slug>/`) (`oauth2/models.py:121-127`).
* `aud` w tokenie to `client_id` providera (`id_token.py:95`). Dlatego `audience` w OpenShell musi być równe Client ID.
* Bez klucza podpisu provider podpisuje HS256 sekretem klienta (`models.py:438-448`), czego brama nie zweryfikuje. Trzeba przypisać certyfikat RSA.
* Access token to ten sam obiekt co ID token plus `azp`, `uid`, `scope` (`id_token.py:174-181`). Claim `roles` z mapowania scope'a trafia tam **tylko wtedy, gdy `include_claims_in_id_token` jest włączone** (domyślnie jest, `models.py:322`). Wyłączenie tej opcji usuwa role z tokenu, a brama wtedy odmawia.
* Po 2026.11 mapowanie scope'a musi zwracać `dict` albo `None`.

### 8.4. Sprawdzone pułapki

1. **Tryb auth-only.** Jeśli `admin_role` i `user_role` ustawi się na puste ciągi, każdy uwierzytelniony użytkownik jest Platform Adminem (`docs/kubernetes/access-control.mdx:82-90`). Nie robić tego w systemie zespołowym.
2. **Klucz ML-DSA.** authentik 2026.11 pozwala podpisywać tokeny certyfikatem ML-DSA, ale tabela algorytmów bramy go nie zawiera. Dla providera OpenShell użyć RSA.
3. **`sub` jest kluczem członkostwa.** Workspace'y OpenShell wiążą użytkownika z `subject` (zob. `openshell whoami`). Domyślny `sub` authentik zależy od `install_id` bazy (6.6); zmiana `sub_mode` lub nowa baza odłączy użytkowników od workspace'ów.
4. **Callback CLI.** CLI nasłuchuje na pętli zwrotnej (`http://127.0.0.1:<port>/callback`); stały port ustawia `OPENSHELL_CALLBACK_PORT`. Redirect URI w authentik porównuje się ściśle (`RedirectURIMatchingMode.STRICT`).
5. **Środowisko bez przeglądarki.** `OPENSHELL_NO_BROWSER=1` przełącza CLI na Device Authorization Grant (RFC 8628). authentik ma ten grant (`device_code.py`) i flow `flow_device_code` w `Brand`, ale limit `throttle.providers.oauth2.device: 20/hour` obowiązuje domyślnie. PDF tego nie opisuje.
6. **SDK i automatyzacja.** SDK OpenShell używają `client_credentials`. authentik obsługuje ten grant, ale `sub` w takim tokenie to konto serwisowe, które musi dostać rolę i członkostwo w workspace. Wymaga testu, nie sprawdzałem tego w działaniu.
7. **Brak tokenu IAM w sandboxie.** Nie przekazywać tokenu API authentik do środowiska agenta; supervisor OpenShell i tak podstawia poświadczenia dopiero na granicy.

### 8.5. Przykład (przeniesiony z PDF i zweryfikowany z kodem)

```yaml
# Helm bramy OpenShell
gatewayConfig:
  openshell.gateway.oidc:
    issuer: https://id.example.org/application/o/openshell/
    audience: openshell-cli          # = Client ID w authentik
    roles_claim: roles
    admin_role: openshell-admin
    user_role: openshell-user
```

Mapowanie scope'a w authentik (po stronie providera, nie edytować mapowania systemowego):

```python
names = {g.name for g in request.user.groups.all()}
return {"roles": sorted(names & {"openshell-user", "openshell-admin"})}
```

Test odbioru: dekoduj **access token** (nie ID token ani UserInfo), potwierdź `iss`, `aud`, `exp`, `roles`, algorytm RS256, a potem `openshell whoami`.

---

## 9. Obserwacje bezpieczeństwa (z kodu, bez testów penetracyjnych)

| # | Obserwacja | Dowód |
|---|---|---|
| 1 | Metryki Prometheus na `9300` bez uwierzytelniania | `default.yml`, `src/metrics` |
| 2 | Worker w Compose działa jako root z gniazdem Dockera, co jest równoważne rootowi na hoście | `compose.yml` |
| 3 | Sesje serializowane `pickle`. Bezpieczeństwo opiera się na integralności tabeli sesji | `core/sessions.py` |
| 4 | Wyrażenia Python w politykach i mapowaniach wykonują się w procesie. Prawo edycji = wykonanie kodu | `lib/expression/evaluator.py` |
| 5 | `SECRET_KEY` służy też jako token wbudowanego outpostu | `api/authentication.py:154` |
| 6 | Domyślny DSN Sentry w `default.yml`, wysyłka wyłączona (`enabled: false`) | `default.yml` |
| 7 | Domyślny `empty_result = True`: brak wiązań = dostęp | `policies/engine.py` |
| 8 | Limit throttlingu jest lokalny dla procesu | `settings.py` (`CACHES.throttle`) |
| 9 | `dry_run` wykonuje polityki naprawdę, więc skutki uboczne zachodzą | notatki wydania |

---

# CZĘŚĆ II — PORÓWNANIE Z `docs/research/authentik_2026.11.1_dokumentacja_PL.pdf`

## 10. Ocena ogólna

PDF jest dokładny. Wszystkie twierdzenia, które mogłem sprawdzić w kodzie, okazały się zgodne. Nie znalazłem błędu faktycznego.
Różnice dotyczą głównie głębokości i zakresu, nie poprawności. PDF jest przy tym lepszym artefaktem do czytania i nawigacji (linki do kodu, testy odbioru, dodatki).

## 11. Co potwierdziłem

| Twierdzenie PDF | Wynik |
|---|---|
| Commit `c306447f`, tag 2026.11.1 | Zgodne |
| 81 plików `models.py` | **Zgodne** (policzyłem 81) |
| 624 ścieżki, 1212 operacji w `schema.yml` | **Zgodne co do sztuki** (policzyłem 624 / 1212) |
| Django 5.2.20, DRF 3.18.3 | Zgodne (`pyproject.toml`) |
| PostgreSQL 14–18, UTF8; Compose na 16-alpine; brak Redisa | Zgodne |
| Minimum 2 rdzenie / 2 GB RAM | Zgodne |
| Porty 9000/9443/9300, sock Unix do gunicorna | Zgodne |
| `/-/health/live|ready/`, ready sprawdza bazę | Zgodne (`core.rs`) |
| `empty_result = true` w silniku polityk | Zgodne |
| `FailoverRouter`, alias `direct`, transakcja zostaje na primary | Zgodne (`router.py`) |
| Worker: Rust nadzoruje `lifecycle.worker_process`; Dramatiq; NOTIFY + skan | Zgodne |
| `PasswordDevice`, `set_password` rzuca błąd | Zgodne (notatki wydania, `stages/password/models.py:125`) |
| Usunięta wielodzierżawność; dodatkowe schematy blokują upgrade | Zgodne (`lifecycle/migrate.py:124-160`) |
| `@accessible` vs lista administracyjna | Zgodne (`core/api/applications.py:299-308`) |
| `Agent → Actor → User`; MIRROR/COPY/NONE; zmiana trybu zablokowana; self-service = NONE + wygaśnięcie | Zgodne |
| 11 narzędzi `ak mcp`, żądanie 1 h, `act` w tokenie | Zgodne (`mcp-server.mdx`) |
| W drzewie authentik nie ma ścieżki „OpenShell" | Zgodne (grep pusty) |
| Konfiguracja Helm OIDC bramy (klucze `issuer`, `audience`, `roles_claim`, `admin_role`, `user_role`) | Zgodne z v0.1.13 |
| Auth-only daje Platform Admin | Zgodne |
| Worker w Compose jako root z `docker.sock` | Zgodne |
| Chart 2026.11.1, `existingSecret` ignoruje `authentik.*`, brak storage w chartcie | Zgodne |

## 12. Co dodaje moja wersja

| Temat | Szczegół |
|---|---|
| Nadzorca Rust i Python w jednym procesie | `pyo3::Python::initialize()` w procesie Rust; PDF mówi o Rust jako routerze i nadzorcy, nie o osadzonym interpreterze. |
| Start kontenera | Root → chown `/data`,`/certs` → zejście do `authentik` → `wait_for_db` → **migracje przy każdym starcie** z blokadą doradczą (`boot.rs`, `migrate.py`). PDF wspomina o migracjach tylko przy aktualizacji. |
| Wdrożenie AWS | CloudFormation/CDK (RDS 17, ECS). PDF go nie obejmuje. |
| Wielkość i skład kodu | Szacunkowe LOC dla Pythona, TS, Rust, Go; 606 migracji. |
| Rozkład API po grupach | `stages` 210, `sources` 173 itd. i podział metod HTTP. |
| Mechanizm uwierzytelniania API | Kolejność: token API → JWT ze scope → `SECRET_KEY` → IPC. |
| Dokładny rozkład zadań PG | Tabele `CacheEntry`, `Message`, `GroupChannel`, `authentik_install_id`, trigger NOTIFY. |
| `sub` zależny od `install_id` | Ważne przy odtwarzaniu bazy i przy OpenShell (zob. 6.6, 8.4). |
| Dziedzictwo `tenants` | App `authentik.tenants` nadal w `INSTALLED_APPS` z TODO „remove in 2027". |
| OpenShell: nowsze wydanie | PDF opiera się na v0.1.12, a v0.1.13 wyszło 16 grudnia 2026 (repo przeniesione do `ai-openshell/openshell`). Klucze OIDC sprawdziłem na v0.1.13; różnic 0.1.12→0.1.13 nie porównywałem. |
| OpenShell: szczegóły | Device Authorization Grant (`OPENSHELL_NO_BROWSER`), domyślny `roles_claim = realm_access.roles`, walidacja algorytmu z JWK, brak ML-DSA, `sub` jako klucz workspace'u. |
| `include_claims_in_id_token` | Wprost: bez tej opcji claim `roles` nie trafia do access tokenu (`id_token.py:126`, `:174`). PDF wspomina opcję tylko przy ID tokenie. |
| Dokumentacja repo nieaktualna | `AGENTS.md`: Go 1.26, a `go.mod`: 1.27.5. |

## 13. Gdzie PDF jest lepszy

* **Dodatek A** (1118 pól w 220 klasach) i **Dodatek B** (pełny indeks 624 ścieżek). Moja wersja podaje tylko zbiorcze liczby i odsyła do `schema.yml`. Liczby z dodatku A nie sprawdzałem.
* **Nawigacja**: klikalne linki do kodu na stabilnym tagu, spis treści, jedna idea na stronę.
* **Testy odbioru i checklisty**: kryteria dopuszczenia do ruchu, tabela „objaw → pierwsza kontrola", test utrzymaniowy kolejki, zapytania diagnostyczne PostgreSQL.
* **Gotowe przykłady**: klient API w Pythonie, blueprint grupy, fragmenty `.env`, Helm `values.yaml`, `pg_dump`.
* **Projekt AIWatcher/Eridne**: podział odpowiedzialności i przebieg benchmarku tokenizera. Nie oceniałem go względem kodu tych projektów.

## 14. Różnice o charakterze interpretacyjnym

| Punkt | PDF | Moja wersja |
|---|---|---|
| Rola Rusta | „router i nadzorca" | Dodatkowo: TLS, zaufane proxy, statyka, WebSocket proxy, wbudowany outpost proxy, osadzony Python |
| Wygaśnięcie `SECRET_KEY` | „zmiana unieważnia sesje" | Prawda, ale też wpływa na podpisy URL-i plików i token wbudowanego outpostu; Helm ostrzega „nie zmieniaj po instalacji". `sub` zależy od `install_id`, nie od klucza |
| Liczba wątków workera | `replicas × PROCESSES × THREADS` | Zgodne; domyślnie 1×2 w `default.yml` (wartość 2 w `settings.py` to tylko fallback) |
| Readiness | „potwierdza połączenie PostgreSQL" | Dodatkowo sprawdza gunicorn i (w `allinone`) workery |
| Ocena Helma | Opisany wariant z zewnętrzną bazą | Dodatkowo podchart Bitnami 18.8.17, `authentik-remote-cluster`, HTTPRoute, brak limitów domyślnych |

## 15. Czego nie zweryfikowałem

* Liczb z Dodatku A (1118 deklaracji pól, 220 klas) i treści pojedynczych wierszy dodatków.
* Twierdzeń o partiach SCIM po 100 obiektach i godzinnej pełnej synchronizacji (wynikają z dokumentacji wydania, nie czytałem kodu SCIM).
* Zachowania w działaniu: logowania, migracji, `helm template`, integracji z OpenShell na żywej bramie.
* Zgodności OpenShell 0.1.12 → 0.1.13 poza sprawdzonymi kluczami OIDC.
* Kodu AIWatchera i Eridne.

## 16. Rekomendacje

1. Traktować PDF jako dokument główny do czytania i audytu, a ten plik jako uzupełnienie architektoniczne i kontrolę krzyżową.
2. Przed integracją z OpenShell przypiąć providerowi certyfikat RSA, ustawić `audience = Client ID`, zostawić `include_claims_in_id_token` włączone i zapisać `subject` z `openshell whoami` jako klucz workspace'u.
3. Przy planowaniu kopii zapasowych dodać `AUTHENTIK_SECRET_KEY` oraz całą bazę (z `authentik_install_id`).
4. W produkcyjnym Compose usunąć montowanie `docker.sock`, jeśli outposty są zarządzane ręcznie, i ograniczyć publikację portów `9000/9443/9300`.
5. Zaktualizować w PDF numer wydania OpenShell przy następnej rewizji (v0.1.13 lub nowsze).
