# 0019 — Knowledge Base bounded context (`internal/knowledge/`), DuckPGQ decision graph, and Session Resume

- **Status:** accepted (2026-12-22, at INK-10's close)
- **Date:** 2026-12-16
- **Spec:** [INK-10](../specs/archive/INK-10-session-resume-knowledge-base-duckpgq-and-business-report.md) · **Clarify round:** `decision-graph-r1` (`01MA07E8R316KHPKFPD6SRBZVB`, `01MA07EZ6DD74BSN4TQVN6RTSS`, `01MA07FK0P7G33309AZR0S8VY8`, `01MA07ZS1NKART3JR31SKYXPJY`)
- **Amends:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md)

## Context

Returning to an in-flight or past AgentInk session required piecing together mission activity logs, Inbox questions, and repository changes manually. Simultaneously, the owner wants AgentInk's confirmed decisions to feed a semantic knowledge graph in DuckDB via **DuckPGQ** (`https://duckpgq.org/`, ISO SQL:2023 SQL/PGQ) using cheap batch-classified group tags, so AgentInk can generate executive **Business Reports** containing project changes, Mermaid architecture comparisons ("before vs after"), and business decisions taken.

Two architectural invariants govern the design:
1. **Isolated Knowledge Base module (owner Q3 note + ADR 0001):** the decision graph, taxonomy, batch classifier, and report generator must live in their own bounded context `internal/knowledge/` so tagging prompts, graph algorithms, or external engines can evolve without coupling to `inbox`, `agents`, or `steward`.
2. **Files first, disposable DuckDB, strict offline & CSP safety (ADR 0005, ADR 0012, ADR 0018):** `hub.duckdb` is rebuilt on every startup, tests never require network access, `bin/agentink-cli` never links DuckDB, and the embedded web panel enforces strict CSP (`default-src 'self'; style-src 'self'; script-src 'self'`) with zero `innerHTML`.

## Decision

1. **New bounded context `internal/knowledge/`:**
   - `internal/knowledge/domain/`: defines the canonical **4-axis group tag taxonomy** (`domain:*`, `impact:*`, `kind:*`, `component:*` + up to 2 topic tags), typed graph edges (`supersedes`, `depends_on`, `relates_to`, `affects_component`, `conflicts_with`), the durable `<data>/decision-graph.jsonl` store (`chmod 0600`), the `BatchTagger` (accepting a provider-agnostic `Completer` interface wired from `steward` in `internal/app`, plus a deterministic zero-LLM `heuristic` mode), and the `ReportBuilder` (git/spec/ADR/mission change collector + Mermaid before/after/delta architecture generator + Markdown exporter).
   - `internal/knowledge/manage/`: HTTP slice exposing `GET /v1/knowledge/graph`, `POST /v1/knowledge/enrich`, `POST /v1/knowledge/report`, and opt-in `POST /v1/knowledge/duckpgq/install` (guarded by `httpapi.LocalLaunchGuard` on TCP).
2. **DuckPGQ Property Graph in `internal/platform/duckindex/graph.go`:**
   - Materializes `decision_enrichments`, `decision_group_tags`, `group_tag_nodes`, `decision_components`, `component_nodes`, and `decision_edges` into `hub.duckdb` from `<data>/decision-graph.jsonl`.
   - Probes pre-installed `duckpgq` on open without network calls (`LOAD duckpgq;` followed by a separate statement `SET active_grammar_extensions = ['duckpgq'];` required by DuckDB v2.0). When active, creates `PROPERTY GRAPH decision_graph` and runs SQL/PGQ `GRAPH_TABLE (...)` queries; when unavailable offline, seamlessly falls back to equivalent SQL CTEs (`engine: "duckdb-sql-cte"`).
3. **Session Resume & Searchable Mission Logs:**
   - Adds optional `mission_id` to `contracts/question.schema.json`, `agentink-cli ask` (auto-populated from `AGENTINK_MISSION_ID`), `inbox`, and `duckindex`.
   - Exposes `GET /v1/missions/{id}/resume` joining mission state, last activity summary, linked spec, and **answered vs pending questions** (matched by `mission_id`, Rex block handle for historical sessions, or `(project, spec_id)`).
   - Adds `?q=<query>&kind=<kind>` search filtering to `GET /v1/missions/{id}/activity` across tool names, text, input, and output records.
4. **CSP-safe Mermaid SVG rendering (`internal/web/assets/mermaid-svg.js`):**
   - Renders Mermaid flowcharts ("Co było" / "Co jest" / architecture delta / decision graph) using pure DOM `createElementNS("http://www.w3.org/2000/svg", ...)` and stylesheet classes in `styles.css`, avoiding third-party runtime inline-style/innerHTML CSP violations while offering 1-click raw Mermaid source copy and Markdown export.

## Consequences

- Zero new Go dependencies (`github.com/duckdb/duckdb-go/v2` is already present); `bin/agentink-cli` stays free of DuckDB and `internal/web`.
- `internal/knowledge/` can later be extended with embeddings, Python/DuckPGQ workers, or `INK-9` preference distillation without changing `inbox` or `agents`.
- Existing historical sessions gain immediate Session Resume answered/pending question matching via Rex block correlation even before `mission_id` was recorded.
