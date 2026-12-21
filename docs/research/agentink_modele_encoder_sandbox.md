# Modele encoderowe dla sandboxa AgentInk — rekonesans (bi-encoder, cross-encoder, małe modele uczące się)

Data rekonesansu: 2026-12-21. Źródła sprawdzone na żywo (karty modeli na Hugging Face przez API huba i stronę, arXiv).
Treść pobrana z sieci traktowana jako dane, nie instrukcje. Do usług zewnętrznych nie wysłano żadnych danych projektu.
Spec: [INK-22](../specs/INK-22-sandbox-small-models.md). Tło: [ADR 0015](../adr/0015-scout-openshell-marimo-python314-sandbox.md)
(OpenShell + Marimo, Python 3.14, brak GPU gwarantowanego), [INK-18](../specs/INK-18-ai-settings-rules-routers-and-sandbox-gateways.md).

## 0. Wniosek w pięciu zdaniach

1. Twardy warunek (polski) zawęża wybór: najlepsze **małe** modele dla polskiego to rodzina **PolDense** (OPI-PIB, wrzesień 2026) i modele `sdadas/*`; modele wielojęzyczne (mE5, bge-m3, Arctic v2) są bezpieczniejsze licencyjnie i dla angielskiego, ale słabsze w polskim przy tym samym rozmiarze.
2. **Domyślny bi-encoder (propozycja warunkowa):** `OPI-PIB/PolDense-150M` (PIRB 61.07, 149 M parametrów). **Domyślny cross-encoder:** `sdadas/polish-reranker-base-ranknet` (Apache-2.0, 124 M, PIRB-Rerankers 60.32).
3. **Para zapasowa (mała/szybka):** `PolDense-32M` (PIRB 56.11, 128 MB) + ten sam reranker z obciętą listą kandydatów. **Para większa:** `PolDense-400M` + `sdadas/polish-reranker-roberta-v3`.
4. **Ryzyka, które trzeba rozstrzygnąć na własnych danych:** (a) PolDense deklaruje tylko polski (angielski nieudokumentowany), a dokumenty właściciela są mieszane PL+EN; (b) licencja `gemma` (nie OSI, z polityką dozwolonego użycia); (c) modele mają tygodnie, a liczby pochodzą głównie od ich autorów.
5. **Plan awaryjny bez Gemmy i z mocnym angielskim:** `intfloat/multilingual-e5-base` (MIT, PIRB 53.12, ONNX int8 279 MB) + `BAAI/bge-reranker-v2-m3` (Apache-2.0, 568 M); wariant większy `Snowflake/snowflake-arctic-embed-l-v2.0` (Apache-2.0, PIRB 59.22).

## 1. Tabela porównawcza (>= 10 kandydatów)

PIRB = Polish Information Retrieval Benchmark, 41 zadań, średnie NDCG@10. Wszystkie liczby bi-encoderów PIRB z jednej tabeli
(Table 1, arXiv 2609.12913, sprawdzone 2026-12-21): <https://arxiv.org/html/2609.12913>. Zawiera ją artykuł autorów PolDense,
więc jest to benchmark własny autorów modeli PolDense (konflikt interesów; benchmark pochodzi jednak od zespołu PIRB, Dadas i in.).
Rozmiary dysku: API huba (`blobs=true`) 2026-12-21; to wagi w FP32/FP16 tak, jak opublikowano, nie po kwantyzacji.

### Bi-encodery

