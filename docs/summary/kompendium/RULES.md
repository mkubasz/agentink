# Zasady tłumaczenia (EN -> PL), ścisłe

Wejście: plik in-NN.json = obiekt JSON {"0": "tekst", "1": "tekst", ...}. Wyjście: out-NN.json, te same klucze, wartość = przekład. Przetłumacz KAŻDY segment, nie pomijaj kluczy.

1. Znaczniki `[0]`, `[1]`, `[2]`... to zamaskowany kod, nazwy, identyfikatory lub terminy. Zostaw KAŻDY znacznik dokładnie raz, w tej samej postaci i z tym samym numerem. Ustaw go tam, gdzie pasuje do polskiej składni. Nie zmieniaj, nie dodawaj, nie usuwaj, nie renumeruj. Bez spacji w środku (`[1]`, nie `[ 1 ]`).
2. Naturalna, poprawna polszczyzna techniczna, zwięźle, rzeczowo (bezosobowo lub 3. osoba). Bez komentarzy i wyjaśnień, bez skracania i rozwijania treści.
3. Segment bywa nagłówkiem, komórką tabeli, krótką etykietą albo akapitem. Zachowaj jego formę (etykieta zostaje etykietą, bez kropki, jeśli oryginał jej nie ma).
4. Zostaw po angielsku: hub, outbox, sandbox/sandboxes, slice, worktree, daemon, runner, inbox, decider, upcaster, spec flow, world pack, event sourcing, read model, fan-out, dispatch, token, commit, branch, merge, pull request, schema_version, nazwy produktów i narzędzi (AgentInk, Wails, Tauri, GPUI, DuckDB, OpenShell, Obsidian, Kubernetes, Docker, Go, gRPC, SSE, HTTP, API, CLI, JSON, YAML itd.), polecenia, flagi, pliki, ścieżki, identyfikatory (INK-52, ADR 0054), skróty wielkimi literami.
5. Ustalone: "append-only" -> "tylko do dopisywania"; "bounded context" -> "kontekst ograniczony" (mn. "konteksty ograniczone"); "event log" -> "log zdarzeń"; "event store" -> "magazyn zdarzeń"; "mission" -> "misja"; "owner" (właściciel projektu) -> "właściciel"; "spec" jako specyfikacja -> "specyfikacja"; statusy "shipped", "in progress", "designed", "planned", "done", "ready", "draft", "blocked" użyte jako etykiety statusu zostaw po angielsku.
6. Cudzysłowy, nawiasy, myślniki, cyfry, daty, liczby przenieś bez zmian. Nie zamieniaj cudzysłowów w cytacie kodu.
7. Segment będący wyłącznie nazwą własną, identyfikatorem lub kodem możesz przepisać bez zmian.
8. JSON poprawnie uciekany (`\"`, `\n`, `\\`); plik musi się parsować.

Po zapisaniu out-NN.json sprawdź go raz poleceniem (podstaw NN i ścieżkę katalogu paczek):
python3 -c "import json,re;a=json.load(open('IN'));b=json.load(open('OUT'));print(len(a),len(b),sum(1 for k in a if sorted(re.findall(r'\[\d+\]',a[k]))!=sorted(re.findall(r'\[\d+\]',b.get(k,'')))))"
Trzy liczby: segmentów wejściowych, wyjściowych, błędnych znaczników. Jeśli trzecia > 0 albo dwie pierwsze się różnią, popraw i sprawdź ponownie. Odpowiedz jedną linią: "OK <segmentów> <błędnych>".
