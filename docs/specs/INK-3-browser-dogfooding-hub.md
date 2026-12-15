---
id: INK-3
title: Browser-first dogfooding hub (API + web panel without PDF/OCR)
step: done
status: doing
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-3-browser-dogfooding-hub
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-3, step/done, branch/main, status/doing]
---
<!-- spec-card -->

# INK-3 — Browser-first dogfooding hub (API + web panel without PDF/OCR)

## Summary
Close the end-to-end AgentInk dogfooding loop in the browser first — HTTP API + web panel in the „Leśny zielnik” visual system (`DESIGN.md`), without PDF rendering, OCR or e-ink reader integration on step 1 — upgrading the domain with base **Plans**, **Specs** (7-column Kanban flow from Obsidian `Manager` with clean human-first cards and collapsed agent context), a **parented / sectioned Inbox** (grouped per Spec, Area, Plan or Project), a disposable **DuckDB** index, non-blocking **Obsidian CLI** backup, compact token-efficient agent CLI (`ink spec`, `ink plan`, `--wait`), and **`rex`** active-session wake-up, plus `Project` type/tags for upcoming `rex` + skill injection (`INK-4`).

## Plan
**Delivers:** `docs/plans/dogfooding-hub.md` §1 (seeded in Task 9; re-sequences `INK-1` Phases 4–6 browser-first) · **Built by:** one implementer · **Extra file:** [INK-3-browser-dogfooding-hub.contract.md](INK-3-browser-dogfooding-hub.contract.md) · **ADR:** [ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) proposed
**Mechanism:** Four bounded stateful seams documented in the contract: (1) non-blocking SSE broker (`http.Server.BaseContext` + `ResponseController.SetWriteDeadline(time.Time{})`); (2) disposable single-writer DuckDB index (`<data>/hub.duckdb`, `0600`) reconciled on startup with in-memory fallback and synchronous close; (3) repo workspace scanner & `spec_hash` CAS + `EvalSymlinks` atomic frontmatter/log writer; (4) bounded async background workers (`obsidianbackup` & `deliveranswer`) reacting only to live events (`bus.React`), drained on `App.Close()` with 10 s command timeouts.

