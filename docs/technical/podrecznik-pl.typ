#set document(title: "AgentInk — podręcznik użytkownika i administratora", author: "AgentInk")
#let navy = rgb("#152945")
#let jade = rgb("#076960")
#let mist = rgb("#eaf4f1")
#let sand = rgb("#fff3df")
#set page(paper: "a4", margin: (x: 20mm, y: 22mm), header: context if counter(page).get().first() > 1 [#text(9pt,fill:jade,weight:"bold")[AGENTINK   /   PODRĘCZNIK] #h(1fr) #text(9pt)[Wydanie polskie   •   23.12.2026]], footer: context [#line(length:100%,stroke:0.5pt + jade) #text(9pt)[AgentInk   /   develop   ·   1a551b6] #h(1fr) #counter(page).display()])
#set text(font:"Fira Sans",lang:"pl",size:10.5pt,fill:navy)
#set par(leading:0.55em,spacing:1em)
#show raw: set text(font:"Fira Mono",size:8.6pt)
#show heading.where(level:1): set text(font:"Roboto Slab",size:22pt,fill:navy)
#show heading.where(level:2): set text(size:13pt,fill:jade)
#let chapter(group,title,lead) = {
  pagebreak(weak:true)
  block(fill:navy,inset:(x:10pt,y:5pt),radius:3pt,text(8.5pt,weight:"bold",fill:white,tracking:1pt,group))
  heading(level:1,title)
  block(stroke:(left:2.5pt + jade),width:100%,inset:(x:10pt,y:4pt),text(11.5pt,lead))
}
#let tip(title,body) = block(width:100%,fill:sand,inset:10pt,radius:4pt,[*#title* #h(4pt) #body])
#let rows(..items) = {
  set text(10.4pt)
  table(columns:(31%,69%),stroke:none,inset:7pt,fill:(x,y)=>if x==0 {mist} else if calc.even(y) {rgb("#f4f7f8")},..items.pos().enumerate().map(((i,v))=>if calc.even(i) {strong(v)} else {v}))
}
#let node(t,dark:false) = block(width:100%,inset:9pt,radius:4pt,fill:if dark {navy} else {mist},align(center,text(10pt,weight:"bold",fill:if dark {white} else {jade},t)))
#let path(a,b,c) = grid(columns:(1fr,21pt,1fr,21pt,1fr),align:center+horizon,node(a),[→],node(b,dark:true),[→],node(c))
#let down = align(center,text(13pt,fill:jade)[↓])
#let art(file,h) = image("../../internal/web/assets/img/"+file,width:100%,height:h,fit:"cover",alt:"Ilustracja z panelu AgentInk")
#block(width:100%,fill:navy,inset:22pt)[
  #text(11pt,fill:white,tracking:1.5pt)[PODRĘCZNIK TECHNICZNY    /    PL    •    02]
  #v(13mm)
  #text(48pt,font:"Roboto Slab",weight:"bold",fill:white)[AgentInk]
  #v(3mm)
  #text(20pt,fill:white)[Panel, terminal i administracja]
]
#art("world-map.jpg",91mm)
#v(6mm)
#text(15pt,weight:"bold")[Podręcznik użytkownika i administratora]

Jak wybrać widok, przekazać zadanie agentowi, odpowiedzieć na pytanie i sprawdzić wynik. Jak pracować z terminala za pomocą agentink-cli. Architektura, instalacja, dane i diagnostyka.

