---
id: INK-10
title: Session resume, Knowledge Base module, DuckPGQ decision graph, and business reports
step: developer
status: doing
mode: session
level: high
branch: main
repo: agentink
created: 2026-12-16
updated: 2026-12-16
tags: [spec/INK-10, step/developer, branch/main, status/doing]
---
<!-- spec-card -->

# INK-10 — Session resume, Knowledge Base module, DuckPGQ decision graph, and business reports

## Summary
Addresses three connected workflow gaps raised by the owner (`decision-graph-r1`):
1. **Session Resume & Mission Log Search:** returning to a mission immediately shows *where it left off* (status, last reply, last tool, linked spec), which questions were **already answered** vs **still pending** (linked via `mission_id`, Rex block handle, or `spec_id`), and lets the owner **search inside the mission's activity logs**.
2. **Dedicated Knowledge Base Module (`internal/knowledge/`) + DuckPGQ Decision Graph:** batch-tags owner decisions using the cheapest configured Steward `AIProvider` (or deterministic heuristic fallback) into a fixed **4-axis group taxonomy** (`domain`, `impact`, `kind`, `component` + up to 2 topic tags) and typed graph edges (`supersedes`, `depends_on`, `relates_to`, `affects_component`, `conflicts_with`). Persists enrichments durably in `<data>/decision-graph.jsonl` and materializes them into disposable `hub.duckdb` with **DuckPGQ** (`SQL/PGQ` `CREATE PROPERTY GRAPH` + `GRAPH_TABLE`) and offline SQL CTE fallback.
3. **Business Report ("Raport Biznesowy"):** generates structured + exportable Markdown reports combining project changes (git/specs/ADRs/missions), **Mermaid architecture comparison ("Co było" vs "Co jest" + delta)**, and **business decisions taken** grouped by the DuckPGQ graph (plus open/unanswered questions), viewable in the Web UI with CSP-safe SVG Mermaid rendering and via `agentink-cli report`.

## Decisions (Clarify round `decision-graph-r1`)
- **Q1 (`01MA07E8R316KHPKFPD6SRBZVB`) → A:** Spec/plan + MVP in 3 steps (Session Resume → DuckPGQ batch → Business Report).
- **Q2 (`01MA07EZ6DD74BSN4TQVN6RTSS`) → A:** Fixed 4-axis taxonomy (`domain`, `impact`, `kind`, `component`) + typed graph edges + max 2 topic tags.
- **Q3 (`01MA07FK0P7G33309AZR0S8VY8`) → A + note:** Run batch tagging in `agentink-service` via Steward `AIProvider` + durable `<data>/decision-graph.jsonl`, isolated in a dedicated **`internal/knowledge/`** bounded context ("zrob modul osobny knowledge base") so it can evolve independently.
- **Q4 (`01MA07ZS1NKART3JR31SKYXPJY`) → A + note:** Web UI view with rendered Mermaid + Markdown export (`agentink-cli report` / `docs/reports/`), AND clicking a mission in Missions opens its full Resume view with search inside mission logs ("wchodze na misje, wybieram jedna i powinna sie otworzyc, od razu mozliwosc szukania w logach samych misji").

## Plan
- [x] Write ADR 0019 for the `internal/knowledge/` module, 4-axis taxonomy, DuckPGQ property graph, and session resume seam
- [x] Add `mission_id` to `contracts/question.schema.json`, `agentink-cli ask`, `inbox`, `duckindex`, plus `GET /v1/missions/{id}/resume` and searchable `GET /v1/missions/{id}/activity?q=...`
- [x] Implement `internal/knowledge/` bounded context (`domain` taxonomy/store/batch/report + `manage` HTTP slice)
- [x] Implement DuckDB + DuckPGQ property graph tables, queries, and offline CTE fallback in `internal/platform/duckindex/graph.go`
- [x] Wire `internal/knowledge/` into `internal/app/`, add `agentink-cli mission resume`, `agentink-cli graph`, `agentink-cli report` CLI commands, and Steward tools
- [x] Upgrade Missions UI (click-to-open Session Resume with answered/pending questions + live log search) and add Knowledge Base + Business Report UI with CSP-safe Mermaid SVG renderer
- [x] Verify with `go test -count=1 ./...`, `-race`, `just contracts`, `just provenance`, `go vet`, and `just build`

## Log
- 2026-12-16 21:20 — spec opened after owner confirmed round `decision-graph-r1` (`A, A, A, A`)
- 2026-12-16 21:38 — MVP implemented across Session Resume, `internal/knowledge/`, DuckPGQ graph, Business Report, CLI (`agentink-cli mission resume`, `agentink-cli graph`, `agentink-cli report`), Steward tools, and Web UI; tests, race detector, contracts, provenance, and build green
