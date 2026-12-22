---
id: INK-9
title: Decision memory, distillation, and batch-trained preference model
step: analyst
status: todo
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-9-decision-memory-distillation-and-batch-trained-preference-model
created: 2026-12-16
updated: 2026-12-16
tags: [spec/INK-9, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-9 — Decision memory, distillation, and batch-trained preference model

## Summary
Concept spec (opened early while real `QuestionAsked` / `AnswerConfirmed` decision history is being accumulated before implementation) for turning AgentInk's confirmed owner decisions into a bounded, self-improving decision system without drowning in unbounded decision logs (5k → 50k) or lossy prose compression:

1. **Tiered Decision Memory in disposable DuckDB (`hub.duckdb`)** — hybrid lexical (BM25/FTS) + local lightweight vector embeddings (`FLOAT[N]` + `array_cosine_similarity`) with strict lifecycle tiers (`ephemeral` expiring on spec close, `module`/`project` with time-decay, `fundamental` ADRs/invariants), explicit `supersedes` edges, `reversibility` (one-way vs two-way door), `constraint_hits`/`override_count` signals, `ink recall` for agents/Scout, and Inbox similarity/conflict banners on `agentink-cli ask`.
2. **Post-Session Distillation ("Distiller")** — batch clustering of repeated local choices across specs to propose human promotion into ADRs/rules/linters (compiling decisions into deterministic checks) and distilling owner style/edits into fixed-size living artifacts (documentation templates, skills, Scout prompts) rather than accumulating prose.
3. **Batch-Trained Personal Preference & Routing Model** — periodic full-snapshot replay training (no online catastrophic forgetting; invalidated decisions disappear on the next batch): stage 3a lightweight classifier/reranker on embeddings (~50–100+ decisions) for Clarify option ranking and one-way/two-way routing; stage 3b periodic local MLX LoRA/DPO (~300–500+ decisions) trained on `QuestionAsked` → `AnswerConfirmed` (`chosen` vs `rejected` + rationale) pairs for style and judgment, gated by **Shadow Mode** accuracy/calibration metrics before any low-risk delegation.

## Plan

## Log
- 2026-12-16 12:22 — spec opened on `main`
- 2026-12-16 12:22 — level high — spec: tripwires 1, 5, 6, 8 (new recall/decision surfaces, tiered decision lifecycle & batch jobs, >2 areas, amends ADR 0012/0007)