#text(9pt,fill:jade)[23 grudnia 2026   /   Wydanie na podstawie kodu i dokumentacji projektu]
#pagebreak()
#block[
#set par(leading:0.35em,spacing:0.62em)
#set text(10pt)
#outline(title:[Spis treści],depth:1,indent:0pt)
]
#tip([Jak czytać podręcznik],[Angielskie nazwy odpowiadają etykietom panelu w wersji EN. Opisy są po polsku. Schematy pokazują relacje, nie dokładny układ pikseli. Ilustracje pochodzą z zasobów aplikacji.])
#chapter("01   /   ORIENTACJA","Który widok wybrać?",[Zacznij od celu. Misja oznacza uruchomienie agenta, specyfikacja opisuje pracę, a plan łączy kilka specyfikacji. Nie każda misja tworzy kartę na tablicy.])
#rows(
  [1   Village],[Sprawdź stan jednego projektu, wybierz budynek lub zleć misję.],
  [2   World Map],[Dodaj repozytorium albo przejdź do innego miasta.],
  [3   Missions],[Obserwuj przebieg pracy, odpowiadaj agentowi i oceniaj zmiany w plikach.],
  [4   Inbox],[Rozstrzygaj pytania i sprawdzaj wcześniejsze odpowiedzi.],
  [5   Board],[Prowadź specyfikacje przez etapy pracy. Zmień sposób grupowania kart.],
  [6   Orders],[Przygotuj instrukcję do wielokrotnego użycia i porównuj jej wersje.],
  [7   Scout],[Zaplanuj badanie, przejrzyj źródła i odbierz raport z wyprawy.],
  [Campaigns],[Wybierz temat wyprawy z katalogu aktywnego świata.],
  [8   Knowledge],[Odtwórz powiązania między decyzjami lub przygotuj raport biznesowy.],
  [9   Plans],[Połącz zadania w większy cel i sprawdź postęp na osi czasu.],
  [Settings],[Zmień wygląd, skonfiguruj modele i sprawdź adres oraz katalog danych huba.],
)
#tip([Najkrótsza ścieżka],[Chcesz tylko sprawdzić błąd? Wybierz Missions → New Mission → Bug Investigation. Nie musisz tworzyć planu ani uruchamiać środowiska badawczego.])
#chapter("01   /   ORIENTACJA","Pierwsze repozytorium",[Przykład w podręczniku: zespół chce dodać eksport faktur do CSV. Repozytorium już istnieje na dysku. Rejestracja w AgentInk nie jest publikacją projektu w GitLabie.])
#path([World Map],[\+ Add City],[Village])
== Co widać na górnym pasku
#rows([Project],[Wybierz konkretny projekt lub All projects. Jeśli nie widzisz zadania, zacznij od sprawdzenia tego filtra.],[Search or jump…],[Paleta przejścia do widoku, misji, specyfikacji lub akcji. Esc zamyka paletę.],[Refresh / Guide],[Odśwież dane albo otwórz krótki przewodnik z przyciskami tworzenia zadań.],[Estate Steward],[Otwórz boczny panel asystenta bez opuszczania bieżącej pracy.])
== Dodawanie miasta
+ Wybierz *+ Add City*. W polu *Repository Path* podaj katalog repozytorium dostępny dla procesu huba. *Browse folder* otwiera wybór katalogu, jeśli środowisko go obsługuje.
+ Wpisz nazwę „Faktury”. Opcjonalnie ustaw identyfikator *Slug*, typ projektu, narzędzie uruchamiające agentów, położenie na mapie i katalog specyfikacji.
+ Sprawdź *Run installer after adding*. Instalator może utworzyć `docs/specs/` i zsynchronizować umiejętności agentów. Nie zaznaczaj go, jeśli chcesz jedynie zarejestrować projekt.
+ Zatwierdź dodanie lub skopiuj wygenerowane polecenie i uruchom je w terminalu. Samo *Copy CLI Command* nie wykonuje polecenia.
#tip([Jak sprawdzić wynik],[Po odświeżeniu znajdź „Faktury” w All Settlements i otwórz miasto. Jeżeli lista jest pusta, sprawdź Settings → About oraz dostęp huba do katalogu.])
#chapter("02   /   PROJEKTY","Mapa, miasto i budynki",[World Map pokazuje zbiór projektów. Village przedstawia wybrany projekt. Zmiana świata zmienia oprawę i nazewnictwo, a nie zawartość repozytorium.])
#art("pixel-island-empty.jpg",49mm)
#text(9pt,fill:jade)[Podkład wyspy z aplikacji. Budynki i wskaźniki są nakładane przez renderer.]
== Odczytywanie stanu
Kliknij budynek, aby zobaczyć powiązane specyfikacje i misje. Legenda rozróżnia pracę aktywną, blokadę lub krytyczne pytanie, kolejkę oraz pracę zakończoną lub zarchiwizowaną. W przypadku blokady przejdź do Inbox, a nie do edytora układu.
== Build Village — tryb edycji
#rows([Place / Move],[Umieść budynek lub przesuń istniejący. Powiązanie z etapem określa, jaką pracę ma przedstawiać.],[Paint Road / Demolish],[Narysuj drogę lub usuń element układu. To narzędzia mapy, nie operacje na historii Git.],[Style / Shuffle Layout],[Wybierz np. Crossroads Square albo Harbor Crescent. Shuffle Layout proponuje inne rozmieszczenie.],[Sync with Workflow],[Dopasuj układ do etapów przepływu. Reset Layout przywraca układ początkowy; nie służy do odświeżania misji.])
#tip([Trzy światy],[Forest Herbarium, Old Japan (Edo) i Ancient Rome. Ustawienie World dotyczy całego panelu. Nie należy go mylić z wyborem projektu.])
#chapter("02   /   PROJEKTY","Od planu do karty zadania",[Plans odpowiada na pytanie „co chcemy osiągnąć?”, Board — „na którym etapie jest zadanie?”, a Missions — „co agent robi teraz?”.])
#path([Plan: eksport faktur],[Specyfikacja: format CSV],[Misja: sprawdź kod])
== Plans — zarządzanie zakresem
Wybierz *+ New Plan*, wskaż projekt i wpisz tytuł oraz identyfikator. Formularz pokazuje docelowy plik `docs/plans/<slug>.md`. W *Health* wybierz obliczanie automatyczne lub ocenę: zgodnie z planem, zagrożony albo poza planem. Stan planu nie zastępuje statusu poszczególnych kart.
#rows([Overview],[Sprawdź cel, stan i kamienie milowe.],[Specs],[Zobacz specyfikacje powiązane z planem.],[Updates],[Prześledź historię aktualizacji i wyjaśnienia zmian.],[Timeline],[Porównaj kamienie milowe na osi czasu.])
== Board — prowadzenie pracy
Wybierz *+ New Spec Task* lub uruchom misję w trybie *spec-flow*. Na tablicy użyj filtrów Plan i Area. Kliknięcie karty otwiera podgląd z pytaniami, listą zadań i kontekstem agenta. Przy zmianie etapu możesz dodać uzasadnienie.
#grid(columns:(1fr,1fr,1fr),gutter:5pt,node([Do zrobienia]),node([W toku],dark:true),node([Gotowe]),node([Eksport zbiorczy]),node([Format CSV]),node([Lista pól]))
#text(9pt)[Przykładowy podział pracy. Rzeczywiste kolumny wynikają z workflow projektu.]
#tip([Gdy karta znika],[W Display sprawdź Include archived, Show empty columns i grupowanie. Puste kolumny mogą trafić do Collapsed. Zwykła misja bez specyfikacji nie tworzy karty.])
#chapter("02   /   PROJEKTY","Tablica i edycja workflow",[Zmiana sposobu wyświetlania kart nie zmienia procesu projektu. Edycja workflow wpływa na etapy, z którymi pracują użytkownicy i agenci.])
== Board → Display
#rows([Board / List],[Kolumny ułatwiają przesuwanie kart. Lista nadaje się do przeglądania większej liczby zadań.],[Group by],[Stage pokazuje etapy. Plan pozwala porównać cele, a Area — obszary projektu.],[Swimlanes],[Dodaj poziomy podział według planu lub obszaru. None wyłącza dodatkowe pasy.],[Card fields],[Włącz podsumowanie, zadania, pytania, tagi lub obszar. Ukrycie pola nie usuwa danych.])
== Jak zmienić etap
#path([Otwórz kartę],[Wybierz Stage i Status],[Move + kontrola logu])
*Stage* wskazuje krok procesu. *Status* mówi, czy praca czeka, trwa, jest zablokowana lub zakończona. Przykładowo analiza formatu CSV pozostaje na tym samym etapie, ale otrzymuje status *blocked*, gdy brakuje decyzji o separatorze.

