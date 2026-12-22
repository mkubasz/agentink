# Benchmark powłok desktopowych: Tauri vs Wails vs GPUI

Data: 2026-12-19 · maszyna: 8 rdzeni, 62 GB RAM, Linux 7.2, zbudowane z `develop` (38b7ca7 + niezacommitowane `ui/`)
Pliki: `bench.py` (harness, tylko `/proc`, bez wstrzykiwania kodu), `run.log` (każde uruchomienie), `results.json`.

Wszystkie trzy powłoki ładują ten sam panel (`agentink-service` + WebKitGTK), więc porównanie dotyczy **powłoki**, a nie interfejsu. `agentink-service` jest ten sam (118 MB binarium, ~76–80 MB PSS) i jest liczony osobno.

## Metoda
- Własny Xvfb `:197` (1920×1080), `GDK_BACKEND=x11`, tryb `--preview` (tymczasowy profil, losowy port). Nic nie pojawia się na pulpicie.
- Dla każdej powłoki: 1 rozgrzewka (odrzucona) + 5 pomiarów, mediana.
- `t_hub`: od `exec` do nasłuchu `agentink-service`. `t_conn`: do pierwszego połączenia TCP WebView z panelem. `t_settled`: do chwili, gdy procesor całego drzewa zużywa < 0,05 s na sekundę. Pamięć: PSS i RSS drzewa powłoki (bez `agentink-service`) po ustabilizowaniu, procesor z 8 s bezczynności.
- Wersje: Tauri 2 (release, WebKitGTK 4.1 / GTK3), Wails 3.1 (`-tags production`, WebKitGTK 6.0 / GTK4), GPUI Kit + wry (release zbudowany osobno, 7 min 11 s, WebKitGTK 4.1).

## Wyniki (mediana)

| Metryka | Tauri | Wails | GPUI |
|---|---|---|---|
| Rozmiar binarium powłoki | 14,2 MB | 14,0 MB | 40,4 MB |
| `agentink-service` gotowy (s) | 0,29 | 0,23 | 0,24 |
| Pierwsze połączenie WebView (s) | **0,39** | 0,57 | 0,51 |
| Ustabilizowane (s) | 3,69 | **2,76** | **2,71** |
| Pamięć PSS powłoki (MB) | **234** | 318 | 324 |
| Pamięć RSS powłoki (MB) | **435** | 535 | 547 |
| Procesy powłoki | 3 | 8 | 3 |
| Wątki | 91 | 99 | 135 |
| Procesor w bezczynności (%) | 0,5 | 0,6 | **2,9** |
| Zamknięcie po SIGTERM (s) | 0,007 | 0,064 | 0,016 |
| Osierocony `agentink-service` po SIGTERM | **tak** | nie | **tak** |

Rozrzut był mały (np. PSS Tauri 233,7–234,7 MB), więc różnice powyżej kilku procent są realne.

## Wnioski
1. **Tauri** jest najlżejszy: ok. 85 MB mniej pamięci niż Wails i GPUI oraz najszybsze pierwsze połączenie. Najdłużej się „uspokaja" (3,7 s), czyli dłużej dociąża procesor po starcie.
2. **Wails** i **GPUI** są prawie równe pod względem pamięci (318 vs 324 MB) i czasu stabilizacji (2,7 s). Wails ma 8 procesów (WebKit GTK4 rozdziela więcej procesów), GPUI ma 3.
3. **GPUI** wypada najgorzej pod względem procesora w bezczynności (2,9%, 5× więcej niż pozostałe), liczby wątków (135) i rozmiaru binarium (40 MB, prawie 3×). Wymaga też X11/XWayland.
4. **Wails jako jedyny sprząta po SIGTERM:** zatrzymuje `agentink-service`. Przy Tauri i GPUI `agentink-service` został żywy po zabiciu powłoki sygnałem (harness sprzątał go sam). To ważne, bo `agentink-service` jest jedynym pisarzem do `events.jsonl`, a osierocony proces zajmuje port i blokuje kolejny start. Normalne zamknięcie okna może działać inaczej (patrz ograniczenia).
5. **Wniosek dla rankingu „Wails przed GPUI":** potwierdzony na tym teście (podobna pamięć, ale mniejszy procesor w bezczynności, 3× mniejsze binarium, czystsze zamknięcie). Teza „Tauri ma słabą skalowalność" **nie wynika z tych danych**: Tauri jest tu najlżejszy. Skalowalność (duży DOM, wiele misji, długie sesje) nie była mierzona.

## Ograniczenia
- Xvfb renderuje programowo, bez GPU. Bezwzględne czasy i procesor będą inne na prawdziwym ekranie, a ranking może się zmienić tam, gdzie liczy się akceleracja.
- Wymuszone `GDK_BACKEND=x11` dla wszystkich (GPUI go wymaga). Natywny Wayland dla Tauri i Wails nie był mierzony.
- Nie mierzono płynności (przewijanie, zmiana rozmiaru, mapa wioski w Pixi), bo wymaga to symulowanych zdarzeń wejściowych. Pomiar startu kończy się na pierwszym połączeniu WebView, a nie na pierwszym narysowanym kadrze.
- Zamknięcie sprawdzano sygnałem SIGTERM, nie zamknięciem okna (brak menedżera okien na Xvfb).
- Tauri ma inną wersję WebKitGTK (4.1/GTK3) niż Wails (6.0/GTK4), więc różnica w pamięci to także różnica stosu, a nie tylko frameworka.
- Jedna maszyna, 5 powtórzeń na powłokę.

## Powtórzenie
```
DISPLAY=:197 RUNS=5 IDLE=8 python3 bench.py \
  tauri=ui/tauri/target/release/agentink-desktop \
  wails=bin/wails/agentink-wails \
  gpui=<ścieżka>/agentink-gpui   # obok każdego binarium musi leżeć agentink-service
```
Najpierw uruchom własny serwer: `Xvfb :197 -screen 0 1920x1080x24 -nolisten tcp &`.
