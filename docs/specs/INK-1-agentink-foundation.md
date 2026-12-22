---
id: INK-1
title: AgentInk foundation — inventory, architecture and the clean-room plan
step: architect
status: blocked
mode: session
branch: main
repo: agentink
vault: Tickets/INK-1-agentink-foundation
created: 2026-11-01
updated: 2026-11-01
tags: [spec/INK-1, step/architect, branch/main, status/blocked]
---
<!-- spec-card -->

# INK-1 — AgentInk foundation — inventory, architecture and the clean-room plan

## Summary
Build AgentInk from scratch, taking dark-factory's ideas and none of its code: a local hub that renders coding agents' questions as handwriting-friendly e-ink pages, reads the owner's ink back and delivers the answer to the right agent. Phase 0 mapped the fork, fixed the architecture and the provenance rules, and set up the monorepo; it stops for the last answers before Phase 1.

## Plan
**Delivers:** the owner's brief, phases 0–6 · **Built by:** one implementer, one slice at a time (brief §9) · **Extra file:** none — `docs/adr/0001`–`0006` and `docs/architecture/inventory.md` hold the boundary · **ADR:** [0001](../adr/0001-bounded-contexts-events-and-vertical-slices.md), [0002](../adr/0002-monorepo-layout.md), [0003](../adr/0003-clean-room-rebuild-and-provenance.md), [0004](../adr/0004-go-module-path.md), [0005](../adr/0005-event-log-format-and-identifiers.md), [0006](../adr/0006-page-rendering-with-typst.md), all *proposed*
**Mechanism:** the per-project JSONL event log is the only state that outlives a request; the inbox is a projection held in memory and rebuilt from the log at start; DuckDB queries the same files for analytics (D9). A Question has a revision (its text and options), a Page has a revision (one render of a question revision; a confirmation page is a new page of the same question); the QR carries the page id and revision, an answer names them, and an answer for a stale page is `AnswerRejected` (ADR 0005). `deliveranswer` owns retries: every attempt is an event, three failures become an `escalation` page. Low confidence never delivers: `ConfirmationRequested` loops through a confirmation page, and every correction lands in `datasets/handwriting/`. Handwriting is data: the prompt an adapter delivers carries the question id and the `agentink-cli answer` command, never the recognized text (brief §7). Nothing is ported from dark-factory (ADR 0003).