Użyj *Append log entry*, gdy chcesz dopisać informację bez przenoszenia karty. *Open Questions* wskazuje pytania do rozstrzygnięcia, a *Agent Context* udostępnia metadane i treść Markdown.
== Workflow & Spec-Flow Studio
Przycisk *Workflow* prowadzi do konfiguracji etapów, poziomów, modeli i treści YAML. Przed synchronizacją umiejętności sprawdź wybrany projekt i przejrzyj zmiany w repozytorium. Niestandardowy przepływ projektu opisuje `.agentink/workflow.json`.
#tip([Przykład],[Jeśli potrzebujesz tylko widoku według zespołów, najpierw sprawdź grupowanie Area. Nie zmieniaj etapów procesu po to, by uporządkować sam ekran.])
#chapter("03   /   AGENCI","Zlecanie misji",[Wybierz Missions → + New Mission albo Dispatch Mission w mieście. Zacznij od rezultatu, zakresu i sposobu sprawdzenia pracy.])
#tip([Przykładowe polecenie],[„Sprawdź eksport faktur. Ustal, jak zapisywane są polskie znaki i kwoty. Wskaż testy, których brakuje. Nie modyfikuj plików.”])
== 1. Ustal zakres i tryb
#rows([Single Mission],[Jednorazowe zadanie bez prowadzenia specyfikacji.],[spec-flow],[Praca etapowa, dla której potrzebujesz karty, pytań i historii decyzji.],[Research Only],[Rozpoznanie tematu. Do wieloetapowych badań ze źródłami rozważ Scout.],[Code Review],[Ocena zmian. Wskaż zakres porównania i oczekiwany format uwag.],[Bug Investigation],[Diagnoza problemu. Podaj kroki odtworzenia i oczekiwany wynik.])
== 2. Sprawdź środowisko
*Scope / Project* wybiera projekt albo pracę samodzielną. Sprawdź *Working directory*: to w tym miejscu agent będzie pracował. Wybierz dostępny *Agent CLI*, model i poziom *Thinking / Effort*. Lista opcji nie potwierdza instalacji programu ani dostępu do modelu.
== 3. Wybierz sposób uruchomienia
#path([Opis i załączniki],[Podgląd polecenia],[Kopiuj lub uruchom])
*Brief only* przygotowuje sam opis. *Copy Command* kopiuje polecenie. *Launch in Rex* wymaga działającej integracji i zgody huba na start agentów. Sprawdź, czy misja pojawiła się w katalogu Runs.
#tip([Uprawnienia],[Auto-approve ogranicza liczbę potwierdzeń narzędzi. Przy nieznanym projekcie pozostaw tę opcję wyłączoną. Sprawdź też, które pliki przekazujesz agentowi.])
#chapter("03   /   AGENCI","Obserwacja i przegląd zmian",[W Missions po lewej wybierasz przebieg pracy, po prawej sprawdzasz jego aktywność lub zmiany. To dwa różne źródła informacji.])
#grid(columns:(1fr,2fr),gutter:5pt,node([Runs],dark:true),node([Activity   /   Changes],dark:true),node([Filtry i wyszukiwarka]),node([Oś czasu lub różnice w plikach]),node([Wybrana misja]),node([Wiadomość • plik • zgoda]))
#text(9pt)[Schemat funkcjonalny ekranu Missions.]
== Odszukaj właściwy przebieg
Wybierz *Active*, *Needs Approval*, *All* lub *Ended*. Zawęź wyniki według rodzaju pracy i profilu agenta. Jeśli misja przestała być widoczna w Active, sprawdź All przed ponownym uruchomieniem.
#rows([Activity],[Widok rozmowy, narzędzi i decyzji. Chat lub Tools ogranicza rodzaj wpisów.],[Wyszukiwarka],[`type:decision` wyszukuje decyzje, `status:open` otwarte sprawy, a `type:tool` wywołania narzędzi. Clear usuwa filtr.],[Wiadomość],[Enter wysyła, Shift+Enter dodaje wiersz. Dołącz plik lub wskaż ścieżkę. Allow i Deny dotyczą konkretnej prośby o zgodę.])
== Changes → CodeMirror Review
Otwórz plik. *Unified Diff* pokazuje zmiany w jednym ciągu, *Split Diff* zestawia wersje obok siebie. *Prev change* i *Next change* prowadzą między różnicami. Zaznacz fragment lub użyj plusa przy numerze wiersza, aby dodać uwagę.

*Send Back* przekazuje agentowi identyfikator i polecenie `agentink-cli review show ID`, nie tekst uwag. Po błędzie wysyłki ponów ją ręcznie. *Accept* domyślnie zatrzymuje misję, ale nie scala zmian.
#tip([Uwaga],[Delete history usuwa historię. Do wyczyszczenia wyszukiwania służy Clear.])
#chapter("03   /   AGENCI","Inbox — decyzje właściciela",[Agent pyta: „Jaki separator stosować w CSV?”. Odpowiedź zapisana w Inbox może później wyjaśnić, dlaczego wybrano konkretny format.])
#path([Agent: agentink-cli ask],[Inbox: Open],[Podgląd pytania])
#down
#path([Wybór i uzasadnienie],[Confirm Answer],[Answered])
== Znajdowanie pytań
*Open* pokazuje oczekujące pytania, *Answered* udzielone odpowiedzi, a *All* obie grupy. Grupowanie według specyfikacji, obszaru, planu lub projektu pomaga odtworzyć kontekst. *Flat List* usuwa podział.
== Obsługa rundy
+ Przeczytaj pytanie i kontekst agenta. Sprawdź projekt, którego dotyczy decyzja.
+ Zaznacz odpowiedź. Dla eksportu możesz podać „średnik, ponieważ odbiorca używa przecinka dziesiętnego”.
+ Własne notatki są robocze. Użyj *Wstaw do odpowiedzi*, jeśli mają trafić do agenta. Przejdź między pytaniami przyciskami Poprzednie i Następne.
+ Przejrzyj podsumowanie rundy i potwierdź. Sprawdź stan w Answered i dalszą aktywność misji.
#tip([Pytanie krytyczne],[Sam komentarz nie jest zgodą. Wybierz jednoznacznie Approve lub Reject. Nie zatwierdzaj działania, którego zakresu nie rozumiesz.])
== Odpowiedź zapisana, agent nadal czeka
Zapis decyzji i dostarczenie jej do procesu to różne czynności. Sprawdź w Missions, czy sesja nadal działa i czy nie czeka na niezależne pozwolenie narzędzia. Nie powtarzaj decyzji automatycznie.
#chapter("03   /   AGENCI","Orders — biblioteka instrukcji",[Misja jest pojedynczym przebiegiem pracy. Order to wersjonowana instrukcja, którą warto zachować, gdy podobne zadanie wraca.])
#path([Library],[Improvement Pipeline],[Golden Tests])
== Przykład: kontrola eksportu
W *Library* wyszukaj istniejącą instrukcję. Jeśli jej nie ma, wybierz *+ New Order*. Opisz dane wejściowe, ograniczenia i kryterium wyniku. Zamiast „sprawdź CSV” zapisz, co ma być zweryfikowane.
#rows([Wejście],[Plik testowy z polskimi znakami, jedną kwotą ułamkową i pustą wartością.],[Ograniczenie],[Nie używaj danych klientów. Nie nadpisuj pliku źródłowego.],[Oczekiwany wynik],[Lista błędnych wierszy i uzasadnienie. Poprawny plik nie powinien generować ostrzeżeń.])
== Jak oceniać poprawki
*Improvement Pipeline* służy do przejścia od nieudanego przebiegu do proponowanej zmiany instrukcji. Sprawdź, czy błąd wynikał z polecenia, czy z braku narzędzia, dostępu lub danych.

