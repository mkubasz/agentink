---
status: proposed
date: 2026-12-21
---

# 0032 — Cities are projects anchored to a map place

## Context
The World Map view used to draw a procedural settlement per project; the owner now wants the
empire map there, and a city must have coordinates so it can sit on that map and carry actions.

## Decision
A city is a registered project plus an optional `place`, the id of a place in the active world's
empire map (`worlds/<id>/empire-cities.json`). Coordinates are not copied into the project: the pack
is the source of truth for lat/lon and pixel position, so the project stores only the id and a
change of map art does not touch project data. A place may hold at most one project in the UI;
the API does not enforce it.

## Consequences
- `api.Project` and `RegisterProjectRequest` gain `place` (omitempty); old projects keep working
  and show in a list of unplaced projects.
- Worlds without an empire map (Forest, Edo) keep the settlement map; this ADR covers worlds
  with an empire map only.
- Cheap to reverse: one optional field; no migration.
