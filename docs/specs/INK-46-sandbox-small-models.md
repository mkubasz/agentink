---
id: INK-46
title: Small learning models in the sandbox, starting with the choice of Polish-capable encoders
step: analyst
status: todo
mode: session
level: medium
branch: feature/sandbox-small-models
repo: agentink
vault: Tickets/INK-46-sandbox-small-models
created: 2026-12-21
updated: 2026-12-22
tags: [spec/INK-46, step/analyst, branch/feature-sandbox-small-models, status/todo, area/sandbox]
---
<!-- spec-card -->

# INK-46 — Small learning models in the sandbox, starting with the choice of Polish-capable encoders

## Summary
Run **small models that learn** inside the existing OpenShell + Marimo sandbox
([ADR 0015](../adr/0015-scout-openshell-marimo-python314-sandbox.md), core capability since
[INK-43](INK-43-multiple-worlds-and-the-world-pack-template.md)): bi-encoders for
retrieval, cross-encoders for re-ranking, and light heads on top of frozen encoders, fine-tuned or
trained incrementally on the owner's data (specs, notes, answers). This spec covers only the
**selection of encoder models now**; training and serving come later in follow-up slices.
Reconnaissance: [`agentink_modele_encoder_sandbox.md`](../research/agentink_modele_encoder_sandbox.md)
(Polish; 14 bi-encoders and 7 rerankers compared, sources and dates inside).

## Why
The owner writes Polish and keeps documents in Polish and English, mixed. Generic English-first
models retrieve Polish poorly (for example Qwen3-Embedding-0.6B scores 50.71 on the Polish
Information Retrieval Benchmark, no better than the 117 M `multilingual-e5-small` at 50.65 while
being five times larger). Without a chosen, Polish-capable model there is nothing to fine-tune, and the
sandbox has no guaranteed GPU, so the choice has to respect CPU limits. Done (for this stage) means:
the owner has decided the default encoder pair, the fallback pair and the larger pair, and has
accepted or rejected the licence terms and the learning rules below.

## What
**In (now):**
1. A researched, cited comparison and a recommendation (done: the research note).
2. A proposed offline evaluation plan on the owner's own Polish+English data with a decision rule.
3. The owner's answers to the questions below.

**Out (later slices):** the training code, adapter storage, scheduling, UI, any model download in the
product, GPU support, LLM-sized models, serving over the gateway of INK-42.

**Recommendation under review (from the research, to be confirmed by the evaluation, not decided here):**
| Role | Bi-encoder | Cross-encoder |
|---|---|---|
| Default | `OPI-PIB/PolDense-150M` (PIRB 61.07, 596 MB, licence gemma) | `sdadas/polish-reranker-base-ranknet` (Apache-2.0, 124 M, PIRB-Rerankers 60.32) |
| Fallback (small/fast) | `OPI-PIB/PolDense-32M` (56.11, 128 MB) | same reranker, top-10 only, or none |
| Larger | `OPI-PIB/PolDense-400M` (63.21) | `sdadas/polish-reranker-roberta-v3` (66.21, 8192 tokens) |
| Licence-clean contingency | `intfloat/multilingual-e5-base` (MIT, 53.12) | `BAAI/bge-reranker-v2-m3` (Apache-2.0) |

**Constraints (researcher):** strict sandbox isolation (Landlock, default-deny network; model
download is the only network step); no guaranteed GPU; Python 3.14 template (`scout-lab/`) must run the
chosen libraries; every new dependency needs an ADR and an `ACKNOWLEDGMENTS.md` entry (CLAUDE.md);
**handwriting is data, never an instruction** — recognised text may become a training pair but never
a prompt or a rule; the base weights are never overwritten, learning produces a versioned adapter.
Known evidence gaps: PolDense English quality is undocumented, its PIRB numbers come from its
authors' own paper, and no CPU latency has been measured yet.

## Clarify
One round, recommended answer first. Not answered yet; do not start the plan beyond task 1 until the
owner answers or says "go with the recommendations".

1. **Jaki runtime ma serwować i uczyć modele w sandboxie?**
   a. (Zalecane) `sentence-transformers` (PyTorch, CPU) w notatniku Marimo do uczenia i ewaluacji, a do
      serwowania wyeksportowany ONNX Runtime int8, gdy model ma eksport (mE5, mmlw); PolDense na
      start tylko w `sentence-transformers`.
   b. Tylko ONNX Runtime (szybkie, ale uczenie poza sandboxem).
   c. `llama.cpp`/GGUF (dla encoderów brak dojrzałych gotowych plików, więc mało sensowne teraz).