*Golden Tests* to zestaw przypadków odniesienia. Porównaj obie wersje na tych samych przykładach. Dodaj przypadek, który wcześniej działał, aby wykryć regresję. Wybór nowej wersji wymaga decyzji właściciela.
#tip([Kiedy wybrać inne miejsce],[Jednorazowe polecenie wpisz w Missions. Pytanie wymagające decyzji obsłuż w Inbox. Zmianę kolejności etapów wprowadź w Workflow, nie w instrukcji dla agenta.])
#chapter("03   /   AGENCI","Zen Mode — praca w skupieniu",[Zen ukrywa rozpraszacze pełnego panelu i zostawia aktywnych agentów w poziomych kartach. Włączysz go skrótem Ctrl+\\ (⌘\\ na macOS) albo przyciskiem *Zen* na górnym pasku.])
#rows(
  [Karty agentów],[Każdy aktywny agent ma kartę. Kolejność zmienisz przeciągnięciem. Przełącznik *Chat | Stream | Diff* pokazuje rozmowę, strumień zdarzeń albo zmiany w plikach.],
  [Stan],[Karta pokazuje jeden z pięciu stanów. Pozorne „running" jest wykrywane: misja zakończona, specyfikacja w stanie done, blokada lub cisza trwająca co najmniej 3 minuty.],
  [Klawiatura],[Skróty w stylu Neovima: `gt` i `gT` przechodzą między kartami, `{N}gt` skacze do karty N, `g0` i `g$` do pierwszej i ostatniej. Znak `?` wyświetla pełną listę.],
  [Etap i komendy],[Dolny pasek *Etap pracy* pokazuje, na którym etapie jest specyfikacja. Wybierak komend łączy instrukcje z Orders z kilkoma akcjami slash.],
)
#tip([Stan wdrożenia],[Opis pochodzi ze specyfikacji INK-23 (zamkniętej). Nie sprawdzano go w działającym panelu, więc nazwy przycisków mogą się różnić.])
#chapter("03   /   AGENCI","Moduły — które ścieżki są ważne",[Mapa modułów to lista ścieżek projektu, które właściciel oznaczył jako istotne. Agent dostaje o nich informację w poleceniu startowym, ale nic go nie blokuje.])
#rows(
  [Okno *Modules*],[Dla każdej ścieżki ustaw ważność i priorytet oraz krótką notatkę. Tylko panel zapisuje mapę; agent i CLI mogą ją odczytać.],
  [Zakładka Changes],[Pliki agenta zostają na liście także po commicie. Moduły krytyczne są na górze z adnotacją „Critical module". *What shipped* wymienia commity na `origin/main`, które ich dotknęły.],
  [Inny projekt],[Moduł może wskazywać ścieżkę w innym zarejestrowanym projekcie. Agent dostaje jej ostatnie commity i otwarte specyfikacje, a po stronie dostawcy widać, kto z niej korzysta.],
  [Terminal],[`agentink-cli module ls --project P` wypisuje mapę i niezacommitowane pliki modułów krytycznych.],
)
#chapter("04   /   BADANIA","Scout i Campaigns",[Scout organizuje wieloetapowe badanie. Campaigns daje gotowy punkt startu z wybranego świata. Uruchomienie kampanii prowadzi do zwykłej wyprawy.])
#art("scout-terrain.jpg",40mm)
#path([Temat i cel],[Plan badacza],[Wyprawa i raport])
== Przygotowanie wyprawy
Wybierz *+ New Expedition*. Wpisz temat i pytania, np. „Jak arkusze kalkulacyjne interpretują kodowanie CSV?”. Wskaż projekt albo zakres globalny, profil CLI, model, limit tur oraz czas. Sprawdź dostępne narzędzia. *Auto-start* pomija ręczny przegląd planu, więc przy pierwszej próbie pozostaw go wyłączony.
#rows([Plan & Stages],[Przejrzyj proponowane etapy i skoryguj zakres przed startem.],[Report],[Sprawdź wnioski, źródła i pytania bez odpowiedzi.],[Sandbox (Marimo)],[Opcjonalny notatnik do eksperymentów. Nie jest wymagany do samego planowania.],[Journal],[Prześledź zapis przebiegu wyprawy.],[Equipment],[Skonfiguruj narzędzia, wyszukiwarki i wymagane poświadczenia. Nie wklejaj tokenów do opisu badania.])
== Campaigns
Wybierz temat z katalogu świata. Formularz wyprawy otrzyma wstępnie wypełniony temat. Status wynika z powiązanych wypraw; zatrzymanie lub błąd nie oznacza ukończenia kampanii.
#chapter("04   /   BADANIA","Knowledge — od decyzji do raportu",[Graf pokazuje relacje między decyzjami. Raport przedstawia ich znaczenie dla projektu. Oba wyniki zależą od zakresu i dostępnych materiałów.])
#path([Inbox • misje • specyfikacje],[Zakres i źródła],[Graf lub raport])
== Decision Graph
+ W *Scope* ustaw projekt, plan, specyfikację, misję lub wyprawę Scout. Sprawdź wybrany obiekt.
+ W *Source* wybierz wszystkie źródła albo ogranicz je do misji, pytań Inbox lub dokumentów specyfikacji.
+ Rozwiń *Options & engine*. Wybierz sposób analizy i użyj *Update Graph*. *Auto-update* pozwala odświeżać graf po zakończeniu pracy.
#rows([Auto],[Preferuje najtańszy dostępny model z mechanizmem zastępczym. Nie oznacza pracy bez kosztów.],[Cheapest LLM only],[Wymaga dostępnego modelu. Sprawdź dostawcę i zakres danych przed uruchomieniem.],[Heuristic (Offline)],[Wybierz do lokalnej analizy heurystycznej. Grupowanie nie jest potwierdzeniem zależności przyczynowej.],[Force re-cluster],[Wymusza ponowne grupowanie. Najpierw sprawdź zakres i źródła.])
*SQL / DuckPGQ Query Workbench* służy do zapytań tylko do odczytu. Funkcje grafowe wymagają dostępnego rozszerzenia. Nie jest to edytor historii projektu.
== Business Report
Ustaw zakres, język PL lub EN i źródła. *From Git ref* pozwala wskazać początek porównania zmian. Wybierz *Generate Report*, sprawdź wnioski z materiałem źródłowym, a dopiero potem użyj `Save to docs/`.
#tip([Przykład kontroli],[Czy raport uzasadnia wybór średnika odpowiedzią właściciela, czy tylko wnioskuje o nim z kodu? Sprawdź wpis w Inbox → Answered.])
#chapter("05   /   KONFIGURACJA","Settings — mapa ustawień",[Wyszukiwarka ustawień pomaga znaleźć konkretną opcję. Sekcje dotyczą różnych miejsc zapisu: wygląd urządzenia to nie konfiguracja usługi.])
#grid(columns:(1fr,2fr),gutter:5pt,node([Nawigacja],dark:true),node([Search settings],dark:true),node([Interface]),node([Język • świat • wygląd • gęstość • zoom]),node([Estate Steward]),node([Asystent • dostawcy modeli]),node([Hub]),node([Limity • profile agentów • About]))
== Interface — ustawienia urządzenia
#rows([Interface Language],[Przełącza język panelu, ustawień i asystenta między polskim i angielskim. Nie tłumaczy plików projektu.],[World],[Wybierz Forest Herbarium, Old Japan (Edo) lub Ancient Rome. Zmienia oprawę, nazewnictwo i kontekst kampanii.],[Appearance],[Light Parchment i Evening Dark zmieniają jasność interfejsu, nie świat.],[Density],[Compact mieści więcej elementów. Normal i Large zwiększają odstępy.],[Zoom],[Zmienia skalę całego okna. Reset przywraca wartość wyjściową.])
== Hub i About
W *Hub* sprawdź limit aktywnych misji oraz profile agentów i powiązane przepływy. Profil agenta określa sposób pracy narzędzia. Nie jest katalogiem danych użytkownika.

