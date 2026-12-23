# Rekonesans: sekcja AI w Settings (reguły, routery, gateway) — wzorzec Warp

Data: 2026-12-20. Notatka robocza po polsku (`docs/research/` może zostać po polsku).
Spec i ADR są po angielsku: [INK-42](../specs/INK-42-ai-settings-rules-routers-and-sandbox-gateways.md),
[ADR 0028](../adr/0028-ai-rules-routers-and-gateway-bindings.md).

## 1. Co jest dziś w AgentInk

- `ProviderConfig` (`internal/steward/domain/provider.go`): provider CLI (claude, agy, pi, codex,
  generic) albo HTTP zgodny z OpenAI (OpenRouter, Cloudflare, Gemini, LM Studio). Jeden
  `active_provider` dla całego Stewarda.
- `StewardConfigPublic` (`internal/platform/api/steward.go`): `permission_mode` (`ask` | `autonomous`),
  `max_iterations`, `temperature`, `system_prompt`, `profile_workflows`.
- Nie ma reguł (poza jednym `system_prompt`), nie ma routingu per zadanie, nie ma fallbacku.
- OpenShell jest używany tylko przez Scout (`internal/scout/manage/sandbox*.go`, ADR 0015):
  komendy `openshell sandbox create/connect`, polityka Landlock. Brak konfiguracji, którędy
  sandbox ma wołać modele.

## 2. Co robi Warp (dokumentacja publiczna, odczytana 2026-12-20)

Źródło: https://docs.warp.dev/agent-platform/capabilities/agent-profiles-permissions

- **Profile agenta** (Settings → Agents → Profiles): nazwa, model bazowy (używany też do
  planowania; można wskazać osobny model planowania), uprawnienia. Wiele profili, jeden domyślny,
  nowy profil kopiuje domyślny.
- **Uprawnienia** (osobno dla każdego typu): Apply code diffs, Read files, Create plans, Execute
  commands, Interact with running commands, Ask clarifying questions. Poziomy: *Agent decides*,
  *Always ask*, *Always allow*, *Never*. Wszystko na *Always allow* = pełna autonomia.
- **Command allowlist / denylist**: wyrażenia regularne. Denylist zawsze pyta i wygrywa z allowlistą
  oraz z *Always allow*. Domyślny denylist: `wget`, `curl`, `rm`, `eval`.
- **MCP**: allowlist (bez pytania), denylist (zawsze pyta).
- **Run until completion**: auto-zatwierdzanie na czas jednego zadania, z opcją, czy omija denylist.
- **Rules** (reguły globalne i projektowe): według wyszukiwarki to wielokrotnego użytku reguły
  („Global” i „Project”), a plik projektu powstaje przez `/init` (AGENTS.md). **Strony Rules nie
  udało się pobrać (404)**, więc szczegółów (limity, pola UI, pierwszeństwo) nie znam i nie
  przyjmuję ich za fakt. Projekt reguł w INK-42 jest własny.

## 3. Co mówi OpenShell o gatewayu i inferencji

Źródło: https://docs.nvidia.com/openshell/latest/sandboxes/inference-routing.md (i `/dev/`).

- Kod w sandboksie woła `https://inference.local`; „privacy router” kieruje to do backendu
  skonfigurowanego dla **gatewaya**. Jeden provider i jeden model na gateway, wspólne dla wszystkich
  sandboksów tego gatewaya.
- Konfiguracja: `openshell inference update --provider … --model … --timeout …`, podgląd
  `openshell inference get`. Domyślny timeout 60 s.
- Backend na hoście: używać `host.openshell.internal` albo adresu LAN, **nie** `127.0.0.1`.
  Zdalny gateway nie dosięgnie lokalnego Ollama/vLLM bez tunelu.
- Gałąź `dev` opisuje profile providerów i `openshell sandbox provider attach`.
- **Ryzyko wersji:** dokumentacja „latest” (v0.1.9) i `dev` różnią się; lokalnie stoi OpenShell
  0.1.4, wersje prerelease są zakazane. Przed implementacją trzeba sprawdzić `openshell inference
  --help` na zainstalowanej wersji (zadanie spike w specu).

## 4. Wnioski dla projektu

1. Reguły (ważniejsze według zlecenia): osobny byt, nie pole `system_prompt`. Zakres globalny i
   projektowy, włączane/wyłączane, w kolejności, wstrzykiwane do Stewarda i do promptu misji.
2. Router: uporządkowana lista tras „rodzaj zadania → provider+model” z łańcuchem fallbacku.
3. Gateway: byt „gateway” (dowolny endpoint zgodny z OpenAI, w tym OpenShell), który mogą wybrać i
   Steward, i sandbox.
4. Profil uprawnień w stylu Warp rozszerza `permission_mode`; to osobna, mniejsza warstwa.
5. Handwriting is data: tekst rozpoznany z pisma nigdy nie staje się regułą ani trasą.