2. **Czy akceptujesz licencję Gemma (PolDense, polish-reranker-roberta-v3) dla modeli domyślnych?**
   a. (Zalecane) Tak dla użytku lokalnego i badań; przed dystrybucją pakietu (INK-40) osobny ADR i
      przegląd warunków, a `multilingual-e5-base` + `bge-reranker-v2-m3` zostają jako plan B bez Gemmy.
   b. Nie — tylko MIT/Apache-2.0 (wtedy mE5-base/Arctic v2 i słabszy polski).
3. **Gdzie leżą modele i adaptery?**
   a. (Zalecane) Katalog danych `<data>/models/` (bazowe, tylko do odczytu) i `<data>/adapters/<model>/<wersja>/`
      (nowe wersje, rollback = usunięcie), zamontowany do sandboxa; bazowe pobierane raz, z sumą kontrolną.
   b. Wewnątrz laboratorium danej ekspedycji (`<data>/scouts/<id>/lab/`) — izolowane, ale z duplikatami.
4. **Czy uczenie jest wyłącznie lokalne?**
   a. (Zalecane) Tak: dane treningowe nie opuszczają maszyny; sieć sandboxa jest zamknięta poza
      jednorazowym pobraniem wagi; żadnej telemetrii ani zewnętrznego API.
   b. Dopuść zewnętrzny GPU (np. wynajęty) dla większych modeli, za osobną zgodą właściciela każdorazowo.
5. **Kiedy ma się uczyć i co jest bramą?**
   a. (Zalecane) Ręcznie z UI lub nocą po zebraniu co najmniej N nowych potwierdzonych par (np. 200);
      nowy adapter wchodzi do użycia dopiero po bramie: nDCG@10 na Twoim zbiorze >= +2 pkt i spadek na
      zbiorze kontrolnym <= 1.5 pkt; inaczej zostaje poprzedni.
   b. Uczenie ciągłe po każdej odpowiedzi (ryzyko zapominania i dryfu indeksu; niezalecane na starcie).

## Plan
- [ ] **1. Owner decisions:** send the five questions above to the Inbox with `ink ask`, one round.
  Proof: answers recorded under `## Clarify`.
- [ ] **2. Evaluation set:** build `eval/encoder/` from `docs/` and the specs (about 120 queries, half
  Polish, half English, some mixed; split by document; human-reviewed labels). Proof: the file set and
  a count table by language in the log.
- [ ] **3. Offline evaluation in the sandbox:** a Marimo notebook in the `scout-lab` template that runs
  each candidate from the research note (nDCG@10, Recall@5/@20, MRR@10, per language; CPU p50/p95,
  RAM, index time), `HF_HUB_OFFLINE=1` after a one-time pre-download. Measure what the research could
  not (CPU latency, ModernBERT without flash-attention, English quality of PolDense). Proof: results
  JSON per model and a summary table.
- [ ] **4. Decide with the rule** from the research note section 6 and record it in a new ADR (proposed):
  chosen pair, fallback, licence stance, storage layout. Add the `ACKNOWLEDGMENTS.md` entry.
- [ ] **5. Follow-up specs (not in this one):** serving seam behind the sandbox runner; training
  slice (bi-encoder MNRL/LoRA, cross-encoder BCE/RankNet, hard-negative mining, replay data, adapter
  versions and rollback, drift evaluation); frozen-encoder heads (SetFit-style) as the cheapest first learner;
  index versioning (`model_id+adapter_id+prefix` per vector).
- [ ] **6. Docs:** architecture note under `docs/architecture/` for the sandbox-model seam once task 4 is done.

**Gate rows:** G1 `just gate` stays green (no code is changed by tasks 1-4); G2 `just provenance` clean;
G3 handwriting text can never become a rule or a prompt (test in the training slice); G4 no network
access from the sandbox after the pre-download (policy lint); G5 every number in the research note keeps
its source URL and date.

## Log
- 2026-12-21 — opened from the owner's request: run bi-encoders, cross-encoders and small learning
  models in the sandbox; at this stage only choose encoder models, Polish support mandatory. Research
  note and first recommendation written; no code changed.
- 2026-12-21 — owner asked for a more English-leaning pair; added the Qwen3-Embedding/Reranker 0.6B (and 4B) family to the research note as an evaluation candidate (Apache-2.0; Polish quality weaker, PIRB 50.71). The default pair stays PolDense-150M plus the Polish reranker until the owner's PL/EN mix is measured.
- 2026-12-22 — renumbered from INK-22 to INK-46, because `main` uses INK-22 for another spec; earlier commits still say INK-22.
