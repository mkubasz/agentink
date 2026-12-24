---
id: SHP-22
title: Tea by the window
step: architect
status: doing
mode: session
branch: main
repo: shop
created: 2026-12-02
updated: 2026-12-02
tags: [spec/SHP-22, step/architect, status/doing]
---
<!-- spec-card -->

# SHP-22 — Tea by the window

## Summary
We sell tea through the window, so that nobody has to come in for a cup.

## Decisions
- D1: Tea only, no coffee.
- D2: The kettle is looked at before we open.

## Plan

- [ ] 1. The window opens with the shop — D1 · proved by `./hours.sh Monday`
- [ ] 2. The kettle is checked in the morning — D2 · proved by `./hours.sh Saturday`
- [ ] 3. A board with the teas we have — D1 · proved by the row G3

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The window opens on Monday | local | `./hours.sh Monday` | — |
| G2 | A bad kettle is found before the first cup | local | `./hours.sh Saturday` | — |
| G3 | The board can be read from the street | browser | by hand: read the board | — |

## Log
- 2026-12-02 09:00 — spec opened
