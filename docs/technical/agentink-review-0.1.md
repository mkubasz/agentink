Dokumenta zawiera propozycje zmian oraz opis aplikacji Agentink


Agentic wersje aplikacji

Aplikacja agentic na posiadać dwa tryby pracy, wersję :
Personal - instalacja na laptopie komputerze użytkownika. Cały silnik i aplikacja instaluje się jako usługa w systemie. Klient jest aplikacji desktop. Aktualnie są 3 warianty : Tauri, wails i gpui.  Cała aplikacja wraz z usługą ma działać w profilu użytkownika. Binarka oraz pliki mają być w jego katalogu domowym, najlepiej w głównym np. .agentik , można zrobić symlok w usr/local. Pliki to wszystko , images Docs , baza danych duckdb. Sandbox. Ścieżka ma być zdefiniowana w instalatorze ale równie w Just File . Trzeba do Just doda komendę, która usuwa katalogi, usługę , sanbosx i tworzy na nowo. Sandbox de facto będą tworzone  kodu. Zadaniem pierwszym jest ukończyć porządkowanie. Zasada to całkowity rootles, jedynie jak przy kompie instalacji brakuje zależności. Instalator na dodać wszystkie brakujące pakiety, aplikacje poza Docker, Poznań , Kubernetes. W aplikacji w razie pro leku z instalacją sandbox będzie to obsłużone. Aplikacja desktop ma mieć Stone z monitoringiem. Monitoring ma obejmować CPU,GPU, tam dysk. Ale dodatkowo procesy jak Docker, Poznań, k3d. Instalacja na też być możliwa za pomocą agenta AI. Zatem ma być utworzymy plik markdown dla niego. Dodatkowo przez agenta na być możliwy Uninstall wraz z pełnym clean po aplikacji. Do monitoringu będzie trzeba dodać usage LLM. Tutaj jesli providers ma możliwość np. Przez sdk to trzeba zrobić obsługę. Dla każdego providers: Claude , OpenAI, openrouter, Gemini etc. Jest to liczenie kosztow
Enterprise 
Wersja Enterprise to wersja w pełni instalowana na klastrze Kubernetes. Obsługujemy k3d, k3s i k8s. Musi powstać klaster agentik. W tej konfiguracji wszystkie usługi to pods. Dodatkowo będzie instalowany openshell gateway dla pods. Całość chodzi w jednym srodowiku
Wspólne to liczenie kosztow opisane w deksto
.
