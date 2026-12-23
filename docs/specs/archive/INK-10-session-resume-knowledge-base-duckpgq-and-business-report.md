---
id: INK-10
title: Session resume, Knowledge Base module, DuckPGQ decision graph, and business reports
step: done
status: done
mode: session
level: high
branch: main
repo: agentink
created: 2026-12-16
updated: 2026-12-22
tags: [spec/INK-10, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-10 — Session resume, Knowledge Base module, DuckPGQ decision graph, and business reports

## Summary
Addresses three connected workflow gaps raised by the owner (`decision-graph-r1`):
1. **Session Resume & Mission Log Search:** returning to a mission immediately shows *where it left off* (status, last reply, last tool, linked spec), which questions were **already answered** vs **still pending** (linked via `mission_id`, Rex block handle, or `spec_id`), and lets the owner **search inside the mission's activity logs**.
2. **Dedicated Knowledge Base Module (`internal/knowledge/`) + DuckPGQ Decision Graph:** batch-tags owner decisions using the cheapest configured Steward `AIProvider` (or deterministic heuristic fallback) into a fixed **4-axis group taxonomy** (`domain`, `impact`, `kind`, `component` + up to 2 topic tags) and typed graph edges (`supersedes`, `depends_on`, `relates_to`, `affects_component`, `conflicts_with`). Persists enrichments durably in `<data>/decision-graph.jsonl` and materializes them into disposable `hub.duckdb` with **DuckPGQ** (`SQL/PGQ` `CREATE PROPERTY GRAPH` + `GRAPH_TABLE`) and offline SQL CTE fallback.
3. **Business Report ("Raport Biznesowy"):** generates structured + exportable Markdown reports combining project changes (git/specs/ADRs/missions), **Mermaid architecture comparison ("Co było" vs "Co jest" + delta)**, and **business decisions taken** grouped by the DuckPGQ graph (plus open/unanswered questions), viewable in the Web UI with CSP-safe SVG Mermaid rendering and via `ink report`.

## Shipped
- `dbe4e05` feat(knowledge): add INK-10 DuckPGQ graph & reports and refactor Go/JS monoliths
- Live in `inkd`: the mission's resume view with search in its activity, the Knowledge view, the business report; `ink mission resume`, `ink graph`, `ink report`.
- CI: none in this repository.

| Behaviour | Where | Command | Result |
|---|---|---|---|
| The knowledge context, the graph with its SQL fallback, the resume view and the report hold their tests | local | `go test ./...` | ✅ 2026-12-22 on `81eb4e8`: every package with this spec's code passed |

This spec had no gate table while it was built; the row above is from its closing.

## Decisions
- **Q1 (`01MA07E8R316KHPKFPD6SRBZVB`) → A:** Spec/plan + MVP in 3 steps (Session Resume → DuckPGQ batch → Business Report).
- **Q2 (`01MA07EZ6DD74BSN4TQVN6RTSS`) → A:** Fixed 4-axis taxonomy (`domain`, `impact`, `kind`, `component`) + typed graph edges + max 2 topic tags.
- **Q3 (`01MA07FK0P7G33309AZR0S8VY8`) → A + note:** Run batch tagging in `inkd` via Steward `AIProvider` + durable `<data>/decision-graph.jsonl`, isolated in a dedicated **`internal/knowledge/`** bounded context ("zrob modul osobny knowledge base") so it can evolve independently.
- **Q4 (`01MA07ZS1NKART3JR31SKYXPJY`) → A + note:** Web UI view with rendered Mermaid + Markdown export (`ink report` / `docs/reports/`), AND clicking a mission in Missions opens its full Resume view with search inside mission logs ("wchodze na misje, wybieram jedna i powinna sie otworzyc, od razu mozliwosc szukania w logach samych misji").
- **Close (`01MAFA1HEMWJXGYJXM28SQZVT3`) → A:** close; tagging goes under Open (owner, 2026-12-22, round `specs-porzadki-r1`).

## Open
- Automatic tagging is off by default and nobody turned it on: 18 decisions are tagged, all from 2026-12-16, and the graph has no edges. Turning it on spends calls of the Steward's model, so it is the owner's decision; until then `ink graph enrich` tags by hand. No spec holds it.

Working notes: `git show dbe4e05:docs/specs/INK-10-session-resume-knowledge-base-duckpgq-and-business-report.md`

## Log
- 2026-12-16 21:20 — spec opened after owner confirmed round `decision-graph-r1` (`A, A, A, A`)
- 2026-12-16 21:38 — MVP implemented across Session Resume, `internal/knowledge/`, DuckPGQ graph, Business Report, CLI (`ink mission resume`, `ink graph`, `ink report`), Steward tools, and Web UI; tests, race detector, contracts, provenance, and build green
- 2026-12-22 18:16 — owner (Inbox, `specs-porzadki-r1`): "A" — close, tagging under Open, ADR 0019 accepted
- 2026-12-22 18:16 — closed
