---
id: INK-1
title: AgentInk foundation — inventory, architecture and the clean-room plan
step: done
status: done
mode: session
branch: main
repo: agentink
vault: Tickets/INK-1-agentink-foundation
created: 2026-11-01
updated: 2026-12-22
tags: [spec/INK-1, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-1 — AgentInk foundation — inventory, architecture and the clean-room plan

## Summary
Build AgentInk from scratch, taking dark-factory's ideas and none of its code: a local hub that renders coding agents' questions as handwriting-friendly e-ink pages, reads the owner's ink back and delivers the answer to the right agent. Phase 0 mapped the fork, fixed the architecture and the provenance rules, and set up the monorepo; it stops for the last answers before Phase 1.
Closed on 2026-12-22 with its foundation in daily use: the event log, the contracts, the Inbox, the rendered decision page, the readers' share and ink ingest. Waking agents and the browser came with later specs.
Reading handwriting was never built and moved to [INK-5](../INK-5-handwriting-worker-and-the-reader-loop.md).

## Shipped
- `aa69305` feat(platform): event log and in-process bus — `internal/platform/eventlog`, `bus`, `config` (1.1)
- `4818b8e` feat(inbox,projects): inkd and ink — register a project, ask a question, read the inbox (1.3)
- `e2467ae` test(e2e): the end-to-end skeleton of the loop with stand-ins (1.7)
- `b051d43` feat(pages): the decision page rendered by Typst, zones from the template (2.1)
- `4071566` feat(ink): the readers' WebDAV share, device tokens and publishpage (3.1, 3.1b)
- `d4201ef` feat(ink): ingest uploads and polled sync folders into InkReceived (3.2, 3.2b)
- Also from this spec: `contracts/` (1.2), `ink answer` (1.4a), the import and provenance checks (1.5, 1.6), the threat model `docs/architecture/security.md` (3.4).
- Built by later specs: waking the agent with retries through Rex (5.3 and the Rex part of 5.1: INK-3, INK-4, INK-22), the `ink` skill (6.1, INK-3).
- CI: none in this repository.

| Behaviour | Where | Command | Result |
|---|---|---|---|
| AgentInk's Go packages and the worker pass their tests and lint; no upstream name in the tree | local | the parts of `just gate` | ✅ 2026-12-22 on `b65837f`: worker 73 passed, scout-lab 5 passed, panel 217 passed, lint 0 issues, provenance clean. In the full Go run two `cmd/ink` hook tests failed on their time limit under load; run on their own they pass |
| A fake agent's `ink ask decision.json` ends with the answer in the spec file and a prompt that carries no answer text, through a WebDAV upload and the stub engine | local | `go test ./e2e/ -tags e2e -run TestE2E` | ✅ 2026-12-22 on `b65837f`: `TestE2E_AskToDelivery` passed; the worker, the confirmation and the write into the spec are still stand-ins there |
| A page round-trips on the owner's Supernote Manta and Boox Tab X C; the latency is in `docs/architecture/latency.md` | devices — the owner starts it | `ink ask testdata/decision.json` and the reader | ⏭ not run — owner, 2026-12-22: "A" (close, the rest to INK-5) |
| The chosen OCR engine reads the owner's Polish samples with CER ≤ 0.15 on text fields and 0 errors on boxes | local or paid — the owner starts it | `inkworker bench worker/samples` | ⏭ not run — owner, 2026-12-22: "A" (close, the rest to INK-5) |

## Decisions
- D0 — Fork or clean room? → A, clean room, one monorepo, Python for OCR — owner, 2026-11-01
- D1 — Module path? → A, `github.com/mkubasz/agentink` — owner, 2026-11-01 ("nazwa agentink"; the account assumed)
- D10 — Licence? → C, the owner's own, all rights reserved — owner, 2026-11-01 ("Moja licencja")
- D2 — Layout? → monorepo per ADR 0002 — settled by D0 and the owner's "mono repo", 2026-11-01
- D3 — Who writes the log? → A, only `inkd` — assumed, architect, 2026-11-01
- D4 — Identifiers? → A, ULID; QR payload uppercase — assumed, architect, 2026-11-01
- D7 — Gate scope? → A, test + lint + provenance on every commit — assumed, architect, 2026-11-01
- D5 — How does the hub call the worker? → B, a local API the daemon calls; the CLI knows nothing of it — owner, 2026-11-01 (ADR 0007)
- D9 — Index? → A, DuckDB over the JSONL for analytics, projections in memory, Qdrant deferred — owner, 2026-11-01 ("1A"; ADR 0005)
- D11 — How does ink that bypasses WebDAV reach the hub? → `inkd` polls synced folders it is told about (`--watch device=path`, `$AGENTINK_WATCH`), by size and mtime, every 5 s; no inotify dependency until polling proves too slow on the owner's Boox (3.3) — assumed, developer, 2026-11-02
- D12 — Merge AgentInk into `unbrainrot-app` or keep separate and integrate by contract? → A, standalone AgentInk hub; share "Leśny zielnik" theme (`DESIGN.md`), optional local LightOCR backend behind ADR 0007 worker boundary, and optional future `unbrainrot` HTTP client for BOOX (ADR 0011) — owner, 2026-12-15: "tak zrobmy A"
- D13 — Close INK-1 and move the rest? → A, close; the unbuilt part goes to INK-5 in Backlog; ADR 0001–0008 and 0011 accepted — owner, 2026-12-22 (Inbox round `specs-porzadki-r1`)

## Open
- The worker that reads handwriting (4.1), the confidence gate and the confirmation page (4.2), latency on the two readers (3.3), the page types besides `decision` and the decision pack, with `ink show` and `ink brief` (1.4b, 6.1) → INK-5
- The hub neither turns `## Clarify` into questions nor writes answers into the spec file (5.2, 5.2b): agents do both through `ink ask` and `ink answer`. The `herdr` and `headless` adapters (5.1) were never built → INK-5's analyst says whether anybody still needs them
- The open items of the threat model stay in `docs/architecture/security.md` §6

Working notes: `git show fab797a:docs/specs/INK-1-agentink-foundation.md`

## Log
- 2026-11-01 09:50 — spec opened in the dark-factory clone (Phase 0 research)
- 2026-11-01 10:40 — architect: work written (inventory, ADRs 0001–0006, NOTICE draft)
- 2026-11-01 11:20 — owner, ahead of the round: "Tam jest dużo michal franc nazw w repo co jest błędne, poza tym w głównym jest tyle kodu i nie ma pkg" — Q1 answered
- 2026-11-01 11:40 — owner: "Zrobimy poprawy kodu i refaktor by nie zostało potrzeby trzymania licencji do Michała" — Q0 added; the licence history traced
- 2026-11-01 12:05 — critique settled: 3 blocks, 16 should, 7 note; the round cut; D3, D4, D6, D7, D8 taken as assumed
- 2026-11-01 12:30 — clarify answered: Q0 = A — owner: "Piszemy od zera od razu poprawione i zgodne z dobrymi praktykami. Mono repo, python do ocr, zamiast chrome qdrant albo duckdb"; the spec moved to the new monorepo; ADRs 0002–0004 rewritten; the fork-only tasks, Q2, D6 and D8 dropped; Q9 (index reading) and Q10 (licence) added
- 2026-11-01 13:10 — clarify answered: Q5 = B ("golang dostaje info o notatce i wywołuje api pythona do przerobienia. Cli nie musi wiedzieć o tym"), Q9 = A ("1A"); ADR 0007 (worker service) and 0008 (contracts validated, not generated) added; Q10 (licence) and the repository URL still open
- 2026-11-01 13:40 — clarify answered: Q10 = C ("Moja licencja"), the name agentink ("nazwa agentink"); the module renamed to github.com/mkubasz/agentink; LICENSE added
- 2026-11-01 14:30 — developer: 1.3 and 1.5 landed (store, config, projects and inbox contexts, inkd, ink); `make test lint provenance` green; the binaries smoke-tested on a socket
- 2026-11-02 — the repository github.com/mkubasz/agentink attached and `main` pushed; developer: 1.4a landed (`ink answer`, exit code 4 = no answer yet)
- 2026-11-02 — developer: 1.6 and 1.7 landed; Phase 1 complete except 1.4b (`ink show`, `ink brief`, deferred to the pages phases)
- 2026-11-02 — developer: 2.1 landed (pages context, Typst decision page, renderpage in inkd; the e2e render stand-in replaced by the real slice); the bus distinguishes projections (replayed) from reactive slices (live only)
- 2026-11-02 — owner: "Manta mam, onyx boox tab xc" — device profiles `supernote-manta` (default) and `boox-tab-x-c` recorded; the device gate rows name them
- 2026-11-02 — developer: 3.1 and 3.1b landed (WebDAV share on Tailscale, device tokens, publishpage; the e2e publish stand-in replaced by the real slice); go.mod pinned back to 1.25 after x/net pulled x/text 0.43 (Go 1.26): x/net v0.48.0, x/text v0.38.0
- 2026-11-02 — developer: 3.2 and 3.2b landed (`ingestink` on the share's upload hook and over polled sync folders; `ink.pages` projection; the e2e ingest stand-in replaced by `ink device add --json` plus a real PUT); next: 3.4 threat model, then Phase 4 (worker service)
- 2026-11-02 — developer: 3.4 written (`docs/architecture/security.md`: 23 controls each with its test, 6 open items with the phase that closes them); `ErrSpecPath` added to `askquestion` on the way (threat model #17); the owner's review of the document is the remaining proof
- 2026-11-02 — owner: "zamiast make użyjmy just" — the Makefile replaced by a justfile with the same recipes plus `just gate` (ADR 0009); the log above keeps the old command names as history
- 2026-11-02 — owner: "wyślij spec i wszystko co związane na repo" — the spec flow (skill, references, `flow.sh`, the `/spec*` commands) copied from the owner's gist into `.claude/`; 5.2 now reads the grammar from `.claude/skills/spec-flow/references/formats.md`; `flow.test.sh` green
- 2026-12-15 — owner: "tak zrobmy A" — D12 recorded (ADR 0011): AgentInk stays a standalone hub, sharing the "Leśny zielnik" theme (`DESIGN.md`), optional local LightOCR backend behind ADR 0007's worker boundary, and optional future HTTP client integration from `unbrainrot-app` for BOOX; `spec-flow` updated from `unbrainrot-app` + `aiwatcher` and YAML `decision-pack` contract/booklet added
- 2026-12-22 18:16 — owner (Inbox, `specs-porzadki-r1`): "A" — close, move the rest to INK-5, accept ADRs 0001–0008 and 0011
- 2026-12-22 18:16 — closed