- [ ] 0.1 Inventory of the fork, now a map of concepts and lessons — `docs/architecture/inventory.md` · written; proved by the owner's review of this round
- [ ] 0.2 ADRs 0001–0006 · written as *proposed*, 0002–0004 rewritten for the clean room; proved by the owner's review of this round
- [ ] 0.3 The monorepo scaffold: `go.mod` (placeholder path), `justfile`, `.golangci.yml`, `.gitignore`, `README.md`, `CLAUDE.md`, `ACKNOWLEDGMENTS.md`, `worker/pyproject.toml` · proved by `just lint` on an empty tree and `uv sync --project worker`
- [ ] 0.4 The owner's answers to Q5, the licence, the repository URL and the D9 reading recorded here; `LICENSE` added; `go.mod` path set; the first push
- [x] 1.1 `internal/platform`: eventlog (append + fsync, torn-line repair, replay, a per-project store), bus (sync fan-out, error isolation), config (flags → env → XDG) — D3, D4 (ADR 0005) · proved by `TestEventLog_AppendReplay`, `TestEventLog_SkipsTruncatedLastLine`, `TestBus_FanoutIsolatesErrors`, `TestStore_RoutesByProjectAndReplaysInSlugOrder` (green 2026-11-01)
- [x] 1.2 `contracts/`: JSON Schemas for event, question, page, zones, answer, ocr with valid and invalid examples; the Go `contracts` package embeds and validates them; the worker validates with `jsonschema` — ADR 0008 · proved by `TestContracts_Examples`, `pytest worker/tests/test_contracts.py` (both green 2026-11-01)
- [x] 1.3 Slices `registerproject`, `askquestion`, `listinbox`, `listprojects`; `agentink-service` (composition root `internal/app`, Unix-socket API, replay at start); `agentink-cli project add|list`, `agentink-cli ask`, `agentink-cli inbox`, `agentink-cli status` (`--json`, exit 3 without the daemon, HERDR_*/REX_* captured) — D3, D9 · proved by `TestAskQuestion_AppendsEventAndProjectsInbox`, `TestInbox_RebuiltFromLog`, `TestApp_RegisterAskInboxAndRestart`, `TestInk_ProjectAskInboxRoundTrip`, `TestInk_UnreachableDaemonExits3` (green 2026-11-01)
- [x] 1.4a `agentink-cli answer <id>` (exit 4 while the owner has not answered, the words once confirmed; the `Questions` projection and `getquestion` slice) · proved by `TestQuestions_PendingThenConfirmed`, `TestInk_AnswerPendingThenConfirmed` (green 2026-11-02)
- [ ] 1.4b `agentink-cli show <md>` and `agentink-cli brief` — they need pages (Phase 2) and the `brief` type (Phase 6); land there
- [x] 1.5 Import-boundary test — ADR 0001 · proved by `TestArch_SlicesImportOnlyDomainAndPlatform` (green 2026-11-01)
- [x] 1.6 Provenance check — ADR 0003 rule 4 · proved by `just provenance` (a grep that fails on upstream names outside the allowed files; green 2026-11-02)
- [x] 1.7 The end-to-end skeleton (`e2e/`, `just e2e`): the real `agentink-cli` binary against an in-process `agentink-service`; stand-ins on the bus for render, publish, ingest, the worker (a fake speaking the ADR 0007 API with the `stub` engine, validated against `contracts/ocr`), confirmation, `syncspec` (the spec file gets the answer in the owner's words, the `D1 — … → A, … — owner, date` line and `clarify answered`) and the adapter (a prompt with the question id and `agentink-cli answer`, no answer text); `agentink-cli answer` then returns the words with status `delivered`; the log holds the nine-event chain. Each later phase replaces one stand-in · proved by `just e2e` (green 2026-11-02)
- [x] 2.1 `pages`: device profiles, the page model built from a question (all seven kinds), the `decision` Typst template with zones from `typst eval`, corner marks and a QR drawn from a Go-computed matrix, Caveat embedded; the `renderpage` slice (QuestionAsked → PageRendered, RenderFailed on error) wired into `agentink-service` as a reactive subscriber, rendering off with a reason when typst is missing; golden `zones.json` and PNG — ADR 0006 · proved by `TestRenderDecision_Golden`, `TestRenderDecision_GoldenImage`, `TestQR_PayloadIsAlphanumeric`, `TestHandler_QuestionAskedBecomesPageRendered`, `just e2e` with the real renderer (green 2026-11-02)
- [x] 3.1 `platform/webdav` + `publishpage`: `Ink/<project>/…` per device token (basic auth: device name + token), project scoping, readers never delete or move, a 64 MiB PUT cap with atomic writes, a listener that refuses anything but Tailscale or loopback (`--webdav-allow-any` for development), `PagePublished` with path and sha256 · proved by `TestWebDAV_DeviceTokenScopesTree`, `TestWebDAV_RejectsOversizedPut`, `TestListener_RefusesNonTailscale`, `TestPublish_CopiesPDFAndEmitsPagePublished`, `just e2e` with the real slice (green 2026-11-02)
- [x] 3.1b Devices: `agentink-cli device add <name> --project …` prints the token once (the hub logs only its sha256; the reader gets user = name, password = token), `agentink-cli device revoke` ends access at once, `agentink-cli device list`; a device sees only its projects · proved by `TestDevices_TokenAuthenticatesUntilRevoked`, `TestInk_DeviceAddListRevoke` (green 2026-11-02)
- [x] 3.2 `ingestink`: an upload becomes `InkReceived` — **must not** emit twice for the same bytes of the same page (dedupe key `page_id` + `rev` + sha256), must ignore 0-byte and non-PDF/`.mark`/`.note`/`.png` files with an `IngestRejected` event, and the sync's echo of the unchanged original silently; the page is found by the ULID at the front of the file name, the artifact copied to `<page-dir>/answer.<ext>` · proved by `TestIngest_UploadEmitsInkReceived`, `TestIngest_SameBytesOnce`, `TestIngest_OriginalEchoIsIgnored`, `TestIngest_RejectsEmptyAndUnknown`, `just e2e` with a real PUT under a device token (green 2026-11-02)
- [x] 3.2b `ingestink` watches configured sync folders too (Boox returns the annotated PDF through Syncthing, brief §6.3): `agentink-service --watch <device>=<path>` or `$AGENTINK_WATCH`, polled every 5 s, the first pass records only so a restart never re-ingests — D11 · proved by `TestIngest_WatchedFolderEmitsInkReceived`, `TestParseWatch_EntriesAndErrors` (green 2026-11-02)
- [ ] 3.3 Latency of the full loop on the owner's Supernote Manta (WebDAV) and Boox Tab X C (Syncthing folder) → `docs/architecture/latency.md` — owner-started gate row
- [ ] 3.4 AgentInk's threat model — `docs/architecture/security.md`: devices, tokens, the tailnet, handwriting as untrusted data, what a stamp gates (brief §7) · proved by the owner's review and by the tests it names · written 2026-11-02 (23 controls, 6 open items); `askquestion` now refuses a `spec.path` that leaves the project (`TestAskQuestion_RejectsSpecPathOutsideProject`); the owner's review is the remaining proof
- [ ] 4.1 `worker/`: `inkworker serve` (ADR 0007: Unix socket, `POST /v1/recognize`, `POST /v1/bench`, `GET /v1/engines`, `GET /healthz`), supervised by `agentink-service`; parse PDF/`.mark`/`.note`, align on QR and corner marks, crop zones, deterministic boxes, `stub` + one real engine, CER harness over `worker/samples/` (private) with DuckDB over the results; a run writes into `<page-dir>/.run-<ulid>/` and renames on success; `agentink-service` abandons a request after `worker.timeout` (default 5 min) and emits `RecognitionFailed` — D5, D9 · proved by `uv run --project worker pytest`, `TestWorkerSupervisor_RestartsAndTimesOut`, `TestRecognize_AbandonedRunLeavesNoPartialOutput`
- [ ] 4.2 `recognizeanswer` / `confirmanswer`: recognized text becomes the owner's words only when every text field is at or above `ocr.confidence_min` (default 0.9), else after the confirmation page; checkbox-only answers carry the option label and any free text · proved by `TestRecognize_LowConfidenceRequestsConfirmation`, `TestConfirm_RejectsStalePage`, `TestConfirm_RawOcrNeverLeavesOcrJson` (threat model #15, #16)
- [ ] 5.1 `agents`: the adapter interface with fakes; `herdr` (socket NDJSON), `rex` (`rex send` + `rex send-key enter`, `rex events --json`), `headless` · proved by `TestAdapter_Herdr_PromptOnBlockedAgent`, `TestAdapter_Rex_SendThenEnter`, `TestAdapter_Headless_Resume`
- [ ] 5.2 `specflow`: the markdown and clarify grammar written from the spec flow's `formats.md`; `syncspec` writes the answer in the owner's words, the `D<n> — … → <letter>, … — owner, <date>` line and the `clarify answered` log line · proved by `TestSyncSpec_WritesConfirmedWordsAndLogLine`, `TestSyncSpec_RoundTripsThisFile` (this spec is the golden), `TestSyncSpec_RefusesPathOutsideProject` (threat model #17)
- [ ] 5.2b `watchspec`: a `## Clarify` section with open answers in a watched `docs/specs/*.md` becomes `QuestionAsked` (brief §4) · proved by `TestWatchSpec_OpenClarifyBecomesQuestion`, `TestWatchSpec_IgnoresAnsweredAndAssumed`
- [ ] 5.3 `deliveranswer` with retries and escalation — **must not** put recognized text into the prompt: the prompt is `agentink-cli answer <question-id> --json` plus one line of context · proved by `TestDeliver_RetriesThenEscalates`, `TestDeliver_PromptCarriesNoAnswerText`
- [ ] 6.1 `skills/ink/SKILL.md`; page types `critique`, `stamp`, `brief`, `summary`, `inbox` (`00-inbox.pdf` capped at `inbox.max_pages`, default 12), `escalation`, `proposals`; a question flagged `critical: true` is answered only from a `stamp` zone · proved by a golden test per type, `TestSkill_ForbidsAskUserQuestion`, `TestStamp_FreeTextIsNotAnApproval`
- [ ] 6.2 End-to-end MVP without devices · proved by `just e2e`

| Behaviour | Where | Command | Result |
|---|---|---|---|
| AgentInk's Go packages and the worker pass their tests and lint; no upstream name in the tree | local | `just gate` | — |
| A fake agent's `agentink-cli ask decision.json` ends with the answer in the spec file (`clarify answered`) and a `prompt` on the fake herdr that carries no answer text, through a WebDAV upload from `testdata/` and the stub engine | local | `just e2e` | — |
| A page round-trips on the owner's Supernote Manta (WebDAV, 1920×2560 @300) and Boox Tab X C (Syncthing folder, 2400×3200 @300); the latency is in `docs/architecture/latency.md` | devices — the owner starts it | `agentink-cli ask testdata/decision.json` and the reader | — |
| The chosen OCR engine reads the owner's Polish samples with CER ≤ 0.15 on text fields and 0 errors on boxes (threshold *assumed*; the owner sets the number) | local, or paid when the engine is an API — the owner starts it | `uv run --project worker inkworker bench worker/samples` | — |

## Clarify

### Q0. Fork dark-factory, or a clean-room rewrite that owes no licence to the upstream author?
- A. **Clean room: a new repository and module with no file from dark-factory; the inventory becomes a map of concepts; AgentInk's licence is the owner's choice** (recommended).
- B. Fork under PolyForm Noncommercial.
- C. Fork from the last FSL-1.1-MIT commit.
**Answer:** A — owner, 2026-11-01: "Piszemy od zera od razu poprawione i zgodne z dobrymi praktykami. Mono repo, python do ocr, zamiast chrome qdrant albo duckdb."

### Q1. Which Go module path does AgentInk use?
- A. **The new repository's URL** (chosen): `github.com/mkubasz/agentink`, from the owner's name for the project and the GitHub account the owner's gist lives under.
**Answer:** A — owner, 2026-11-01: "Tam jest dużo michal franc nazw w repo co jest błędne"; the name: "nazwa agentink". The account is assumed to be `mkubasz`; the repository itself has to be created and attached by the owner.

### Q5. How does the hub call the Python worker?
- A. **A process per job with a filesystem contract: `inkworker recognize <page-dir>` reads `page.json`, `zones.json` and the ink file, writes into `.run-<ulid>/` and renames to `crops/`, `ink/`, `ocr.json` on success, prints one JSON status line, exits; `agentink-service` enforces a timeout** (recommended) — no second daemon, testable from `testdata/`, the stub engine is a flag. Cost: a real engine loads its model per job; unmeasured until Phase 4 (vision-language candidates of 1–9 B parameters: tens of seconds on a laptop CPU is plausible), mitigated later by `inkworker serve` behind the same contract.
- B. **A long-running worker service on localhost (HTTP)** — warm models. Cost: two daemons, a protocol and health checks before any model is chosen.
- C. **The worker tails the event log and writes its own events** — decoupling. Cost: a second writer, against D3.
**Answer:** B — owner, 2026-11-01: "golang dostaje info o notatce i wywołuje api pythona do przerobienia. Cli nie musi wiedzieć o tym." Shape in ADR 0007: `inkworker serve` on a Unix socket, supervised by `agentink-service`; one synchronous request per job; the CLI never sees it.

### Q9. The index: is "zamiast chrome qdrant albo duckdb" read right?
The architect reads it as "no SQLite index; DuckDB or Qdrant instead" ("chrome" taken as the embedded store, not the browser, which AgentInk never used).
- A. **DuckDB over the JSONL files for analytics (the CER harness, the dataset, reports), the daemon's projections in memory rebuilt from the log, Qdrant deferred to Phase 4 (crop similarity, with DuckDB's `vss` extension tried first)** (recommended) — no database inside `agentink-service`, one analytical engine that reads the log as it is. Cost: `duckdb-go` is CGO if `agentink-cli` ever needs it in process; until then DuckDB lives in the worker and the CLI shells out.
- B. **DuckDB inside `agentink-service` as the index** (`github.com/duckdb/duckdb-go`) — SQL over projections in the daemon. Cost: CGO in the daemon; at kilobytes of events it buys nothing over memory.
- C. **Qdrant as the store** — a vector database for an inbox is the wrong tool; it would hold embeddings of crops only.
**Answer:** A — owner, 2026-11-01: "1A".

### Q10. Which licence does AgentInk carry?
- A. **MIT** (recommended) — the shortest, the one the samber skills and most Go tooling use; no patent clause.
- B. **Apache-2.0** — an explicit patent grant and a NOTICE mechanism; longer.
- C. **The owner's own: all rights reserved, no open-source grant.**
**Answer:** C — owner, 2026-11-01: "Moja licencja" — `LICENSE` holds the copyright notice and no grant; an open licence can replace it later.

### Operational
- The repository `github.com/mkubasz/agentink` has to exist and be attached to the session (or its URL confirmed) before the first push: — (the session's attempt to attach it was refused by the sandbox's permission policy on 2026-11-01)

### Settled by the architect (brief §9), open to objection
- **D3 single writer**: only `agentink-service` appends; `agentink-cli` talks to it over a Unix socket and fails fast (exit 3) when the daemon is down (ADR 0005).
- **D4 ULID**; QR payload uppercase `INK:<page-ulid>:<rev>` (ADR 0005).
- **D7 gate**: `just test`, `just lint`, `just provenance` on every commit; no legacy tier exists (ADR 0003).
- **Samples and the handwriting dataset are private** by default; retention until the owner deletes (ADR 0002).
- **Spec ID prefix `INK`**; the spec flow is dogfooded in this repository.

## Decisions
- D0 — Fork or clean room? → A, clean room, one monorepo, Python for OCR — owner, 2026-11-01
- D1 — Module path? → A, `github.com/mkubasz/agentink` — owner, 2026-11-01 ("nazwa agentink"; the account assumed)
- D10 — Licence? → C, the owner's own, all rights reserved — owner, 2026-11-01 ("Moja licencja")
- D2 — Layout? → monorepo per ADR 0002 — settled by D0 and the owner's "mono repo", 2026-11-01
- D3 — Who writes the log? → A, only `agentink-service` — assumed, architect, 2026-11-01
- D4 — Identifiers? → A, ULID; QR payload uppercase — assumed, architect, 2026-11-01
- D7 — Gate scope? → A, test + lint + provenance on every commit — assumed, architect, 2026-11-01
- D5 — How does the hub call the worker? → B, a local API the daemon calls; the CLI knows nothing of it — owner, 2026-11-01 (ADR 0007)
- D9 — Index? → A, DuckDB over the JSONL for analytics, projections in memory, Qdrant deferred — owner, 2026-11-01 ("1A"; ADR 0005)
- D11 — How does ink that bypasses WebDAV reach the hub? → `agentink-service` polls synced folders it is told about (`--watch device=path`, `$AGENTINK_WATCH`), by size and mtime, every 5 s; no inotify dependency until polling proves too slow on the owner's Boox (3.3) — assumed, developer, 2026-11-02
- D12 — Merge AgentInk into `unbrainrot-app` or keep separate and integrate by contract? → A, standalone AgentInk hub; share "Leśny zielnik" theme (`DESIGN.md`), optional local LightOCR backend behind ADR 0007 worker boundary, and optional future `unbrainrot` HTTP client for BOOX (ADR 0011) — owner, 2026-12-15: "tak zrobmy A"

## Log
- 2026-11-01 09:50 — spec opened in the dark-factory clone (Phase 0 research)
- 2026-11-01 10:40 — architect: work written (inventory, ADRs 0001–0006, NOTICE draft)
- 2026-11-01 11:20 — owner, ahead of the round: "Tam jest dużo michal franc nazw w repo co jest błędne, poza tym w głównym jest tyle kodu i nie ma pkg" — Q1 answered
- 2026-11-01 11:40 — owner: "Zrobimy poprawy kodu i refaktor by nie zostało potrzeby trzymania licencji do Michała" — Q0 added; the licence history traced
- 2026-11-01 12:05 — critique settled: 3 blocks, 16 should, 7 note; the round cut; D3, D4, D6, D7, D8 taken as assumed
- 2026-11-01 12:30 — clarify answered: Q0 = A — owner: "Piszemy od zera od razu poprawione i zgodne z dobrymi praktykami. Mono repo, python do ocr, zamiast chrome qdrant albo duckdb"; the spec moved to the new monorepo; ADRs 0002–0004 rewritten; the fork-only tasks, Q2, D6 and D8 dropped; Q9 (index reading) and Q10 (licence) added
- 2026-11-01 13:10 — clarify answered: Q5 = B ("golang dostaje info o notatce i wywołuje api pythona do przerobienia. Cli nie musi wiedzieć o tym"), Q9 = A ("1A"); ADR 0007 (worker service) and 0008 (contracts validated, not generated) added; Q10 (licence) and the repository URL still open
- 2026-11-01 13:40 — clarify answered: Q10 = C ("Moja licencja"), the name agentink ("nazwa agentink"); the module renamed to github.com/mkubasz/agentink; LICENSE added
- 2026-11-01 14:30 — developer: 1.3 and 1.5 landed (store, config, projects and inbox contexts, agentink-service, ink); `make test lint provenance` green; the binaries smoke-tested on a socket
- 2026-11-02 — the repository github.com/mkubasz/agentink attached and `main` pushed; developer: 1.4a landed (`agentink-cli answer`, exit code 4 = no answer yet)
- 2026-11-02 — developer: 1.6 and 1.7 landed; Phase 1 complete except 1.4b (`agentink-cli show`, `agentink-cli brief`, deferred to the pages phases)
- 2026-11-02 — developer: 2.1 landed (pages context, Typst decision page, renderpage in agentink-service; the e2e render stand-in replaced by the real slice); the bus distinguishes projections (replayed) from reactive slices (live only)
- 2026-11-02 — owner: "Manta mam, onyx boox tab xc" — device profiles `supernote-manta` (default) and `boox-tab-x-c` recorded; the device gate rows name them
- 2026-11-02 — developer: 3.1 and 3.1b landed (WebDAV share on Tailscale, device tokens, publishpage; the e2e publish stand-in replaced by the real slice); go.mod pinned back to 1.25 after x/net pulled x/text 0.43 (Go 1.26): x/net v0.48.0, x/text v0.38.0
- 2026-11-02 — developer: 3.2 and 3.2b landed (`ingestink` on the share's upload hook and over polled sync folders; `ink.pages` projection; the e2e ingest stand-in replaced by `agentink-cli device add --json` plus a real PUT); next: 3.4 threat model, then Phase 4 (worker service)
- 2026-11-02 — developer: 3.4 written (`docs/architecture/security.md`: 23 controls each with its test, 6 open items with the phase that closes them); `ErrSpecPath` added to `askquestion` on the way (threat model #17); the owner's review of the document is the remaining proof
- 2026-11-02 — owner: "zamiast make użyjmy just" — the Makefile replaced by a justfile with the same recipes plus `just gate` (ADR 0009); the log above keeps the old command names as history
- 2026-11-02 — owner: "wyślij spec i wszystko co związane na repo" — the spec flow (skill, references, `flow.sh`, the `/spec*` commands) copied from the owner's gist into `.claude/`; 5.2 now reads the grammar from `.claude/skills/spec-flow/references/formats.md`; `flow.test.sh` green
- 2026-12-15 — owner: "tak zrobmy A" — D12 recorded (ADR 0011): AgentInk stays a standalone hub, sharing the "Leśny zielnik" theme (`DESIGN.md`), optional local LightOCR backend behind ADR 0007's worker boundary, and optional future HTTP client integration from `unbrainrot-app` for BOOX; `spec-flow` updated from `unbrainrot-app` + `aiwatcher` and YAML `decision-pack` contract/booklet added
