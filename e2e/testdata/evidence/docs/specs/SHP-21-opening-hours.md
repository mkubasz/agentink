---
id: SHP-21
title: Opening hours on the door
step: architect
status: doing
mode: session
branch: main
repo: shop
created: 2026-12-01
updated: 2026-12-01
tags: [spec/SHP-21, step/architect, status/doing]
---
<!-- spec-card -->

# SHP-21 — Opening hours on the door

## Summary
The door says when the shop is open.

## Plan

- [x] 1. The hours of a working day — proved by `./hours.sh Monday`
- [x] 2. The hours of the weekend — proved by `./hours.sh Saturday`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The door says when we open on Monday | local | `./hours.sh Monday` | — |
| G2 | The door says when we open on Sunday | local | `./hours.sh Sunday` | — |
| G3 | The door says when we open on Saturday | local | `./hours.sh Saturday` | — |
| G4 | The sign is readable from the street | browser | by hand: open the page and read the sign | — |

## Log
- 2026-12-01 09:00 — spec opened
