---
id: INK-16
title: Painterly asset-faithful village terrain, upgraded Edo sprites, and Edo theme persistence fix
step: done
status: done
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-16-painterly-village-assets-and-edo-theme-persistence-fix
created: 2026-12-18
updated: 2026-12-19
tags: [spec/INK-16, step/done, branch/main, status/done, area/web]
---
<!-- spec-card -->

# INK-16 — Painterly asset-faithful village terrain, upgraded Edo sprites, and Edo theme persistence fix

## Summary
Naprawa błędu wracania motywu `Edo Japan` do `Forest` po zdarzeniu SSE `VillageLayoutUpdated` oraz przebudowa renderera wyspy i sprajtów Edo tak, aby zarówno dotychczasowa wioska leśna wyglądała jak oryginalne ilustrowane assety (`pixel-island-empty.jpg` + 9 sprajtów PNG), jak i styl dawnej Japonii (Edo) miał tę samą malarską jakość pixel-art przy zachowaniu zasad rozstawu, dynamicznego skalowania `8×8..14×14` i proceduralnego terenu.

## Plan

**Delivers:** Fix SSE `VillageLayoutUpdated` theme snap-back bug; real-texture painterly isometric island renderer sampled directly from `pixel-island-empty.jpg` (organic grass with zero grid lines, real boulder cliffs & roots, real pine/oak & color-remapped painterly sakura trees, organic dirt/stepping-stone roads, cobblestone/zen-gravel plazas, foamy waterfalls); upgraded painterly `200×200` Edo Japan building sprites matching the warmth, shading, and detail of `forge.png`/`garrison.png`.
**Built by:** one implementer · **Extra file:** none · **ADR:** none · **Mechanism:** none.

- [x] 1. **Fix Edo → Forest snap-back race condition in `app.js`** — Stop deleting `state.layouts` and `localStorage` synchronously in the `VillageLayoutUpdated` SSE listener (which caused concurrent `refreshMissions()` renders to fall back to `defaultVillageLayout()` / Forest before `refreshAll()` completed); fetch `/v1/projects/{slug}/village` and overwrite atomically instead. Proved by Node regression test in `internal/web/tests/village.test.mjs`.
- [x] 2. **Asset-faithful painterly terrain renderer (`village-renderer.js`)** — Sample real seamless grass, dirt path, cobblestone, water, and earthen rocky cliff textures + real alpha-matted pine/oak tree sprites directly from embedded `/assets/img/pixel-island-empty.jpg` (eliminating flat untextured polygons and harsh diamond grid lines), plus color-remapped painterly sakura trees, mossy `ishigaki` stonework, bamboo, raked zen sand, koi ripples, and foamy cascades for Edo Japan; keep dynamic `8×8..14×14` scaling and Build Mode rule overlays. Proved by `go test ./internal/web/... -count=1` and live visual inspection.
- [x] 3. **Painterly `200×200` Edo Japan building sprites (`village-edo-sprites.js`)** — Upgrade all 9 Edo sprites from flat `64×64` boxes to richly shaded `200×200` painterly pixel-art (individual shaded curved `kawara` roof tiles, timber framing, textured plaster & mossy `ishigaki` masonry, glowing `shoji` & paper lanterns, warm dark-umber outlines `#342318`, matching `forge.png` / `garrison.png` / `oak.png`). Proved by `node --test internal/web/tests/*.test.mjs` and `go test ./internal/web/... -count=1`.

### Gate

| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | All Go tests, Node web tests, CSP/XSS invariants, artwork budget (<2 MB) & provenance clean | local | `TMPDIR=/private/tmp just test && TMPDIR=/private/tmp just provenance && TMPDIR=/private/tmp just e2e` | exit 0; all Go/Python/Node/E2E tests PASS; `provenance: clean` | ✅ PASS — all Go packages (incl. 28 new WebP tile & Edo sprite assertions < 1 MB), 46 worker pytest, 5 scout-lab pytest, 59/59 web Node tests (incl. INK-16 SSE regression), `-race` PASS, 4/4 E2E PASS, `provenance: clean` |
| G2 | Clicking `Edo Japan` persists across SSE `VillageLayoutUpdated` + `MissionRuntimeUpdated` bursts and page reload without snapping back to Forest | local (fresh `bin/agentink-service` + `agent-browser`) | Click `Edo Japan`, wait through SSE events & reload, verify `dataset.villageTheme === "edo"` & zero console errors | stays `edo` permanently; `errors: []` | ✅ PASS — `theme: "edo"`, `themeAfterReload: "edo"`, `activeBtn: "edo"`, `errors: []` |
| G3 | Visual craft parity on **PixiJS v8** (`pixi.min.js`): Forest `10×10` island & Edo `10×10` island render real illustrated RGBA WebP modular tiles, trees & 9 Edo building sprites in Light & Evening Dark modes with drifting particles & 0 label overlaps | local (fresh `bin/agentink-service` + `agent-browser`) | Capture and visually inspect screenshots under `.data/qa/INK-16/` | Forest matches original asset craft; Edo matches same quality; `pixiCanvas: true`; 0 label overlaps; `errors: []` | ✅ PASS — `qa-pixi-forest-light.png`, `qa-pixi-edo-light.png`, `qa-pixi-edo-dark.png` verified (`pixiCanvas: true`, `spritesAllLoaded: true`, `overlaps: []`, `errors: []`) |

## Log
- 2026-12-18 22:18 — spec opened on `main`
- 2026-12-18 22:18 — level light — owner: light
- 2026-12-18 22:18 — light planner done: 3 tasks & G1-G3 gates
- 2026-12-18 22:29 — waiting on owner choice of asset-generation skill / visual direction (round ink16-skills-r1)
- 2026-12-18 22:30 — owner chose A: install baoyu-danger-gemini-web and generate real reference-matched illustrated assets
- 2026-12-19 00:16 — PixiJS v8 modular village + 28 illustrated WebP assets sliced via plugin-pixi2d/Pillow
- 2026-12-19 00:16 — qa done: G1-G3 green on PixiJS v8 (Forest + Edo Light & Dark, 0 overlaps, 0 errors)