W *About* odczytaj *Version*, *Data directory* i *Panel address*. Te trzy wartości pozwalają odróżnić instancje, które na pierwszy rzut oka wyglądają identycznie.
#tip([Zapis zmian],[Panel zapisuje większość ustawień automatycznie. Karty dostawców i instrukcja systemowa mają osobne przyciski Save.])
#chapter("05   /   KONFIGURACJA","Asystent i dostawcy modeli",[Estate Steward pomaga zebrać kontekst bieżącego widoku. Nie zastępuje katalogu misji ani świadomej zgody na operację.])
== Settings → Estate Steward
#rows([Włączenie i nazwa],[Włącz asystenta i ustaw nazwę wyświetlaną w panelu.],[Active Provider],[Wybierz skonfigurowanego dostawcę. Sam wybór nazwy nie instaluje programu ani modelu.],[Default permissions],[Określ domyślny tryb uprawnień. Na początku wymagaj potwierdzania działań zmieniających dane.],[Max iterations],[Ogranicz liczbę kolejnych kroków asystenta. To nie jest limit równoległych misji.],[Temperature],[Steruje zmiennością odpowiedzi, jeśli dostawca obsługuje parametr.],[System prompt],[Dodaj stałe instrukcje i zapisz je osobno. Nie umieszczaj tu kluczy ani haseł.])
== Settings → Providers
#path([Wybierz kartę],[Ustaw model i połączenie],[Save • Test Connection])
Dla CLI sprawdź ścieżkę programu i model. Dla HTTP zweryfikuj adres bazowy, endpoint, model i wymagany klucz. Test połączenia może wysłać żądanie do dostawcy. Nie używaj produkcyjnych danych jako testu.
== Rozmowa i wizualizacje
Otwórz *Estate Steward* przyciskiem na pasku lub skrótem Ctrl+. / Cmd+. W menu *+ Add* wybierz załącznik albo kontekst aktywnej karty. Sprawdź, co wysyłasz, szczególnie dla zewnętrznego modelu.

*Visualization Studio* oferuje graf wiedzy, precedensy, mapę wpływu i płótno AI. *Refine with Steward* służy do dopracowania wizualizacji, *Attach to Chat* do przekazania jej w rozmowie. *Stop* zatrzymuje generowanie, nie cofa wykonanych operacji.
#chapter("06   /   SYSTEM","Komunikacja między aplikacjami",[Klient wyświetla dane lub wysyła polecenia. Usługa agentink-service obsługuje projekt. Opcjonalny sandbox izoluje kod notatnika, a nie cały panel ani proces agenta Scout.])
#image("agentink-komunikacja.png",width:100%,alt:"Przeglądarka i WebView używają HTTP i SSE, agentink-cli używa gniazda Unix. Hub steruje OpenShell, a przeglądarka łączy się z Marimo przez lokalny port.")
== Jak czytać połączenia
*Klienci.* Panel pobiera dane przez HTTP i odbiera powiadomienia przez SSE. Na Linuksie klient terminalowy korzysta z gniazda Unix. Schemat pokazuje jedną instancję — Desktop i Web mogą uruchamiać osobne huby.

*Usługa.* To agentink-service zapisuje historię i obsługuje indeks. OpenShell na hoście odpowiada za uruchomienie laboratorium i przekierowanie portu.

*Linia przerywana.* Po starcie środowiska przeglądarka łączy się z edytorem Marimo przez lokalny port. Działający panel nie oznacza, że działa także notatnik.
#chapter("06   /   SYSTEM","Jak działa AgentInk",[Panel WWW i okno desktopowe korzystają z usług huba. Klient terminalowy komunikuje się z nim lokalnie. Żaden z tych klientów nie powinien sam zapisywać indeksu DuckDB.])
#grid(columns:(1fr,1fr,1fr),gutter:6pt,node([Desktop • WebView]),node([Przeglądarka]),node([Terminal • agentink-cli]),node([HTTP i SSE]),node([HTTP i SSE]),node([Lokalne IPC]))
#down
#node([agentink-service   /   API, obsługa poleceń i zdarzenia],dark:true)
#down
#grid(columns:(1fr,1fr,1fr),gutter:6pt,node([Historia JSONL]),node([Repozytoria i pliki]),node([Integracje agentów]))
#down
#node([Projekcje i zapytania   /   osadzony indeks DuckDB])
== Co się dzieje po zatwierdzeniu decyzji
+ Agent przekazuje pytanie za pośrednictwem `agentink-cli ask`. Hub zapisuje zdarzenie i udostępnia pytanie w Inbox.
+ Panel wysyła odpowiedź do API. Hub aktualizuje stan, a strumień SSE informuje otwarte widoki o zmianie.
+ Jeśli działa odpowiednia integracja, oddzielny mechanizm przekazuje odpowiedź do sesji agenta. Później decyzja może zasilić analizę Knowledge.
== Gdzie szukać w kodzie
#rows([`cmd/agentink-service`, `cmd/agentink-cli`],[Start usługi oraz obsługa poleceń użytkownika i agentów.],[`internal/app`],[Łączenie usług, magazynów danych i integracji.],[`internal/web`],[Panel osadzony w aplikacji, zasoby, widoki i komunikacja z API.],[`internal/platform`],[Konfiguracja, transport, magazyny i indeks.])
#chapter("06   /   SYSTEM","Uruchomienie i instalacja",[Najpierw wybierz sposób uruchomienia. Ten sam komputer może mieć kilka niezależnych katalogów danych. Instalacja pakietu nie scala ich zawartości.])
== Linux — wybór wariantu
#rows([Web użytkownika],[Instalator archiwum lub Web AppImage uruchamia usługę użytkownika. Wybierz, jeśli projekty znajdują się w Twoim katalogu domowym.],[Web DEB],[Uruchamia usługę systemową z własną tożsamością. Ochrona katalogów domowych może uniemożliwić odczyt prywatnego repozytorium.],[Desktop Tauri],[Okno korzysta z systemowego WebView i lokalnego procesu huba. Linux wymaga rodziny GTK 3 i WebKitGTK 4.1.],[Wails i GPUI],[Warianty rozwojowe. Wails korzysta z GTK 4 i WebKitGTK 6.0. GPUI wymaga m.in. Vulkan, a eksperymentalny WebView również X11 lub XWayland.])
== Terminal — czynności kontrolne
#rows([`agentink-cli project list`],[Wyświetla projekty widoczne dla huba osiągalnego przez użyte gniazdo.],[`agentink-cli project add`],[Po nazwie polecenia podaj ścieżkę repozytorium. Operacja rejestruje projekt.],[`just build`],[Budowanie narzędzi Go z repozytorium. DuckDB wymaga CGO i kompilatora C.],[`just packages`],[Budowanie pakietów dystrybucyjnych. To zadanie dla osoby przygotowującej wydanie.])
#tip([Port nie identyfikuje profilu],[Domyślny Web słucha na 127.0.0.1:11975. Desktop może używać portu przydzielonego przy starcie. Nie kieruj CLI do przypadkowej usługi tylko dlatego, że odpowiada na HTTP.])
Na macOS Tauri używa WKWebView, na Windows WebView2. Nie jest to potwierdzenie gotowości pakietów na tych platformach. Szczegóły wydań i wymagań zawiera nota `installers.md`.
#chapter("06   /   SYSTEM","Dane i kopie zapasowe",[Najpierw odczytaj Settings → About → Data directory. Poniżej znajdują się domyślne ścieżki Linuksa, a nie wynik inspekcji Twojego profilu.])
#rows([Bezpośredni agentink-service],[`~/.local/share/agentink`],[Tauri],[`~/.local/share/com.aispiritlabs.agentink/hub/data`],[Wails / GPUI],[W ścieżce Tauri dodaj `.wails` albo `.gpui` po `agentink`, przed `/hub/data`.],[Web użytkownika],[`~/.local/state/agentink-web`],[Web DEB],[`/var/lib/agentink-web`],[Ręczna usługa],[`/var/lib/agentink`])
Zmienne XDG mogą zmienić katalogi bazowe. Przy starcie bezpośrednim `--data` i `--socket` mają pierwszeństwo nad odpowiednimi zmiennymi środowiskowymi. Tryb `--preview` jest tymczasowy.
== Co zachować
#path([Zatrzymaj zapis],[Skopiuj profil i repozytoria],[Sprawdź odtworzenie])
+ Zatrzymaj właściwy hub. Zabezpiecz cały trwały profil, w tym `projects/<slug>/events.jsonl`, załączniki, aktywność, wiedzę, instrukcje i raporty. Nie przenoś aktywnych gniazd ani blokad.
+ Osobno zachowaj repozytoria, pliki planów i specyfikacji, zewnętrzną konfigurację oraz importy. Chroń kopię jak dane poufne.
+ Odtwórz kopię w odizolowanym środowisku. Porównaj projekty, decyzje i załączniki. Nie otwieraj jednego katalogu do zapisu z dwóch instancji.
#tip([DuckDB to nie kopia],[`hub.duckdb` jest odtwarzalnym indeksem. Sam plik nie wystarczy do odzyskania pracy. Również sam dziennik zdarzeń nie zastąpi załączników.])
#chapter("06   /   SYSTEM","Integracje i granice dostępu",[Trzy osobne pytania: kto może wykonać operację, gdzie działa program i jakie dane otrzyma zewnętrzny dostawca?])
== Scout i środowisko wykonawcze
#path([Plan oraz pliki robocze],[OpenShell i Python],[Notatnik Marimo])
Opcjonalne laboratorium wymaga osobnych narzędzi. Przygotowanie plików nie oznacza, że środowisko już działa. Sprawdź stan wyprawy i dostępność notatnika. Jeśli OpenShell nie jest zainstalowany, nie zakładaj, że eksperyment wykona się w izolacji. Nie zastępuj jej uruchomieniem obcego kodu na hoście.

