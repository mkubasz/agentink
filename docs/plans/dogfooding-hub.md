# AgentInk Dogfooding Hub Plan

Base plan sequencing AgentInk from browser-first dogfooding (`INK-3`) to Rex agent orchestration (`INK-4`) and e-ink/OCR reader completion (`INK-5`).

<!-- spec-queue -->
1. INK-3 — Browser-first dogfooding hub (API + web panel without PDF/OCR)
2. INK-4 — Generalized workflow API (user-defined states, rules & transitions beyond `specflow`), Garrison standalone agent dispatch (`model`, `effort`, `prompt`), Rex launcher & project-type/tag skill/doc injection
3. INK-5 — Python LightOCR worker, PDF decision loop & Supernote/Boox reader integration

## Progress
- **2026-12-15 — `INK-3` closed ([record](../specs/archive/INK-3-browser-dogfooding-hub.md), [ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) accepted):** browser-first hub API + embedded „Leśny zielnik” web panel (`127.0.0.1:8090`), Plans/Specs/7-column Kanban/parented Inbox, disposable DuckDB index, non-blocking Obsidian CLI backup, compact agent CLI (`ink spec`, `ink plan`, `--wait`), `rex` active-session wake-up, and `.agents/skills/ink/SKILL.md`.
- **2026-12-15 — `INK-6` opened (`medium`):** World Map (Projects = Villages) + Settlers Pixel-Art Project Village + Garrison Mission Dispatch UI (copyable command, workflow-agnostic UI layer) + Wood & Parchment Quest Board across all views, paving directly into `INK-4`'s generalized `workflow` API (custom rules/transitions, not `specflow`-locked) and live `rex` Garrison dispatch.