- [x] 1. Contracts (`question.schema.json`, conditional `answer.schema.json` with valid+invalid fixtures), `pagesfonts.FS` export, and `projects` (`type`/`tags`/`SpecsDir` validation) + `inbox` (full question, parent context, query-time `plan_id`, `?status=` filters) projections — D1, D3 · proved by `TMPDIR=/private/tmp go test ./contracts/... ./internal/projects/... ./internal/inbox/... ./internal/arch/... && uv run --project worker pytest -q worker/tests/test_contracts.py`
- [x] 2. `confirmanswer` slice (mutex concurrency guard, `409` on already confirmed/stale rev -> `AnswerRejected`, boolean `stamp` approve/deny for `critical: true`) and lifecycle-safe SSE event stream (`BaseContext`, zero write deadline, clean shutdown) — D1, D5 · proved by `TMPDIR=/private/tmp go test -race -v ./internal/inbox/confirmanswer/... ./internal/platform/httpapi/...`
- [x] 3. Disposable DuckDB materialized index (`internal/platform/duckindex/`, `github.com/duckdb/duckdb-go/v2`, `0600`, startup reconcile + corrupt-DB auto-rebuild, filtered query path with fallback, `arch_test` isolating `bin/ink`) — D2 · proved by `TMPDIR=/private/tmp go test -race -v ./internal/platform/duckindex/... ./internal/arch/...`
- [x] 4. `specflow` domain: `Plans` (`<!-- spec-queue -->`), `Specs` (7-column Kanban, `archive/`, human-first summary/checklist vs collapsed `agent_context`, on-demand single-spec refresh), workspace scanner, CAS `movespec` & `logspec` preserving `flow.sh` conventions — D1, D2 · proved by `TMPDIR=/private/tmp go test -v ./internal/specflow/... ./internal/arch/...`
- [x] 5. Non-blocking best-effort Obsidian CLI backup (`internal/specflow/obsidianbackup/`, `bus.React`, 10 s timeout, `flow.sh` banner/marker/read-back safeguards, empty config = off for tests) — D2 · proved by `TMPDIR=/private/tmp go test -race -v ./internal/specflow/obsidianbackup/...`
- [x] 6. Rex session wake-up slice (`internal/agents/domain` replay-rebuilt `AgentRef` projection + `internal/agents/deliveranswer/` live `bus.React` async worker, `--block`/`--session` with `--autostart=false` and `--`, answer-as-data guardrail, `AnswerDelivered`/`DeliveryFailed`) — D1, D5 · proved by `TMPDIR=/private/tmp go test -race -v ./internal/agents/... ./internal/arch/...`
- [x] 7. Hardened loopback HTTP listener in `inkd` (`127.0.0.1:8090`, synchronous bind + derived cancel, Host + cross-origin + `application/json` middleware, `/v1/devices*` Unix-socket-only, `--render off`, `security.md` #20 update) — D4, D2, D5 · proved by `TMPDIR=/private/tmp go test -v ./internal/platform/config/... ./internal/platform/httpapi/... ./cmd/inkd/... ./internal/app/...`
- [x] 8. Embedded „Leśny zielnik” web panel (`internal/web/` with `embed.FS` + `pagesfonts.FS`; consult `modern-web-guidance` first; 3 views: sectioned Inbox, 7-column Kanban with clean human-first ticket drawer & collapsed agent context, Plans; live SSE refresh) — D1, D3, D4 · proved by `TMPDIR=/private/tmp go test -v ./internal/web/... ./internal/arch/...`
- [x] 9. Compact token-efficient agent CLI (`ink spec ls|show|move|log` with hard 40-line `show` cap, `ink plan ls|next`, `ink ask/answer --wait` with `Timeout: 0` streaming client & ID printed on timeout, `ink project add --type --tag`), `.agents/skills/ink/SKILL.md` + `.claude/skills/ink` symlink, and `docs/plans/dogfooding-hub.md` — D1, D2, D3, D5 · proved by `TMPDIR=/private/tmp go test -v ./cmd/ink/... ./internal/platform/client/... ./internal/specflow/...`
- [x] 10. Browser + DuckDB + Rex E2E (`e2e/browser_loop_test.go`, `//go:build e2e`, `TestE2E_BrowserLoop`) and full regression gate — D1–D5 · proved by `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just gate && TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just e2e`

| Behaviour | Where | Command | Result |
|---|---|---|---|
| G1. Full Go + Python unit tests, linters (`golangci-lint`, `ruff`, `mypy`) and clean-room provenance pass | Local workspace (`just gate`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just gate` | ✅ `just test`: 26 Go test pkgs `ok` (`-count=1`), `worker/tests` 32 passed (0.08s); `just lint`: `golangci-lint` `./...` & `-tags e2e ./e2e/...` 0 issues, `ruff` passed, `mypy` 0 issues (3 files); `provenance: clean` at `acae619` |
| G2. Dual-language JSON Schema contract validation passes for e-ink, browser, negative answer fixtures, and parented questions | Local workspace (`just contracts`) | `TMPDIR=/private/tmp just contracts` | ✅ `go test ./contracts/... -count=1` `ok` (0.283s); `pytest worker/tests/test_contracts.py` 31 passed (0.09s) at `acae619` |
| G3. Existing e-ink pipeline and new `TestE2E_BrowserLoop` (DuckDB rebuild, CAS move, security middleware, browser answer, `--wait`, `rex` wake-up without answer text, clean SSE shutdown) pass | Local workspace (`just e2e`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just e2e` | ✅ `TestE2E_AskToDelivery` PASS (0.35s) + `TestE2E_BrowserLoop` PASS (0.57s), `ok e2e` (1.179s) at `acae619` |
| G4. `inkd --http-listen 0.0.0.0:8090` exits 1 immediately without hanging; TCP listener rejects cross-origin/non-JSON mutations and hides `/v1/devices*`; closed Obsidian never blocks `inkd` | Local workspace (`cmd/inkd`, `httpapi`, `obsidianbackup`) | `TMPDIR=/private/tmp go test -v ./cmd/inkd/... ./internal/platform/httpapi/... ./internal/specflow/obsidianbackup/...` | ✅ PASS (`TestRun_NonLoopbackHTTPListenFailsSynchronouslyWithoutHanging`, `TestListenLoopback_RefusesNonLoopbackByDefault`, `TestLoopbackGuard_EnforcesHostOriginAndJSON` 8/8, `TestSSEBroker_*`, `TestServe_CancelsActiveSSEStreamWithoutClosingBroker`, `TestObsidianBackup_*` 3/3; uncached in `just test -count=1`) |
| G5. Live „Leśny zielnik” browser panel renders grouped Inbox (Spec/Area/Plan), Kanban (7 columns + clean ticket drawer with collapsed agent context), and Plans; submitting an answer unblocks `ink ask --wait`, `critical: true` requires Approve/Reject choice, and compact `ink spec show` stays ≤ 40 lines | Live browser via `agent-browser` on `http://127.0.0.1:8090` + owner check | Scripted `agent-browser` + `ink` verification run against temporary `inkd --render off --webdav-listen off --obsidian-backup off --rex-bin off` | ✅ Verified at `0cd1820` (`agent-browser` + `ink`: light `#f8f3e6` default + Dark/Light toggle, Title+Tags header, pure-DOM Markdown prose with 0 raw `**`/`` ` ``, 0 console/page errors, Inbox Per Spec/Area/Plan, Kanban 7 cols + collapsed Agent Context, Plans 0/3, `ink ask --wait` exit 0, `critical: true` stamp enforced, `ink spec show INK-3` = 15 lines; owner approved G5 OK → close 2026-12-15) |

## Log
- 2026-12-15 13:05 — spec opened on `main`
- 2026-12-15 13:05 — level set to `medium` (owner: "mediumm, pierwszy case jednak z panelem w przegladarce, bez pdf i integracji. po prostu teraz api samo i frontend. Wiec bym przemodelowal sepc, zeby na start zrobic dzialajace flow etc i podem dopiero podczepic ocr, pdf i czytniki")
- 2026-12-15 13:06 — analyst done: defined browser-first dogfooding problem, observable outcomes, exclusions (no PDF/OCR/readers in INK-3) and tripwire check; nothing to ask at analyst (how/contract choices handed to architect)
- 2026-12-15 13:08 — researcher done: cited INK-1/ADR/security constraints and exact gaps in `Questions` projection, `answer.schema.json`, `inkd` HTTP surface and `ink` CLI; architect next
- 2026-12-15 13:16 — level high — architect: tripwires #1 (browser HTTP surface + conditional answer.schema.json), #6 (4+ areas: projects, specflow, inbox, web, cmd/ink), and #8 (ADR 0012 amends ADR 0001/0005); owner may override back to medium
- 2026-12-15 13:16 — architect blocked: 5 decisions waiting on the owner (after fresh hard critic pass: 5 blocks, 5 should, 3 notes all settled in 03-architect.md)
- 2026-12-15 13:34 — clarify Round 1 answered (Q1=A+rex, Q2=A+DuckDB+Obsidian CLI backup+compact agent CLI, Q3=A, Q4=A, Q5=C); Pass 2 fresh hard critic run (14/14 coverage, 6 blocks / 4 should / 1 note all settled)
- 2026-12-15 13:41 — architect done: owner approved 10-task plan (1 implementer sequentially), ADR 0012 proposed, contract file written (`INK-3-browser-dogfooding-hub.contract.md`); developer next
- 2026-12-15 14:40 — developer done: acae619 feat(hub): add browser-first dogfooding hub, specflow, DuckDB index and rex wake-up (INK-3)
- 2026-12-15 14:52 — qa blocked: G1–G4 green + automated G5 (agent-browser + ink) green at acae619; waiting on owner visual check for G5
- 2026-12-15 15:02 — owner visual feedback fixed in `0cd1820` (light theme default `#f8f3e6` + toggle, Title+Tags header, pure-DOM Markdown prose)
- 2026-12-15 15:08 — qa done: gate green (G1–G5 ✅ at `0cd1820`, owner confirmed G5 OK → close)