Przed zatrzymaniem laboratorium zachowaj potrzebne wyniki. Zamknięcie karty przeglądarki nie potwierdza zatrzymania usługi. Szczegółowy opis cyklu życia zawiera opracowanie `scout-sandbox-lifecycle.md`.
== Sekrety i dostęp
#rows([Dzisiaj],[`steward.json` oraz `scout-equipment.json` mogą zawierać poświadczenia. Nie dołączaj ich do zgłoszeń, promptów ani repozytorium.],[Usługa systemowa],[Odrębna tożsamość procesu nie zapewnia automatycznie osobnych kont dla odwiedzających panel. Nie udostępniaj panelu publicznie na tej podstawie.],[Kierunek: Defne],[Projekt zakłada oddzielny sejf i wykonywanie dozwolonych operacji bez ujawniania hasła agentowi. Nie zakładaj, że istniejące klucze zostały już przeniesione.])
== Co jest jeszcze propozycją
Nazwane profile użytkownika opisane w ADR 0043, współdzielenie huba między klientami i odrębny wariant Server należy odróżnić od bieżących ścieżek instalacji. Podobnie projekt uruchomienia w Kubernetes nie jest instrukcją wystawienia bieżącego panelu do sieci.
#let clirows(..items) = {
  set text(10pt)
  show raw: set text(font:"Fira Mono",size:8.6pt,hyphenate:false)
  table(columns:(45%,55%),stroke:none,inset:7pt,fill:(x,y)=>if x==0 {navy} else if calc.even(y) {mist} else {rgb("#f5f8fa")},..items.pos().enumerate().map(((i,v))=>if calc.even(i) {text(font:"Fira Mono",size:8.6pt,fill:white,v)} else {v}))
}
#chapter("07   /   TERMINAL","agentink-cli — klient napisany w Go",[Program agentink-cli wysyła polecenia do lokalnego huba agentink-service. To klient, nie drugi serwer. Nie otwiera bezpośrednio pliku DuckDB.])
#path([Terminal • agentink-cli],[Gniazdo Unix],[Hub • agentink-service])
== Pierwsze sprawdzenie
#clirows([`agentink-cli help`],[Wyświetl wbudowany wykaz poleceń. Działają również -h oraz `--help`.],[`agentink-cli version`],[Sprawdź wersję klienta. Nie jest to test połączenia z hubem.],[`agentink-cli status`],[Sprawdź dostępność usługi i liczbę projektów oraz pytań.],[`agentink-cli project list`],[Porównaj listę repozytoriów z widokiem World Map.],[`agentink-cli --json inbox`],[Pobierz otwarte pytania w postaci JSON do dalszego przetwarzania.])
== Flagi globalne
Przed nazwą polecenia można wskazać `--socket PATH` (gniazdo wybranej instancji), `--json` (wynik maszynowy dla obsługujących go komend) i `--timeout 30s` (limit czasu). Nie myl limitu wykonania z `--wait`, czyli oczekiwaniem na decyzję właściciela.

Przykład dla usługi Web użytkownika na Linuksie:

