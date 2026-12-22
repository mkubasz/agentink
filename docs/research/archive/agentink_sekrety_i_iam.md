# AgentInk — magazyn sekretów i zarządzanie dostępem (IAM)

**Kierunek docelowy: Defne jako podstawowy magazyn sekretów AgentInk.** Integracja nie jest jeszcze wdrożona. [Plan po angielsku](../plans/secret-storage-and-iam.md) · [Personal i Server](agentink_refaktoryzacja_profili_i_danych.md)

Personal domyślnie korzysta z Defne. Dla Server również preferujemy Defne, ale dopiero po potwierdzeniu bezobsługowego startu z odrębną tożsamością usługi. Do tego czasu administrator może jawnie wybrać inny zatwierdzony magazyn albo pozostawić integracje wymagające sekretów wyłączone. Niedostępność Defne nie powoduje automatycznej zmiany dostawcy ani kopiowania poświadczeń.

## Dwa różne rodzaje kont

Anna loguje się do AgentInk i należy do grupy Księgowość. To dane IAM. Login i hasło do zewnętrznego portalu faktur są natomiast sekretem integracji. Anna może mieć prawo pobrać fakturę bez prawa odczytania hasła. Usunięcie jej z grupy powinno odebrać dostęp do tej operacji, bez zmiany wspólnego hasła portalu.

| Co przechowujemy | Gdzie | Czego tam nie zapisujemy |
|---|---|---|
| Klucze API, loginy i hasła portali, tokeny odświeżania, klucze prywatne | Zewnętrzny magazyn sekretów | Kopii w DuckDB, PostgreSQL, JSON, historii zdarzeń ani logach |
| Użytkownicy, grupy, członkostwa, uwierzytelnianie i MFA | Personal: konto systemowe; Server: dostawca tożsamości, np. authentik lub Keycloak | Haseł użytkowników w AgentInk |
| Role, uprawnienia do projektów i integracji | Trwały rejestr polityk AgentInk poza odtwarzalnym indeksem | Wartości sekretów i tokenów sesji |
| Powiązanie integracji z sekretem | Prywatna konfiguracja profilu: typ dostawcy i niejawny dla użytkownika identyfikator wpisu | Loginu portalu w nazwie wpisu, adresie URL lub identyfikatorze |

Zakaz dotyczy również zaszyfrowanych kopii poświadczeń w bazach AgentInk. Jeśli obejmuje też wewnętrzne bazy produktów zewnętrznych, przed wyborem trzeba sprawdzić konkretny wariant wdrożenia i jego kopie zapasowe. Samo użycie zewnętrznego API nie potwierdza spełnienia tego warunku.

## Wybór magazynu

| Rozwiązanie | Zastosowanie | Warunek lub ograniczenie |
|---|---|---|
| Defne z szyfrowanym sejfem SQLCipher | Podstawowy dostawca dla Personal, docelowo także Server | Wymaga nowego interfejsu integracyjnego; Server dodatkowo wymaga niezależnego odblokowania |
| Linux Secret Service, np. GNOME Keyring | Opcjonalna alternatywa dla Personal na Linuksie | Wymaga dostępnej i odblokowanej kolekcji w sesji użytkownika |
| macOS Keychain / Windows Credential Manager | Personal na pozostałych platformach | Zweryfikować dostęp z procesu `inkd`, nie tylko z okna aplikacji |
| `pass` / Proton Pass CLI (`pass-cli`) | Opcjonalne integracje użytkownika | To różne narzędzia: `pass` używa GPG, `pass-cli` obsługuje Proton Pass. Żadne nie jest linuksowym Secret Service |
| Bitwarden Password Manager | Indywidualne konta portali | Nie przekazywać agentowi odblokowanej sesji całego sejfu |
| Bitwarden Secrets Manager / HashiCorp Vault | Server i automatyzacja bez aktywnej sesji graficznej | Ograniczyć tożsamość usługi do potrzebnych wpisów; rozwiązać start po restarcie bez jawnego tokenu w pliku |

Preferować delegowany dostęp OAuth o wąskim zakresie zamiast hasła, gdy portal to umożliwia. Dla Server preferować tożsamość środowiska wykonawczego lub chroniony mechanizm dostarczenia poświadczenia startowego. Usługa nie powinna otwierać prywatnego sejfu zalogowanego użytkownika.

### Defne — granica między sejfem a AgentInk

