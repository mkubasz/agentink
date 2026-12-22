---
id: INK-3
title: Browser-first dogfooding hub (API + web panel without PDF/OCR)
step: done
status: done
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-3-browser-dogfooding-hub
created: 2026-12-15
updated: 2026-12-15
tags: [spec/INK-3, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-3 — Browser-first dogfooding hub (API + web panel without PDF/OCR)

## Summary
Closed the end-to-end AgentInk dogfooding loop in the browser first — `agentink-service` HTTP API + zero-build embedded „Leśny zielnik” web panel on `127.0.0.1:8090`, without PDF/OCR or e-ink device setup on step 1.
Upgraded the domain with base **Plans** (`<!-- spec-queue -->`), **Specs** (7-column Kanban with human-first cards, Tags, Markdown prose, and collapsed agent context), a **parented / sectioned Inbox** (per Spec, Area, Plan, Project), a disposable **DuckDB** index, non-blocking **Obsidian CLI** backup, compact agent CLI (`agentink-cli spec`, `agentink-cli plan`, `agentink-cli ask/answer --wait`), and **`rex`** active-session wake-up.
Preserved all existing `INK-1` e-ink slices (`renderpage`, `publishpage`, `ingestink`, `just e2e`) so PDF/OCR/readers plug straight into `AnswerConfirmed` in `INK-5`.

## Shipped
- `acae619` feat(hub): add browser-first dogfooding hub, specflow, DuckDB index and rex wake-up (INK-3)
- `0cd1820` fix(web): default to light theme, render markdown prose and show tags (INK-3)
- `6d04cd8` docs(spec): record green QA gate for INK-3 before close
- Live locally via `./bin/agentink-service --render off --webdav-listen off --obsidian-backup off --rex-bin off` (`http://127.0.0.1:8090` + Unix socket + `.agents/skills/ink/SKILL.md`).
- CI: none configured in this repository yet (no `.github/workflows/`); local `just gate && just e2e` is the authoritative verification gate (green at `0cd1820`).

| Behaviour | Where | Command | Result |
|---|---|---|---|
| G1. Full Go + Python unit tests, linters (`golangci-lint`, `ruff`, `mypy`) and clean-room provenance pass | Local workspace (`just gate`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just gate` | ✅ `just test`: 26 Go test pkgs `ok` (`-count=1`), `worker/tests` 32 passed (0.08s); `just lint`: `golangci-lint` `./...` & `-tags e2e ./e2e/...` 0 issues, `ruff` passed, `mypy` 0 issues (3 files); `provenance: clean` at `0cd1820` |
| G2. Dual-language JSON Schema contract validation passes for e-ink, browser, negative answer fixtures, and parented questions | Local workspace (`just contracts`) | `TMPDIR=/private/tmp just contracts` | ✅ `go test ./contracts/... -count=1` `ok` (0.283s); `pytest worker/tests/test_contracts.py` 31 passed (0.09s) at `acae619` (`just test` re-verified at `0cd1820`) |
| G3. Existing e-ink pipeline and new `TestE2E_BrowserLoop` (DuckDB rebuild, CAS move, security middleware, browser answer, `--wait`, `rex` wake-up without answer text, clean SSE shutdown) pass | Local workspace (`just e2e`) | `TMPDIR=/private/tmp PATH="$HOME/go/bin:$PATH" just e2e` | ✅ `TestE2E_AskToDelivery` PASS (0.34s) + `TestE2E_BrowserLoop` PASS (0.58s), `ok e2e` (1.311s) at `0cd1820` |
| G4. `agentink-service --http-listen 0.0.0.0:8090` exits 1 immediately without hanging; TCP listener rejects cross-origin/non-JSON mutations and hides `/v1/devices*`; closed Obsidian never blocks `agentink-service` | Local workspace (`cmd/agentink-service`, `httpapi`, `obsidianbackup`) | `TMPDIR=/private/tmp go test -v ./cmd/agentink-service/... ./internal/platform/httpapi/... ./internal/specflow/obsidianbackup/...` | ✅ PASS (`cmd/agentink-service`, `httpapi` 8/8 guard + SSE shutdown, `obsidianbackup` 3/3; uncached in `just test -count=1` at `0cd1820`) |
| G5. Live „Leśny zielnik” browser panel renders grouped Inbox (Spec/Area/Plan), Kanban (7 columns + clean ticket drawer with collapsed agent context), and Plans; submitting an answer unblocks `agentink-cli ask --wait`, `critical: true` requires Approve/Reject choice, and compact `agentink-cli spec show` stays ≤ 40 lines | Live browser via `agent-browser` on `http://127.0.0.1:8090` + owner check | Scripted `agent-browser` + `agentink-cli` verification run against temporary `agentink-service --render off --webdav-listen off --obsidian-backup off --rex-bin off` | ✅ Verified at `0cd1820` (`agent-browser` + `agentink-cli`: light `#f8f3e6` default + Dark/Light toggle, Title+Tags header, pure-DOM Markdown prose with 0 raw `**`/`` ` ``, 0 console/page errors, Inbox Per Spec/Area/Plan, Kanban 7 cols + collapsed Agent Context, Plans 0/3, `agentink-cli ask --wait` exit 0, `critical: true` stamp enforced, `agentink-cli spec show INK-3` = 15 lines; owner approved G5 OK → close 2026-12-15) |

## Decisions
- D1 Scope (`INK-3` vs `INK-4`) → full upgraded domain (`Plans`/`Specs`/Kanban/parented `Inbox`/`Project.type+tags`) + browser panel + `--wait` + `rex` wake-up in `INK-3`; `rex` launcher & skill injection in `INK-4` · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)
- D2 Source of truth for `Specs` & `Plans` → repo files + disposable DuckDB index (`hub.duckdb`) + non-blocking Obsidian CLI backup + compact agent CLI (`agentink-cli spec`, `agentink-cli plan`) · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)
- D3 Parent/context on `Inbox` questions → optional `spec_id`/`plan_id`/`area`/`tags` with auto-derivation and UI grouping · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)
- D4 Browser network & security boundary → loopback `127.0.0.1:8090`, Host/CSRF/JSON middleware, Unix-socket-only `/v1/devices*` · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)
- D5 Agent answer retrieval → `--wait` (SSE) + immediate `rex` wake-up (zero owner answer words per `security.md §3 #13`) + `.agents/skills/ink/SKILL.md` · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)
- D6 Plan & execution → 10-task sequential plan by 1 implementer with `just gate` checkpoints and fresh balanced review rounds · [ADR 0012](../../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md)