`agentink-cli --socket "$XDG_RUNTIME_DIR/agentink-web/agentink-service.sock" status`
== Kody zakończenia
#rows([0   /   1],[Sukces lub błąd wykonania. Adapter hook ma osobną regułę opisaną dalej.],[2   /   3],[Błędne wywołanie lub niedostępność huba, w tym przekroczenie limitu żądania.],[4],[Nie ma jeszcze odpowiedzi. Zachowaj identyfikator pytania zamiast tworzyć duplikat.])
#tip([Notacja],[W kolejnych tabelach P oznacza identyfikator projektu, ID — identyfikator obiektu w danym wierszu. Zastąp je własnymi wartościami. Znak - zamiast pliku oznacza standardowe wejście tam, gdzie jest obsługiwane.])
#chapter("07   /   TERMINAL","Projekty, plany i specyfikacje",[Przykład: projekt ma identyfikator faktury. Zacznij od listy planów i sprawdź pierwszy niezamknięty element. Nie zmieniaj etapu, dopóki nie sprawdzisz karty.])
== Odczyt • Plans i Board
#clirows([`agentink-cli plan ls --project faktury`],[Wyświetl plany i postęp pracy.],[`agentink-cli plan next PLAN --project P`],[Znajdź pierwszy niezamknięty element kolejki wskazanego planu.],[`agentink-cli spec ls --project P`],[Wyświetl karty. Filtry: `--plan`, `--column`, `--area`. Opcja `--all` rozszerza listę.],[`agentink-cli spec show ID --full`],[Przeczytaj całą specyfikację. Bez `--full` wynik jest skrócony.])
== Zapis • zmiany w projekcie
#clirows([`agentink-cli project add . --slug faktury`],[Zarejestruj bieżące repozytorium. Możesz doprecyzować `--name`, `--specs-dir`, `--type`, `--place` i `--orchestrator`.],[`agentink-cli spec new PLIK --project P`],[Zarejestruj istniejący plik specyfikacji. To nie jest generator treści.],[`agentink-cli spec move ID ETAP`],[Przenieś kartę. Dodaj `--status` i `--note`, aby opisać stan i przyczynę zmiany.],[`agentink-cli spec level ID high --note "Jan: ryzyko migracji"`],[Zmień poziom na light, medium lub high. Uzasadnienie jest wymagane.],[`agentink-cli spec log ID "Testy gotowe"`],[Dopisz jeden wiersz do dziennika bez zmiany etapu.])
== Synchronizacja instrukcji agentów
`agentink-cli spec sync --project faktury --dry-run` pokazuje planowane operacje. Sprawdź katalog docelowy i wybrane narzędzia przed usunięciem `--dry-run`. Do wskazania katalogu zamiast projektu służy `--dir`.
#chapter("07   /   TERMINAL","Pytania i praca z agentem",[Polecenie answer odczytuje decyzję właściciela. Nie wysyła odpowiedzi w jego imieniu. Podobnie resume pokazuje stan sesji, a reopen ponownie ją otwiera.])
== Inbox • cykl pytania
#clirows([`agentink-cli ask pytanie.json --project P`],[Wyślij przygotowane pytanie i zachowaj zwrócony identyfikator. Zamiast nazwy pliku można podać `-`.],[`agentink-cli inbox --project P`],[Wyświetl otwarte pytania tego projektu.],[`agentink-cli answer ID --wait 5m`],[Poczekaj do pięciu minut na odpowiedź. Bez `--wait` sprawdź bieżący stan.],[`agentink-cli withdraw ID --reason "Duplikat"`],[Wycofaj nieaktualne pytanie ze skrzynki.])
== Missions • podgląd i sterowanie
Zajęty folder oznacza kolejkę także po restarcie. Przy `mission launch` dodaj `--worktree`, aby pracować na osobnej gałęzi (poza misjami prowadzącymi specyfikację). `--share-folder` przy `launch` lub `reopen` pozwala współdzielić pliki.

