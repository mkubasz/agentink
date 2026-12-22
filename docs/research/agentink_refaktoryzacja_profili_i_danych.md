# AgentInk — wspólny profil użytkownika i osobna usługa serwerowa

**Status:** propozycja do dyskusji, 20.12.2026. Dokument nie zmienia działania aplikacji ani instalatorów.

[Plan wdrożenia po angielsku](../plans/personal-profiles-and-server-storage.md)

**Rekomendacja:** instalacja może być wspólna dla całego komputera, ale dane domyślnie należą do użytkownika systemu. Desktop, Web i CLI tego samego użytkownika powinny korzystać z jednego profilu i jednego procesu `inkd`. Usługa systemowa pozostaje osobnym, świadomie wybieranym wariantem serwerowym.

## 1. Dlaczego warto zmienić obecny model

Dzisiaj zmiana interfejsu może wyglądać jak utrata projektów, ponieważ aplikacja otwiera inny katalog. Poniżej domyślne ścieżki Linuksa bez nadpisań XDG. [Aktualna mapa instalacji](../../deploy/README.md#data-directories-and-backups) opisuje także gniazda i kopie zapasowe.

| Sposób uruchomienia | Obecny katalog danych |
|---|---|
| Bezpośredni `inkd` | `~/.local/share/agentink/` |
| Desktop Tauri | `~/.local/share/com.aispiritlabs.agentink/hub/data/` |
| Desktop Wails | `~/.local/share/com.aispiritlabs.agentink.wails/hub/data/` |
| Desktop GPUI | `~/.local/share/com.aispiritlabs.agentink.gpui/hub/data/` |
| Web jako usługa użytkownika | `~/.local/state/agentink-web/` |
| Web jako usługa systemowa z DEB | `/var/lib/agentink-web/` |
| Ręczna instalacja usługi systemowej | `/var/lib/agentink/` |

### Co robi dziś pakiet Web DEB

Skrypt [postinst](../../installer/postinst) przy konfiguracji pakietu zleca uruchomienie usługi, a przy aktualizacji — restart, jeśli systemd jest dostępny. [Jednostka systemowa](../../installer/agentink-web.service) używa `DynamicUser=yes`, tożsamości `agentink-web`, prywatnego katalogu stanu i gniazda `/run/agentink-web/inkd.sock`. Konfigurację czyta z `/etc/agentink-web/agentink.env`.

`ProtectHome=yes` odcina usługę od domowych repozytoriów użytkowników. Prywatne uprawnienia chronią pliki usługi, ale nie tworzą osobnych profili dla osób korzystających z przeglądarki. Wszystkie żądania tej instancji dotyczą jednego profilu. Nie należy usuwać tej izolacji tylko po to, żeby otworzyć projekt z katalogu domowego.

[Jednostka użytkownika Web](../../installer/agentink-web.user.service) działa natomiast jako właściciel sesji. Obie jednostki jawnie podają `--data` i `--socket`, więc sama zmiana `AGENTINK_DATA` nie ujednolici profili.

## 2. Model docelowy

| Decyzja | Personal — domyślny | Server — opcjonalny |
|---|---|---|
| Właściciel danych | Użytkownik systemu | Dedykowana tożsamość usługi |
| Uruchomienie | Na żądanie lub przez usługę użytkownika | Systemd, niezależnie od logowania |
| Klienci | Desktop, przeglądarka i `ink` | Klienci jawnie wskazujący serwer |
| Repozytoria | Dostępne danemu użytkownikowi | Jawnie udostępnione usłudze, poza prywatnymi katalogami domowymi |
| Granica danych | Jeden domyślny profil na konto | Jeden profil na instancję, bez domniemanej obsługi wielu kont |

Wariant Server nie jest automatycznie systemem wieloużytkownikowym. Udostępnienie go wielu osobom wymaga odrębnych decyzji o uwierzytelnianiu, uprawnieniach i separacji danych. Klient nie powinien sam przełączać się z niedostępnego profilu osobistego na serwer.

### Jeden proces zapisujący na profil

Klient najpierw sprawdza prywatne gniazdo profilu i potwierdza tożsamość profilu oraz zgodność wersji API. Jeżeli hub nie działa, klient prosi usługę użytkownika o start lub uruchamia lokalny proces, gdy nie ma menedżera usług. Blokada profilu musi rozstrzygać równoczesne starty przed otwarciem danych do zapisu. Drugi klient czeka na gotowość istniejącej instancji zamiast uruchamiać kolejnego autora zapisu.

Zamknięcie okna nie może zatrzymać huba używanego przez innych klientów. Dostęp do wspólnego profilu nie może też po cichu włączać integracji wyłączonych w danym wariancie. Eksperymentalne interfejsy pozostają odseparowane do potwierdzenia zgodności. `--preview` zawsze używa tymczasowego profilu i nie dołącza do zwykłej sesji.

### Dostęp HTTP

Domyślny adres Web `127.0.0.1:11975` może kolidować między użytkownikami. Sam adres pętli zwrotnej nie rozróżnia kont systemowych. Dla Personal proponowany jest port przydzielany przez system, wykrywany przez prywatne IPC, oraz uwierzytelniona sesja przeglądarki powiązana z profilem. Losowy port nie zastępuje kontroli dostępu. Serwer powinien mieć osobno konfigurowany adres i port.

## 3. Proponowany układ katalogów na Linuksie

W trybie Personal obowiązują zmienne XDG. Tabela pokazuje wartości domyślne; `$XDG_RUNTIME_DIR` musi wskazywać prywatny katalog użytkownika.

| Rodzaj | Personal | Server | Zawartość |
|---|---|---|---|
| Konfiguracja | `~/.config/agentink/` | `/etc/agentink/` | Ustawienia, profile agentów, reguły i konfiguracja dostawców |
| Dane trwałe | `~/.local/share/agentink/` | `/var/lib/agentink/` | Historia projektów, aktywność, załączniki, wiedza, zamówienia, presety i dane Scout |
| Stan lokalny | `~/.local/state/agentink/` | Dziennik systemd | Logi diagnostyczne, nie historia projektów |
| Dane odtwarzalne | `~/.cache/agentink/` | `/var/cache/agentink/` | Indeks `hub.duckdb` i wyłącznie odtwarzalne wyniki renderowania |
| Komunikacja | `$XDG_RUNTIME_DIR/agentink/` | `/run/agentink/` | `inkd.sock` i informacje o działającej instancji |

Ścieżki powinien wyznaczać jeden wspólny mechanizm. Niestandardowy profil musi mieć własny indeks, konfigurację i IPC. Blokada zapisu musi identyfikować rzeczywisty katalog danych, nawet jeśli dwa procesy użyją różnych gniazd. Zachowujemy pierwszeństwo jawnych flag przed zmiennymi środowiskowymi i wartościami domyślnymi.

**DuckDB:** obecnie `hub.duckdb` znajduje się w katalogu danych. Przeniesienie go do cache wymaga zmiany kodu i sprawdzenia pełnej odbudowy po usunięciu indeksu. Do tego czasu nie należy ręcznie przenosić pliku. `projects/<slug>/events.jsonl` zachowuje historię projektu, ale nie zastępuje kopii załączników, konfiguracji ani repozytoriów.

Konfiguracja dostawców może zawierać sekrety. Prywatne katalogi użytkownika powinny mieć tryb `0700`, a pliki poufne `0600`. W trybie Server konfiguracja administratora w `/etc` nie powinna wymagać zapisu przez proces usługi; ustawienia modyfikowane przez aplikację wymagają prywatnego miejsca w katalogu stanu usługi.

## 4. Instalacja i aktualizacje

- **Desktop i Web Personal:** pakiet DEB może instalować wspólne binarki w `/usr/lib/agentink/` oraz jednostkę użytkownika w `/usr/lib/systemd/user/`. Instalacja jako administrator nie powinna tworzyć profilu roota ani uruchamiać systemowego huba dla wszystkich użytkowników.
- **CLI:** niezależnie od miejsca instalacji domyślnie korzysta z profilu wywołującego użytkownika. Połączenie z serwerem wymaga jawnego wyboru.
- **Server:** proponowany osobny pakiet `agentink-server`. Docelowo zastępuje dwa sposoby instalacji systemowej, ale nie przejmuje istniejących danych bez zgody administratora.
- **Aktualizacja istniejącego Web DEB:** zachować dotychczasowy tryb i dane do czasu jawnej decyzji administratora. Nie zmieniać automatycznie właściciela plików ani nie kopiować profilu usługi do konta osoby wykonującej aktualizację.

## 5. Migracja bez utraty danych

1. Wykryć stare profile i niestandardowe ścieżki. Pokazać właściciela, lokalizację i liczbę projektów. Samo istnienie katalogu nie wskazuje, który profil jest właściwy.
2. Poprosić właściciela o wybór źródła i celu. Jeśli kilka profili zawiera dane, zachować je osobno. Nie łączyć automatycznie historii, nawet przy zgodnych nazwach projektów.
3. Zatrzymać procesy korzystające ze źródła i celu. Wykonać chronione kopie obu profili, konfiguracji zewnętrznej, importów i repozytoriów. Nie kopiować gniazd ani aktywnych blokad.
4. Przygotować dane w nowym katalogu roboczym. Nie nadpisywać istniejącego celu — proponowany katalog Personal może już zawierać dane bezpośrednio uruchamianego `inkd`, a Server dane ręcznej instalacji.
5. Odbudować indeks i porównać listę projektów, historię, dostępność załączników oraz uprawnienia. Przełączyć klientów dopiero po pomyślnej weryfikacji.
6. Zachować stary profil do potwierdzenia migracji. Przy wycofaniu zatrzymać nową instancję i zabezpieczyć powstałe w niej zmiany przed powrotem do poprzednich ścieżek.

## 6. Kryteria akceptacji

- Dwa konta Linuksa mogą równocześnie korzystać z Web bez konfliktu portów i bez dostępu do cudzych danych przez HTTP lub IPC.
- Desktop, Web i CLI jednego użytkownika pokazują te same projekty. Równoczesny start klientów nie otwiera drugiego procesu zapisującego do profilu.
- Zamknięcie okna nie przerywa pracy pozostałych klientów. Podgląd nie zapisuje niczego w zwykłym profilu.
- Usługa Server działa bez zalogowanego użytkownika, zachowuje izolację katalogów domowych i nie przejmuje profilu Personal.
- Odbudowa indeksu nie powoduje utraty historii ani załączników. Przerwana migracja nie niszczy źródła ani istniejącego celu.
- Aktualizacja starego DEB nie zmienia samoczynnie trybu działania. Odinstalowanie klienta nie usuwa danych użytkowników.

## 7. Decyzje pozostające do uzgodnienia

Przed wdrożeniem trzeba ustalić sposób otwierania uwierzytelnionej sesji Web, cykl życia huba bez systemd, zasady obsługi wielu nazwanych profili i zgodność starszych klientów. Na macOS i Windows obowiązywałaby ta sama zasada własności danych, ale lokalizacje systemowe, mechanizm IPC i uruchamianie w sesji użytkownika wymagają osobnej weryfikacji.

## 8. Jak użytkownik rozpozna zmianę

Użytkownik dodaje projekt w Desktop, otwiera go w Web i sprawdza historię przez `ink`. Po zamknięciu okna Desktop przeglądarka nadal działa. Nie zachodzi synchronizacja między bazami: wszystkie trzy interfejsy korzystają z tego samego procesu. Drugie konto systemowe ma własną instancję i nie widzi tych projektów.

```mermaid
flowchart LR
    D[Desktop] --> P[inkd użytkownika]
    W[Web] --> P
    C[CLI] --> P
    P --> T[Historia, wiedza i załączniki]
    P --> I[(Indeks DuckDB)]
    S[Klient ze wskazanym serwerem] --> H[inkd usługi systemowej]
    H --> B[Osobne dane i indeks serwera]
```

## 9. Granice zmiany i inne platformy

| Platforma | Proponowane dane i konfiguracja | Cache, logi i IPC |
|---|---|---|
| macOS | `~/Library/Application Support/AgentInk/` z podkatalogami `data/` i `config/` | `~/Library/Caches/AgentInk/`, `~/Library/Logs/AgentInk/`, prywatne gniazdo Unix |
| Windows | `%LOCALAPPDATA%\AgentInk\` z podkatalogami `data\` i `config\` | `cache\` i `logs\` pod tym samym korzeniem, nazwany potok dostępny tylko dla właściciela |

To propozycje, nie potwierdzone działanie pakietów. Flatpak zachowuje izolację własnego profilu. Zmiana nie wymaga wymiany DuckDB, przepisywania interfejsu ani instalacji Dockera lub OpenShell.

[Projekt dystrybucji](../specs/INK-40-agentink-desktop-and-kubernetes-distribution.md) przewiduje indeks w katalogu danych oraz zatrzymywanie własnego procesu potomnego po zamknięciu aplikacji. Przed wdrożeniem trzeba rozstrzygnąć, kiedy można przenieść indeks i kto zatrzymuje współdzielony hub. Zmiana lokalnych ścieżek nie zmienia automatycznie układu wolumenów kontenera.