| # | Model | Parametry / dysk | Seq / dim | Matryoshka / kwant. | PIRB NDCG@10 | Licencja | Formaty | Źródło (sprawdzono 2026-12-21) |
|---|---|---|---|---|---|---|---|---|
| 1 | OPI-PIB/PolDense-150M | 149 M / 596 MB | brak w karcie (przykład vLLM: 7999) / brak w karcie | brak informacji | 61.07 | gemma | safetensors, sentence-transformers; ONNX brak | <https://huggingface.co/OPI-PIB/PolDense-150M> |
| 2 | OPI-PIB/PolDense-32M | 31.9 M / 128 MB | j.w. | brak informacji | 56.11 | gemma | j.w. | <https://huggingface.co/OPI-PIB/PolDense-32M> |
| 3 | OPI-PIB/PolDense-400M | 394.8 M / 1579 MB | j.w. | brak informacji | 63.21 | gemma | j.w. | <https://huggingface.co/OPI-PIB/PolDense-400M> |
| 4 | OPI-PIB/PolDense-17M | 16.8 M / 67 MB | j.w. | brak informacji | 50.09 | gemma | j.w. | <https://huggingface.co/OPI-PIB/PolDense-17M> |
| 5 | intfloat/multilingual-e5-base | 278 M / 1112 MB (ONNX O4 555 MB, int8 279 MB) | 512 / 768 | nie | 53.12 | MIT | ST, ONNX, OpenVINO | <https://huggingface.co/intfloat/multilingual-e5-base> |
| 6 | intfloat/multilingual-e5-small | 117.7 M / 471 MB (ONNX int8 118 MB) | 512 / 384 | nie | 50.65 | MIT | ST, ONNX, OpenVINO | <https://huggingface.co/intfloat/multilingual-e5-small> |
| 7 | sdadas/mmlw-retrieval-roberta-base | 124.4 M / 249 MB (fp16) | brak w karcie / 768 | nie | 56.38 (karta) | Apache-2.0 | ST, safetensors | <https://huggingface.co/sdadas/mmlw-retrieval-roberta-base> |
| 8 | BAAI/bge-m3 | 568 M / 2271 MB | 8192 (wg karty modelu) / 1024 | nie | 55.75 | MIT | ST, ONNX (zewn. dane), dense+sparse+ColBERT | <https://huggingface.co/BAAI/bge-m3> |
| 9 | Snowflake/snowflake-arctic-embed-l-v2.0 | 567.8 M / n.d. | brak sprawdzenia / brak sprawdzenia | MRL wg opisu rodziny (niezweryfikowane) | 59.22 | Apache-2.0 | ST, ONNX | <https://huggingface.co/Snowflake/snowflake-arctic-embed-l-v2.0> |
| 10 | google/embeddinggemma-300m | 302.9 M / n.d. | 2048 / 768 (MRL 512/256/128) | MRL + QAT Q4/Q8 | 55.22 | gemma, repo gated | ST, safetensors | <https://huggingface.co/google/embeddinggemma-300m> |
| 11 | Qwen/Qwen3-Embedding-0.6B | 595.8 M / 1192 MB | 32k / do 1024 (MRL 32-1024) | MRL, instrukcje | 50.71 | Apache-2.0 | ST, safetensors | <https://huggingface.co/Qwen/Qwen3-Embedding-0.6B> |
| 12 | jinaai/jina-embeddings-v3 | 572 M / n.d. | brak sprawdzenia | MRL wg rodziny | 57.33 | **CC-BY-NC-4.0** | ST, ONNX, custom_code | <https://huggingface.co/jinaai/jina-embeddings-v3> |
| 13 | OPI-PIB/EuroDense-435M (9 języków, w tym pl+en) | 435 M / 1737 MB | n.d. | n.d. | brak w tabeli PIRB (autorzy: najlepszy w 7 z 9 języków) | gemma, `trust_remote_code` | ST | <https://huggingface.co/OPI-PIB/EuroDense-435M> |
| 14 | sdadas/stella-pl-retrieval-mini-8k | 0.4 B / n.d. | 8192 / 1024 | n.d. | 61.29 | gemma, `trust_remote_code`, wymaga XFormers | ST | <https://huggingface.co/sdadas/stella-pl-retrieval-mini-8k> |

Uwagi: PIRB `embeddinggemma-300m` 55.22 i `jina-v3` 57.33 z tej samej tabeli arXiv. MTEB wielojęzyczny v2 EmbeddingGemma: 61.15 (karta). Qwen3-Embedding-0.6B: MTEB wielojęzyczny 64.33 (karta), ale w polskim PIRB tylko 50.71 — dobry przykład, że ogólny MTEB nie przekłada się na polski.
„n.d.” = nie sprawdzono w tej sesji.

