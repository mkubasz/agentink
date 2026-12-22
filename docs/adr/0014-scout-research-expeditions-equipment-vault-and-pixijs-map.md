# 0014 — Scout research expeditions, 0600 equipment vault, and vendored PixiJS v8 map

- **Status:** proposed
- **Date:** 2026-12-15
- **Spec:** direct feature implementation (prepares `INK-7` `APIRuntime` seam)

## Context

AgentInk needed a dedicated surface for long-running research agents ("Scout" expeditions) where:
1. A Scholar / Supervisor frames a multi-stage research plan (e.g., *tokenizer from scratch*) with waypoints the owner can review/edit or auto-start.
2. The Scout carries configurable search and browsing equipment (`agent-browser`, DuckDuckGo, Tavily, Brave, Serper, Exa, arXiv/GitHub, plus custom tools) with optional paid API tokens.
3. Live research progress is visualized as an animated cartographic expedition map matching the "Leśny zielnik" visual language (`DESIGN.md`) under `internal/web/`'s zero-build `embed.FS` and strict CSP (`script-src 'self'`, no `unsafe-eval`).
4. Bounded-context import boundaries (`ADR 0001`) and secret hygiene (`docs/architecture/security.md`) prohibit storing API keys in append-only `events.jsonl` or importing `internal/agents` from a new context.

## Decision

1. **New bounded context `internal/scout/`** (`domain` + `manage` slice):
   - Event-sourced `Expeditions` projection replayed from `events.jsonl` (using project slug or `scout-global` for global expeditions) and Markdown reports stored at `<data>/scouts/<id>/report.md` with safe symlink-checked export to `<project>/docs/research/<slug>.md`.
   - Hybrid runtime seam (`domain.Launcher`): works immediately over `RexRuntime` (`agy` / `claude`) bridged by `internal/app/scout_launcher.go`, with `runtime_mode: "rex" | "api"` and `ScoutBudget` (`MaxTurns`, `TimeoutMinutes`) ready for `INK-7`'s native `APIRuntime`.
   - Live CLI reporting protocol (`agentink-cli scout step`, `agentink-cli scout note`, `agentink-cli scout report`) so CLI agents stream real-time waypoint transitions and findings over SSE.
2. **Local `0600` Equipment Vault (`<data>/scout-equipment.json`)**:
   - Secrets live strictly outside `events.jsonl` and HTTP logs, persisted atomically with mode `0600`.
   - HTTP GET responses expose only `has_token` and a masked `token_hint`; raw secrets are resolved exclusively into the launched process's environment map (`LaunchRequest.Env`) and never interpolated into prompts or events.
3. **Vendored, CSP-safe PixiJS v8 (`internal/web/assets/vendor/pixi.min.js`)**:
   - Tree-shaken single ESM bundle of `pixi.js@8.9.2` (MIT) pre-installed with `pixi.js/unsafe-eval` (~524 KB), keeping `internal/web/` zero-build, offline-capable, and compliant with strict CSP `script-src 'self'`.
   - `internal/web/assets/scout-map.js` renders the animated cartographic trail, fog-of-war clearing, Scholar base camp, compass rose, and walking Scout character while respecting `prefers-reduced-motion` and both light/dark themes.

## Alternatives

- **Store API tokens inside `events.jsonl`**: rejected — violates secret hygiene (`events.jsonl` is an append-only history log).
- **Load PixiJS from an external CDN or add an npm build step to `internal/web/`**: rejected — breaks offline single-binary `embed.FS` (`ADR 0011`, `ADR 0012`) and strict `script-src 'self'` CSP.
- **Standard PixiJS v8 bundle without `pixi.js/unsafe-eval`**: rejected — throws at runtime under strict CSP without `'unsafe-eval'`.

## Consequences

- `bin/agentink-service` embeds an extra ~524 KB for `pixi.min.js`; `bin/agentink-cli` stays unaffected (`TestWebPackage_NotImportedByCLIBinary`).
- Adding future `APIRuntime` execution in `INK-7` plugs directly into `scout/domain.Launcher` without changing the UI, CLI, or event schema.
- `just gate` and `just race` verify domain purity, `0600` vault isolation, import boundaries, and CSP/DOM safety invariants.