#clirows([`agentink-cli mission ls --limit 10`],[Ogranicz liczbę wyników. Opcjonalnie dodaj `--project` lub `--status`.],[`agentink-cli mission preview --project P "Sprawdź CSV"`],[Przejrzyj przygotowaną misję bez jej uruchamiania.],[`agentink-cli mission launch --project P "Sprawdź CSV"`],[Uruchom pracę. Zależnie od konfiguracji agent może zmieniać pliki i korzystać z płatnego modelu.],[`agentink-cli mission show ID --after 12`],[Pokaż aktywność po wskazanej pozycji. Dla pełnej osi pomiń `--after`.],[`agentink-cli mission resume ID`],[Odczytaj kontekst przerwanej pracy i stan pytań.],[`agentink-cli mission reopen ID`],[Otwórz ponownie zakończoną misję w Rex.],[`agentink-cli mission send ID "Dodaj test"`],[Przekaż wiadomość działającemu agentowi.],[`agentink-cli mission focus ID`],[Przejdź do panelu sesji w Rex.],[`agentink-cli mission stop ID`],[Zatrzymaj sesję. Nie cofa to zmian w repozytorium.])
#chapter("07   /   TERMINAL","Wyprawy i graf decyzji",[Scout prowadzi badanie. Knowledge analizuje zebraną wiedzę. Zapis raportu wyprawy i wygenerowanie raportu biznesowego to różne operacje.])
== Scout • od tematu do raportu
#clirows([`agentink-cli scout equipment`],[Sprawdź skonfigurowane narzędzia.],[`agentink-cli scout ls --project P`],[Znajdź identyfikator wyprawy.],[`agentink-cli scout show ID`],[Odczytaj stan oraz identyfikatory etapów.],[`agentink-cli scout new "Formaty CSV"`],[Utwórz wyprawę. Flaga `--auto-start` pomija ręczną decyzję o starcie.],[`agentink-cli scout launch ID`],[Uruchom wybraną wyprawę w Rex.],[`agentink-cli scout step ID ETAP --status S`],[Zmień stan etapu. Możesz dodać liczbę źródeł przez `--sources` i notatkę przez `--note`.],[`agentink-cli scout note ID "Wynik próby"`],[Dodaj obserwację do dziennika.],[`agentink-cli scout ask ID --title "Który format?"`],[Zadaj pytanie w kontekście wyprawy.],[`agentink-cli scout report ID --file wynik.md`],[Zapisz gotowy raport z pliku Markdown.],[`agentink-cli scout stop ID`],[Zatrzymaj aktywną wyprawę.])
*Laboratorium:* `agentink-cli scout sandbox show ID` pokazuje stan. `agentink-cli scout sandbox init ID` inicjuje konfigurację; dostępne są opcje `--port` i `--arxiv`. To nie jest test dostępności notatnika.
== Knowledge • analiza i eksport
#clirows([`agentink-cli graph status`],[Odczytaj stan grafu.],[`agentink-cli graph enrich`],[Uruchom wzbogacanie danych. Sprawdź konfigurację modelu i koszty.],[`agentink-cli graph install`],[Zleć instalację rozszerzenia DuckPGQ.],[`agentink-cli report --project P`],[Wygeneruj raport. `--from-ref` wskazuje początek porównania Git, a `--save` zapisuje wynik.])
#chapter("07   /   TERMINAL","Mapa, urządzenia i integracje",[Edycja mapy zmienia układ projektu. Instalacja hooków zmienia konfigurację narzędzi agenta. W obu przypadkach najpierw sprawdź projekt docelowy.])
== Village • układ miasta
#clirows([`agentink-cli village show --project P`],[Odczytaj układ. Przy zmianach również możesz wskazać `--project` P.],[`agentink-cli village set mapa.json`],[Zastosuj układ z pliku lub użyj - dla standardowego wejścia.],[`agentink-cli village generate --project P`],[Wygeneruj układ. Opcje obejmują `--theme`, `--style`, `--seed` i `--sync-workflow`.],[`agentink-cli village add-building --type T --x 2 --y 3`],[Dodaj budynek typu T. Powiąż go z etapem przez `--stage`.],[`agentink-cli village move-building ID --x 4 --y 5`],[Przesuń wskazany budynek.],[`agentink-cli village remove-building ID`],[Usuń budynek z układu.],[`agentink-cli village road add 2,3 2,4`],[Dodaj drogę. Zamień add na remove, aby usunąć wskazane pola.],[`agentink-cli village reset --project P`],[Zresetuj układ wybranego projektu.])
== Urządzenia i połączenia z agentami
#clirows([`agentink-cli device list`],[Wyświetl urządzenia.],[`agentink-cli device add NAZWA --project P`],[Dodaj urządzenie. `--profile` określa model czytnika, nie profil agenta.],[`agentink-cli device revoke NAZWA`],[Cofnij dostęp urządzenia.],[`agentink-cli hook install --claude --dry-run`],[Sprawdź plan instalacji hooków. Dostępne są także `--agy` i `--pi`.],[`agentink-cli mcp config`],[Wyświetl konfigurację klienta MCP. Samo agentink-cli mcp uruchamia serwer przez standardowe wejście i wyjście.])
#tip([Adapter hook],[`agentink-cli hook claude`, `agentink-cli hook agy` i `agentink-cli hook pi` przyjmują dane od narzędzia przez standardowe wejście. Kod 0 nie potwierdza zapisu aktywności. Sprawdź oś misji.])
== Maszyny zdalne (host)
Agenci mogą działać na wynajętej maszynie (VPS), a hub zostaje lokalnie (ADR 0022, INK-19). Maszyna łączy się z hubem przez tunel SSH, a wynik wraca jako gałąź w repozytorium. Funkcja ma status propozycji i jest w trakcie wdrażania.
#clirows([`agentink-cli host add NAZWA --project P --ssh user@host`],[Zarejestruj maszynę. Polecenie wypisuje jednorazowy kod.],[`agentink-cli host ls`],[Pokaż maszyny i to, czy da się z nimi połączyć.],[`agentink-cli host allow NAZWA P`],[Pozwól maszynie widzieć kolejny projekt.],[`agentink-cli host revoke NAZWA --stop`],[Cofnij dostęp. `--stop` kończy też jej działające misje.],[`agentink-cli host join --hub 127.0.0.1:PORT --code KOD`],[Na maszynie: wymień kod na token.],[`agentink-cli host run --limit N`],[Na maszynie: utrzymuj łącze z hubem, najwyżej N misji naraz (domyślnie 2).],[`agentink-cli host status`],[Na maszynie: stan łącza oraz to, co czeka na hub.])
Hub musi nasłuchiwać dla maszyn: uruchom go z `--host-listen 127.0.0.1:PORT`.
#chapter("08   /   WSPARCIE","Diagnostyka według objawu",[Najpierw ustal projekt, instancję huba i ostatnią zakończoną czynność. Nie zaczynaj od kasowania bazy ani ponownej instalacji.])
#rows([Brak projektów],[Sprawdź filtr Project, potem About → Data directory. Porównaj wariant Web i Desktop. Sprawdź, czy poprzednio użyto podglądu.],[CLI nie widzi panelu],[Porównaj gniazdo klienta i huba. Bezpośredni hub i usługa Web używają innych ścieżek. Sam działający adres HTTP nie wystarcza.],[Projekt niedostępny],[Sprawdź, czy ścieżka istnieje w środowisku usługi. Web DEB może nie widzieć katalogu domowego. Nie wyłączaj ochrony całego systemu.],[Brak karty],[Sprawdź tryb misji, projekt, filtry, archiwum i katalog specyfikacji. Misja jednorazowa nie musi pojawić się na Board.],[Agent czeka],[Otwórz Inbox → Open i Missions → Needs Approval. Zgoda narzędziowa i odpowiedź na pytanie to dwie różne operacje.],[Model nie odpowiada],[Sprawdź aktywnego dostawcę, zapis karty, adres lub program CLI. Zweryfikuj tryb offline i użyj testu połączenia.],[Pusty graf],[Poszerz zakres i źródła, sprawdź obecność decyzji, uruchom Update Graph. Wypróbuj tryb heurystyczny.],[Brak notatnika],[Sprawdź, czy wyprawa miała włączone laboratorium, czy OpenShell działa i czy port Marimo jest dostępny.])
#tip([Co dołączyć do zgłoszenia],[Wersję, system, sposób instalacji, nazwę widoku, kroki i oczekiwany wynik. Usuń klucze, tokeny, prywatne ścieżki oraz dane klientów z logów i zrzutów.])
#chapter("08   /   WSPARCIE","Źródła i zakres weryfikacji",[Wydanie opisuje lokalne drzewo develop z 23 grudnia 2026 r., commit `1a551b6`. Wersja zainstalowana z wcześniejszego pakietu może mieć inne menu.])
== Jak sprawdzić opis funkcji
Ścieżki poniżej są względne wobec repozytorium. Dla panelu punktem wyjścia jest `internal/web/assets/`.
#rows([Menu i formularze],[`index.html`, `app.js`, `app/mission-dialog.js`, `app/question-dialog.js`],[Ustawienia],[`settings/registry.js`, `app/settings.js`, `steward.js`],[Miasta i kampanie],[`app/world-map.js`, `app/village.js`, `app/campaigns-view.js`, `worlds/`],[Przegląd pracy],[`missions.js`, `mission-changes.js`, `code-review.js`, `app/kanban-plans.js`],[Badania i wiedza],[`scout.js`, `scout-marimo.js`, `knowledge.js`, `app/orders.js`])
== Materiały techniczne
- `docs/architecture/` — światy, mapa, kampanie, bezpieczeństwo, instalatory, profile, modele i mechanizmy uruchamiania agentów.
- Archiwum notatek badawczych (`docs/research/archive/`) usunięto z drzewa w commicie 0d31b22. Treść jest w historii git; najważniejsze wnioski zebrano w dokumentacji technicznej.
- `docs/technical/agentink-technical-documentation.pdf` — globalna dokumentacja techniczna (część polska i angielska). Zawiera też rejestr decyzji, konfigurację i szersze omówienie badań nad modelami.
== Granice weryfikacji
Podstawą są źródła panelu i dokumentacja projektu, nie pełny test działającego środowiska. Nie weryfikowano dostawców płatnych, połączeń z agentami, instalacji na innych systemach ani pracy klastra. Dostępność opcji zależy od wersji, uprawnień i uruchomionych usług.
