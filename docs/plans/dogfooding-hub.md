# AgentInk Dogfooding Hub Plan

Base plan sequencing AgentInk from browser-first dogfooding (`INK-3`) to Rex agent orchestration (`INK-4`) and e-ink/OCR reader completion (`INK-5`).

<!-- spec-queue -->
1. INK-3 — Browser-first dogfooding hub (API + web panel without PDF/OCR)
2. INK-4 — Generalized workflow API (user-defined states, rules & transitions beyond `specflow`), Garrison standalone agent dispatch (`model`, `effort`, `prompt`), Rex launcher & project-type/tag skill/doc injection
3. INK-5 — Python LightOCR worker, PDF decision loop & Supernote/Boox reader integration
4. INK-7 — Durable event-sourced workflow outbox & native Go `APIRuntime` (scouting/research agents with MCP tools, `RunBudget`/guardrails, pause/resume on Clarify rounds & `RunTrace`, see `docs/architecture/agent-runtime-and-durable-workflows.md`)

## Progress
- **2026-12-15 — `INK-3` closed ([record](../specs/archive/INK-3-browser-dogfooding-hub.md), [ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) accepted):** browser-first hub API + embedded „Leśny zielnik” web panel (`127.0.0.1:8090`), Plans/Specs/7-column Kanban/parented Inbox, disposable DuckDB index, non-blocking Obsidian CLI backup, compact agent CLI (`ink spec`, `ink plan`, `--wait`), `rex` active-session wake-up, and `.agents/skills/ink/SKILL.md`.
- **2026-12-15 — `INK-6` closed ([record](../specs/archive/INK-6-quest-board-and-isometric-forest-village-ui.md)):** redesigned the embedded browser panel (`internal/web/`) into a cohesive „Leśny zielnik” **World Map (Projects = Villages)** + **Settlers Pixel-Art Project Village** (9 modular transparent sprites incl. **Garrison** Mission Dispatch with `agy` CLI / `Brief only` toggle, top HUD, overhead bars, 5-tool Build Mode in `localStorage`) + **Wood & Parchment Quest Board** (`WorkflowDefinition` adapter + `Side Quests`), Inbox, Plans, and Scroll Dialogs, with `DESIGN.md` splitting flat e-ink PDF rules from tactile Browser Panel rules. Stays open for `INK-4`: generalized `workflow` API (custom rules/transitions beyond `specflow`) and live `rex` Garrison dispatch; `INK-5`: Python LightOCR & e-ink reader sync.