## Open
- Full `rex` agent launching & project-type/tag dynamic skill/doc injection → `INK-4` (`docs/plans/dogfooding-hub.md` #2)
- Python LightOCR worker, PDF decision loop & Supernote/Boox e-ink device integration → `INK-5` (`docs/plans/dogfooding-hub.md` #3)
- Cozy Quest Board + Isometric Forest Village visual redesign using `impeccable` skill (100% clean-room per ADR 0003) → next dedicated UI spec
- Sync Obsidian `Manager` vault ticket notes (`01-analyst.md`..`05-qa.md`, `postmortem.md`) and board once Obsidian is open (`/spec-board sync`)

Working notes: `git show 6d04cd8:docs/specs/INK-3-browser-dogfooding-hub.md` · vault `Tickets/INK-3-browser-dogfooding-hub/`

## Log
- 2026-12-15 13:05 — spec opened on `main`
- 2026-12-15 13:05 — level set to `medium` (owner: "mediumm, pierwszy case jednak z panelem w przegladarce, bez pdf i integracji. po prostu teraz api samo i frontend. Wiec bym przemodelowal sepc, zeby na start zrobic dzialajace flow etc i podem dopiero podczepic ocr, pdf i czytniki")
- 2026-12-15 13:06 — analyst done: defined browser-first dogfooding problem, observable outcomes, exclusions (no PDF/OCR/readers in INK-3) and tripwire check; nothing to ask at analyst (how/contract choices handed to architect)
- 2026-12-15 13:08 — researcher done: cited INK-1/ADR/security constraints and exact gaps in `Questions` projection, `answer.schema.json`, `agentink-service` HTTP surface and `agentink-cli` CLI; architect next
- 2026-12-15 13:16 — level high — architect: tripwires #1 (browser HTTP surface + conditional answer.schema.json), #6 (4+ areas: projects, specflow, inbox, web, cmd/agentink-cli), and #8 (ADR 0012 amends ADR 0001/0005); owner may override back to medium
- 2026-12-15 13:16 — architect blocked: 5 decisions waiting on the owner (after fresh hard critic pass: 5 blocks, 5 should, 3 notes all settled in 03-architect.md)
- 2026-12-15 13:34 — clarify Round 1 answered (Q1=A+rex, Q2=A+DuckDB+Obsidian CLI backup+compact agent CLI, Q3=A, Q4=A, Q5=C); Pass 2 fresh hard critic run (14/14 coverage, 6 blocks / 4 should / 1 note all settled)
- 2026-12-15 13:41 — architect done: owner approved 10-task plan (1 implementer sequentially), ADR 0012 proposed, contract file written (`INK-3-browser-dogfooding-hub.contract.md`); developer next
- 2026-12-15 14:40 — developer done: acae619 feat(hub): add browser-first dogfooding hub, specflow, DuckDB index and rex wake-up (INK-3)
- 2026-12-15 14:52 — qa blocked: G1–G4 green + automated G5 (agent-browser + ink) green at acae619; waiting on owner visual check for G5
- 2026-12-15 15:02 — owner visual feedback fixed in `0cd1820` (light theme default `#f8f3e6` + toggle, Title+Tags header, pure-DOM Markdown prose)
- 2026-12-15 15:08 — qa done: gate green (G1–G5 ✅ at `0cd1820`, owner confirmed G5 OK → close)
- 2026-12-15 15:10 — closed (archived to `docs/specs/archive/INK-3-browser-dogfooding-hub.md`, ADR 0012 accepted, temp contract deleted)
