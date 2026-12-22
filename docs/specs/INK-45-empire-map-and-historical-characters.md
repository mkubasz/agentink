---
id: INK-45
title: Zoomable map of the Roman world and historical characters
step: developer
status: doing
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-21
updated: 2026-12-22
tags: [spec/INK-45, area/web, area/worlds]
---
<!-- spec-card -->

# INK-45 — Zoomable map of the Roman world and historical characters

## Summary
The Rome world gets a large map of Europe, North Africa and the Near East under Roman influence,
shown full width in the Expeditions view with game-like zoom and pan, city markers by importance,
and campaign theatres anchored to places. It also gets eight characters (four historical people and
four types of soldier) as portraits and figures. Parent: [INK-44](INK-44-roman-campaigns-as-the-expeditions-view.md),
[INK-43](INK-43-multiple-worlds-and-the-world-pack-template.md). Architecture:
[`empire-map.md`](../architecture/empire-map.md).

## Why
The owner wants to enlarge the map area, use the window width, zoom as in a strategy game, and see
the important cities of the period (Rome, Carthage, Alexandria, Athens, Jerusalem and more), then
characters of the era: Julius Caesar, Cleopatra, Hannibal, Marcus Aurelius, a centurion, a legionary,
a Carthaginian and a Gaul.

## What
- **Map art (second agent):** a label-free 3652x2319 image, extent 12 W to 41.5 E and 24.8 N to 58 N (cropped at the owner's request: no campaigns toward Babylon),
  with the empire at its greatest extent tinted. Text is drawn by the panel, so it can be translated.
- **Marker data:** `empire-cities.json` (id, name en/pl, lon/lat, pixel position, kind, tier 1-3).
  Tier 1 shows always, tier 2 from 1.6x zoom, tier 3 from 3x.
- **Viewer:** wheel, drag, pinch, double click, keys and buttons; the pan and zoom maths is a pure
  module with tests; the image always covers the viewport.
- **Theatres on the map:** a theatre may name a `place`; a place shows the best status of its theatres
  and opens a card with Launch or Open expedition.
- **Characters (second agent):** `characters.json` plus portrait and figure per character.

## Out of scope
Using characters in the UI (character library is INK-43 step 6b), animation of armies, era slider.

## Plan
- [x] **0. Docs and the pure viewport module** with tests.
- [x] **1. Viewer DOM, markers, card, styles, i18n; theatre `place` in the campaigns contract.**
- [x] **2. Integrate the map art and `empire-cities.json`** (agent), `empireMap` in the manifest, contract and
  conformance tests, check every theatre `place` exists.
- [x] **3. Live check:** zoom, pan, tiers, card (headless Chromium, light mode); map copied to the owner's Google Drive as `AgentInk-Rome-empire-map.jpg`. Dark mode not checked yet.
- [x] **4. Integrate the characters** (agent), contract and tests.
- [ ] **5. Owner review** of the art.

## Log
- 2026-12-21 — opened; viewport maths and viewer written while the art agents work.
- 2026-12-21 — map (213 places: 23/87/103 by tier) and eight characters integrated. Live check found the viewer never initialised because the image size was passed as width/height instead of w/h; fixed and covered by the pure module. Known art issues: hill glyphs read as pyramids, Aegean coast crude, Egyptian Thebes is off the map (27N edge). Reference note: the owner pointed out Rome was already in the first Age of Empires (Rise of Rome), so the style direction is isometric sprites, not AoE IV painting.
- 2026-12-21 — map cropped to 12W-41E, 29N-56N (no Babylon, Mesopotamia, Caledonia; Egypt kept to Memphis) and extended to 306 places (23/93/190 by tier); improved coasts, ridges and delta from the second pass.
- 2026-12-21 — crop widened after review to 12W-46E, 26N-59N (base map regenerated over 26N-60N); 317 places (23/98/196).
- 2026-12-21 — map framed as the owner marked on a screenshot: 12W-41.5E, 24.8N-58N (3652x2319); all provinces/regions and about 35 key cities are tier 1 so they show at fit (311 places: 81/48/182).
- 2026-12-21 — south edge moved to 20N at the owner's request (Upper Egypt: Thebes, Syene, Coptos, Berenice; Nubia and Thebaid regions); map is 3652x2319, 321 places.
- 2026-12-21 — south edge settled at 24.8N (owner: "this far south, last time"); map 3652x2319, 316 places. Added scripts/world-art/rome/empire_label.py to draw cities, countries and provinces onto a labelled copy for sharing.
- 2026-12-22 — renumbered from INK-21 to INK-45, because `main` uses INK-21 for another spec; earlier commits still say INK-21.