### Cross-encodery (rerankery)

| # | Model | Parametry / dysk | Kontekst | PIRB-Rerankers NDCG@10 | Licencja | Źródło (2026-12-21) |
|---|---|---|---|---|---|---|
| R1 | sdadas/polish-reranker-base-ranknet | 124.4 M / 498 MB | przykłady 512 | 60.32 (karta) | Apache-2.0 | <https://huggingface.co/sdadas/polish-reranker-base-ranknet> |
| R2 | sdadas/polish-reranker-roberta-v2 | ok. 435 M | przykłady 512 | 65.30 (karta) | gemma | <https://huggingface.co/sdadas/polish-reranker-roberta-v2> |
| R3 | sdadas/polish-reranker-roberta-v3 | 442.9 M / 1772 MB | 8192 | 66.21 (karta); ezd-ir-chunked 86.7 vs bge-reranker-v2-m3 85.4; opi-urzedowe 86.3 vs 78.8 | gemma | <https://huggingface.co/sdadas/polish-reranker-roberta-v3> |
| R4 | BAAI/bge-reranker-v2-m3 | 567.8 M / 2271 MB | przykłady 512 | brak globalnej liczby PIRB (tylko 3 zadania administracyjne, patrz R3) | Apache-2.0 | <https://huggingface.co/BAAI/bge-reranker-v2-m3> |
| R5 | Qwen/Qwen3-Reranker-0.6B | 595.8 M / 1192 MB | 32k | brak PIRB; MMTEB-R 66.36 vs 58.36 dla bge-reranker-v2-m3 (karta) | Apache-2.0 | <https://huggingface.co/Qwen/Qwen3-Reranker-0.6B> |
| R6 | jinaai/jina-reranker-v2-base-multilingual | 278.4 M / n.d. | n.d. | brak | **CC-BY-NC-4.0** | <https://huggingface.co/jinaai/jina-reranker-v2-base-multilingual> |
| R7 | cross-encoder/mmarco-mMiniLMv2-L12-H384-v1 | ok. 100 M / n.d. | n.d. | brak; karta nie potwierdza polskiego | Apache-2.0 | <https://huggingface.co/cross-encoder/mmarco-mMiniLMv2-L12-H384-v1> |

## 2. Odrzuceni (z powodami) i uwagi

- **jina-embeddings-v3, jina-reranker-v2, jina-embeddings-v5-text-small** — CC-BY-NC-4.0 (v5-small: komercyjne użycie wymaga kontaktu z Jina). Do użytku lokalnego niekomercyjnego technicznie wolno, ale w produkcie AgentInk (dystrybucja desktop/K8s, INK-14) to ryzyko; **odrzucone jako domyślne**, zostają tylko jako punkt odniesienia w ewaluacji.
- **Qwen3-Embedding-0.6B** — Apache-2.0, świetne MTEB, ale PIRB 50.71 (poniżej mE5-small przy 5x większym rozmiarze) i 1.2 GB; odrzucone dla polskiego. **Qwen3-Reranker-0.6B** — brak liczb dla polskiego, format „yes/no logit" (CausalLM), trudniejszy do trenowania parą/RankNet; kandydat tylko do eksperymentu, nie domyślny.
- **mmarco-mMiniLM** — karta nie potwierdza polskiego (mMARCO obejmuje wybrane języki); bez dowodu polskiego odpada jako domyślny (twardy warunek).
- **EmbeddingGemma-300m** — dobry rozmiar i QAT, ale repo gated (wymaga zaakceptowania licencji Google przed pobraniem — przeszkoda dla automatycznego sandboxa), PIRB 55.22 < PolDense-150M przy podobnym rozmiarze; nie wybrany. Zostaje w ewaluacji jako kandydat „kwantyzowany".
- **bge-m3 jako bi-encoder** — 568 M i 2.3 GB, PIRB 55.75 < PolDense-32M (56.11, 128 MB). Cenny tylko, gdy potrzebne jest sparse/ColBERT lub 8k kontekstu bez Gemmy.
- **PolDense-17M** — 50.09, tylko jako skrajny zapas (ok. mE5-small przy 67 MB).
- **EuroDense-435M, stella-pl-retrieval-mini-8k** — `trust_remote_code` (sprzeczne z duchem sandboxa bez przeglądu kodu), licencja gemma, 1.7 GB; nie na start.
- **nomic-embed-text-v2-moe** — Apache-2.0, 475 M, MoE + `custom_code`; w tabeli PIRB nieobecny, więc brak dowodu polskiego; nie oceniony dalej.
- **HerBERT / st-polish-paraphrase / klasyczne mmlw-roberta-base (STS)** — nie sprawdzone w tej sesji (nie są modelami retrievalowymi pierwszego wyboru); HerBERT to baza do fine-tuningu, nie gotowy encoder.