Według `README.md` projektu Defne (sekcje o SQLCipher, replikacji i CLI) `defne-core` obsługuje opcjonalny szyfrowany sejf SQLCipher. To osobna baza oparta na SQLite, nie DuckDB ani PostgreSQL. Wariant spełnia ograniczenie dotyczące tych dwóch silników, ale nie wymóg całkowitego braku bazy. Integracja powinna wymagać trybu szyfrowanego. Import formatów Bitwarden i Proton Pass nie oznacza synchronizacji z usługami.

**Proponowana granica:** użytkownik odblokowuje sejf w Defne. AgentInk przechowuje tylko identyfikator sejfu i wpisu. Po sprawdzeniu uprawnień `inkd` zleca dozwoloną operację lokalnemu pośrednikowi Defne przez prywatne IPC. Pośrednik wiąże wpis z konkretnym celem i zwraca wynik, nie hasło. To nowy interfejs do zaprojektowania, nie istniejąca funkcja CLI. AgentInk nie otwiera `vault.db`, nie przejmuje hasła głównego i nie korzysta z jawnych eksportów.

**Pierwsza próba:** użyć fikcyjnego wpisu i lokalnej usługi testowej. Potwierdzić odmowę po zablokowaniu sejfu, zmianie celu lub profilu oraz brak sekretu w wyniku i logach. Samo uruchomienie CLI bez okna nie wystarcza dla Server: odblokowanie wymaga terminala. Defne nie zastępuje katalogu użytkowników, grup ani polityk AgentInk.

## Gdzie zapisać IAM

**Personal:** właściciel profilu wynika z konta systemowego. Nie zakładamy drugiego konta z hasłem AgentInk. Uprawnienia agentów i integracji pozostają oddzielne od praw właściciela. Proponowany lokalny rejestr: prywatny `iam/policies.json` pod katalogiem danych profilu, z wersją schematu, atomowym zapisem i kopią zapasową.

**Server:** dostawca tożsamości prowadzi katalog użytkowników i grup. AgentInk rozpoznaje użytkownika po parze `iss` i `sub` z OIDC, nie po adresie e-mail. Członkostwa wymagają uzgodnionego źródła, np. mapowania grup lub synchronizacji SCIM. OIDC sam nie zapewnia aktualnego katalogu grup.

Dla jednej instancji proponowany rejestr polityk to `/var/lib/agentink/iam/policies.json`, zapisywany wyłącznie przez hub. Zawiera powiązania **podmiot lub grupa → rola → zasób** oraz definicje dozwolonych operacji. Przy potrzebie wielu instancji można rozważyć osobny magazyn relacyjny wyłącznie dla metadanych IAM, o ile właściciel zaakceptuje taki zakres. DuckDB nie jest źródłem decyzji o dostępie.

## Jak używać sekretów

1. Klient prosi o konkretną operację na zasobie, nie o odczyt dowolnego wpisu sejfu.
2. `inkd` sprawdza tożsamość, profil, projekt, operację i dozwolony cel integracji. Domyślnie odmawia.
3. Zaufany adapter pobiera sekret na czas operacji. Agent, model i panel dostają wyłącznie wynik pozbawiony poświadczeń. Automatyzacja portalu wymaga dodatkowo izolacji sesji, zrzutów ekranu i nagrań.
4. Audyt zapisuje czas, podmiot, zasób, operację i wynik, bez treści żądania ani odpowiedzi. Zablokowany sejf zatrzymuje daną integrację; nie uruchamia zapisu do pliku.

## Migracja i decyzje

`steward.json` może dziś zawierać klucze. Nie przenosić go bezwarunkowo do nowej konfiguracji. Po zgodzie właściciela zapisać sekret w sejfie, potwierdzić dostęp, a następnie atomowo zastąpić wartość referencją. Sprawdzić stare kopie, eksporty i logi; w razie możliwej ekspozycji obrócić klucze. Odtworzenie profilu nie powinno automatycznie przyznawać dostępu do innego sejfu.

Do ustalenia: model odblokowania Defne dla Server, zakres zakazu PostgreSQL u dostawców zewnętrznych, źródło grup, maksymalny czas odebrania dostępu oraz sposób odzyskiwania dostępu administratora. Przed dopuszczeniem wielu użytkowników trzeba objąć autoryzacją wszystkie drogi dostępu, w tym CLI, HTTP, SSE i zadania w tle.