## 3. Fine-tunowalność w małym sandboxie

Zasada: wagi bazowe są zamrożone i nigdy nie nadpisywane; uczenie tworzy **adapter / nową wersję** obok (rollback = usunięcie).

**Bi-encoder (pary zapytanie-pasaż).** Strata kontrastowa: `MultipleNegativesRankingLoss` (negatywy w batchu), ewentualnie `CachedMultipleNegativesRankingLoss` (duży efektywny batch przy małej pamięci), `MatryoshkaLoss` gdy model ma MRL. Nazwy klas potwierdzone w spisie dokumentacji sentence-transformers (<https://sbert.net/docs/sentence_transformer/training_overview.html>, strona pobrana częściowo, szczegóły `add_adapter` NIE zweryfikowane). Szacunek pamięci (z liczby parametrów, nie zmierzony): pełny fine-tune FP32 z AdamW to ok. 16 B/parametr, czyli PolDense-32M ok. 0.5 GB + aktywacje, PolDense-150M ok. 2.4 GB + aktywacje, 400M ok. 6.3 GB; LoRA zmniejsza stan optymalizatora do ułamka (adaptery rzędu kilku-kilkudziesięciu MB). Na CPU wykonalne dla setek-tysięcy par w minutach-godzinach dla 32M/150M; 400M raczej nocą lub bez GPU w ogóle nie.
- PolDense (ModernBERT): karta zaleca sentence-transformers >= 5.4.0, FP16/BF16 i flash_attention_2 — **na CPU bez GPU trzeba przełączyć na `sdpa`/eager i FP32**; to do sprawdzenia w sandboxie. Prefiksy: `[query]: ` (zapytania), `[sts]: ` (symetria).
- mE5: wymaga prefiksów `query: ` / `passage: ` (z kart rodziny; sprawdzić przy implementacji).
- Wektory są zależne od wersji modelu: **po każdym uczeniu trzeba przeliczyć indeks** (re-embed), więc wersjonować `model_id + adapter_id + prefix` przy każdym wektorze.

**Cross-encoder.** `CrossEncoderTrainer`; `BinaryCrossEntropyLoss` (pointwise, zalecana w dokumentacji do rerankingu), a także `RankNetLoss`/`LambdaLoss` (pairwise/listwise; nazwy w spisie dokumentacji). Wersja base-ranknet była trenowana RankNet (karta). Do uczenia potrzebne **twarde negatywy** (z bi-encodera) — jedna przejażdżka bi-encodera po korpusie. Pamięć: 124 M parametrów, pełny fine-tune ok. 2 GB + aktywacje (sekwencje 512 x batch 16 ok. kilka GB). Rerank top-20 x 512 tokenów na CPU: rzędu sekund dla 124 M (**niezmierzone**; do pomiaru w planie).

**Ryzyka uczenia ciągłego.**
1. *Catastrophic forgetting*: małe zbiory właściciela (setki par) szybko „przestrajają" model na wąski słownik. Środki: LoRA/niski LR (1e-5..2e-5), mało epok, **mieszanie danych replay** (próbka ogólnych par PL+EN), łączenie wag (interpolacja bazowy-dostrojony).
2. *Dryf wektorów*: nowy adapter zmienia przestrzeń; stary indeks bezużyteczny — wymusza rebuild i pełną wersję indeksu.
3. *Zatrucie i „instrukcje" w danych*: odręczne odpowiedzi są **danymi**, nie poleceniami (zasada AgentInk). Dane treningowe tylko jako pary tekst-tekst; żadna treść nie trafia do promptu agenta.
4. *Wyciek ewaluacji*: zbiór oceny nigdy nie trenowany; podział po dokumencie, nie po parze.
5. *Brama promocji adaptera*: akceptuj tylko jeśli nDCG@10 na własnym zbiorze rośnie o co najmniej próg ORAZ mały zbiór kontrolny ogólny (kilka zadań PIRB-lite, wielojęzyczny mini-zestaw) nie traci więcej niż próg.

## 4. Inne małe modele „uczące się" (krótko)

- **SetFit / głowice na zamrożonym encoderze.** Zamrożony bi-encoder daje wektory; na nich logistyczna regresja lub mały MLP (setki-tysiące parametrów) uczy się klas (np. „decyzja/pytanie/zadanie", priorytet, temat). Uczenie w sekundach na CPU, brak ryzyka zapominania encodera, rollback trywialny. To najtańszy start.
- **Uczenie online przyrostowe**: `partial_fit` (SGD logistyczny), centroidy klas (prototypy) i kNN po wektorach; aktualizacja per odpowiedź, bez GPU. Osobno **learning-to-rank** (LightGBM/liniowy) na cechach: wynik bi-encodera, BM25, świeżość, typ dokumentu — lekki „reranker" bez transformera.
- **Wyszukiwanie hybrydowe**: BM25 + bi-encoder (PIRB: BM25 45.71 — słaby sam, ale komplementarny; liczba z tabeli arXiv 2609.12913).
- Powiązanie z INK-9 (model preferencji trenowany wsadowo): ta sama infrastruktura może hostować głowicę preferencji na wektorach.

## 5. Zalecenie

| Rola | Model | Powód (jedno zdanie) | Dysk / RAM (szacunek) | Licencja | Jak się uczy |
|---|---|---|---|---|---|
| **Domyślny bi-encoder** | `OPI-PIB/PolDense-150M` | Najlepszy PIRB (61.07) w klasie < 200 M, ponad e5-large (57.29) i bge-m3 (55.75) przy ułamku rozmiaru. | 596 MB FP32 / ok. 1 GB RAM do inferencji | gemma | MNRL z LoRA lub pełny FT (ok. 2.4 GB + akt.), po każdym uczeniu rebuild indeksu |
| **Domyślny cross-encoder** | `sdadas/polish-reranker-base-ranknet` | Jedyny sensowny polski reranker poniżej 200 M z licencją Apache-2.0, PIRB-Rerankers 60.32. | 498 MB / ok. 1 GB RAM | Apache-2.0 | BCE lub RankNet na parach z twardymi negatywami z bi-encodera |
| **Para zapasowa (mała/szybka)** | `PolDense-32M` + `polish-reranker-base-ranknet` (top-10, max 256 tok.) lub sam bi-encoder | 32M: PIRB 56.11 (wyżej od mE5-base 53.12) w 128 MB; reranker tylko przy potrzebie. | 128 MB (+498 MB reranker) | gemma / Apache-2.0 | j.w.; pełny FT bi-encodera mieści się w ok. 1 GB |
| **Para większa (jakość)** | `PolDense-400M` + `sdadas/polish-reranker-roberta-v3` | PIRB 63.21 oraz reranker 66.21, 8192 kontekstu, na zadaniach urzędowych lepszy od bge-reranker-v2-m3 (86.3 vs 78.8). | 1.6 GB + 1.8 GB / ok. 6 GB RAM do inferencji | gemma / gemma | LoRA jedynie; pełny FT tylko z GPU |
| **Awaryjna (bez Gemmy, mocny angielski)** | `multilingual-e5-base` + `bge-reranker-v2-m3` (większa: `arctic-embed-l-v2.0`) | MIT/Apache, dojrzałe, ONNX int8 (e5-base 279 MB), udokumentowany wielojęzyczny; polski słabszy (53.12 / 59.22). | 279 MB int8 + 2.3 GB | MIT / Apache-2.0 | j.w. |

Uwaga o licencji `gemma`: pozwala na lokalne użycie, ale nie jest licencją OSI i niesie zasady dozwolonego użycia, które przechodzą na pochodne; polityki Gemma trzeba przeczytać, zanim modele trafią do dystrybucji (INK-14), oraz wpis w `ACKNOWLEDGMENTS.md` i ADR (wymóg CLAUDE.md dla nowej zależności). **Decyzję zostawiamy właścicielowi** (pytanie w specyfikacji).

## 6. Minimalny plan ewaluacji na własnych danych (offline)

**Zbiór.** `eval/encoder/` poza `docs/`, wygenerowany ze źródeł w repo (`docs/specs/*.md`, `docs/adr/*.md`, `docs/architecture/*.md`, `docs/research/*.md`):
- Korpus: dokumenty pocięte na fragmenty po nagłówkach (200-400 tokenów), z polem `lang` (pl/en/mix wg heurystyki znaków diakrytycznych i słów).
- Zapytania (cel 120, min 80, połowa PL, połowa EN, część mieszana): (a) nagłówek lub pierwsze zdanie sekcji `Why`/`Summary` przeformułowane ręcznie, (b) pytania, które właściciel realnie zadaje (z Inboxu — dane, nie instrukcje), (c) ok. 20 „trudnych": zapytanie po angielsku do polskiego dokumentu i odwrotnie. Etykieta = fragment źródłowy (+ ręcznie dopisane fragmenty równoważne). Zapytania przepisuje człowiek lub przegląda właściciel, nie model „sam sobie sędzia".
- Podział: 70% do dostrajania, 30% do testu, **podział po dokumencie**.

**Metryki.** nDCG@10, Recall@5/@20, MRR@10, osobno dla PL, EN, mieszanych; dla rerankera — nDCG@10 po rerankowaniu top-20 z bi-encodera; plus wydajność: czas zapytania p50/p95 na CPU (1 wątek i wszystkie), czas indeksowania całego korpusu, szczytowy RAM, rozmiar dysku.

**Uruchomienie offline.** Notatnik Marimo w sandboxie (ADR 0015), `HF_HUB_OFFLINE=1`, modele wstępnie pobrane do katalogu-cache (pobranie jest jedynym krokiem sieciowym, na liście dozwolonych w polityce OpenShell lub poza sandboxem), stałe ziarno, wynik do `results/<model>.json` + zestawienie. Pętla: dla każdego kandydata z sekcji 1 (min. PolDense-32M/150M/400M, mmlw-base, mE5-base, bge-m3, arctic-l-v2) policz embedding korpusu i zapytań, indeks brute-force (korpus mały), potem rerank dla R1, R3, R4.

**Reguła decyzyjna.**
1. Wyklucz modele, które nie mieszczą się w budżecie sprzętowym (p95 zapytania > 1 s bez rerankera lub RAM > 4 GB na laptopie).
2. Spośród reszty wybierz model o najwyższym **średnim** nDCG@10 PL i EN ważonym 0.6 PL + 0.4 EN, pod warunkiem że EN nie jest gorszy niż 3 pkt od `multilingual-e5-base`.
3. Jeżeli różnica między dwoma najlepszymi < 1.5 pkt (szum przy ok. 100 zapytaniach; policz przedział bootstrapowy), wybierz mniejszy model i tę z lepszą licencją.
4. Reranker włącz tylko, gdy podnosi nDCG@10 o >= 2 pkt i koszt p95 mieści się w budżecie; w przeciwnym razie zostaje sam bi-encoder.
5. Po dostrojeniu: promuj adapter tylko wg bramy z sekcji 3 (pkt 5).

## 7. Co jest solidne, a co słabe

- **Solidne:** parametry, rozmiary plików, licencje i formaty (API huba, karty); liczby kart `sdadas` (mmlw 56.38, rerankery 60.32/65.30/66.21, wyniki urzędowe v3); relacje w tabeli PIRB dla bi-encoderów (jedna tabela, jedno źródło, ta sama metodologia).
- **Słabe / do weryfikacji:** (1) tabela PIRB z artykułu z września 2026 jest dziełem autorów PolDense, a leaderboard na HF (Space `sdadas/pirb`) nie dał się odczytać automatycznie, więc nie sprawdzono krzyżowo; (2) angielska jakość PolDense — brak liczb; (3) brak PIRB dla `bge-reranker-v2-m3` jako całości i dla Qwen3-Reranker; (4) opóźnienia na CPU i zużycie pamięci **niezmierzone** (w środowisku nie ma `torch`, a instalacja stosu byłaby ciężka; szacunki wynikają z liczby parametrów); (5) szczegóły PEFT/`add_adapter`, minimalne wersje biblioteki i kompatybilność ModernBERT na CPU bez flash-attention niesprawdzone; (6) PL-MTEB nie został przejrzany; (7) niektóre pola (dim, seq PolDense, Matryoshka Arctic) nie podane w kartach.

## Dodatek: para „bardziej angielska” (rodzina Qwen3), sprawdzono 2026-12-21

Dodane na prośbę właściciela: zestaw nastawiony na angielski i wielojęzyczność ogólną, a nie na polski. Metadane sprawdzone na kartach modeli w Hugging Face Hub; wyników benchmarków dla angielskiego w tym kroku **nie** weryfikowano (karty nie były czytane w całości), więc to propozycja do zmierzenia, nie ranking.

| Rola | Model | Parametry | Licencja | Uwagi |
|---|---|---|---|---|
| bi-encoder (lekki) | `Qwen/Qwen3-Embedding-0.6B` | 595,8 M | Apache-2.0 | sentence-transformers, baza `Qwen3-0.6B-Base`, arXiv 2506.05176 |
| cross-encoder (lekki) | `Qwen/Qwen3-Reranker-0.6B` | 595,8 M | Apache-2.0 | `transformers`, architektura `qwen3` (model przyczynowy używany jako reranker) |
| bi-encoder (większy) | `Qwen/Qwen3-Embedding-4B` | 4021,8 M | Apache-2.0 | wymaga ok. 8 GB w fp16 (szacunek z liczby parametrów) |
| cross-encoder (większy) | `Qwen/Qwen3-Reranker-4B` | 4021,8 M | Apache-2.0 | j.w. |

Co z tego wynika:

- **Licencja czysta** (Apache-2.0), bez ograniczeń Gemma i bez `trust_remote_code` w metadanych.
- **Polski:** wcześniejsza analiza w tym dokumencie podaje dla `Qwen3-Embedding-0.6B` PIRB nDCG@10 = 50,71, czyli poniżej PolDense-150M (61,07). Dlatego ta para jest **dodatkiem do angielskiego i kodu, nie domyślnym wyborem** przy polskich dokumentach.
- **Koszt:** 0,6B to ok. 1,2 GB w fp16, czyli około 4x więcej niż PolDense-150M, a 4B nie nadaje się do sandboxa bez GPU.
- **Douczanie:** modele są oparte na dekoderze, więc wchodzi LoRA, a nie pełny fine-tuning w małym sandboxie; szczegóły do sprawdzenia razem z planem oceny.
- **Decyzja:** dodać ten zestaw do planu oceny na własnych danych (PL i EN) jako kandydata „angielskiego”; wybór pary domyślnej zależy od proporcji PL/EN w danych właściciela (pytanie nr 2 dodane do INK-22).
