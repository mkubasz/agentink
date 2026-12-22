---
id: INK-24
title: World Map shows only the empire map; cities are projects; campaigns get their own tab
step: developer
status: doing
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-21
updated: 2026-12-21
tags: [spec/INK-24, area/web, area/worlds, area/projects]
---
<!-- spec-card -->

# INK-24 — World Map, cities as projects, Campaigns tab

## Summary
The World Map view shows only the empire map. A city is a project anchored to a place on that map
(it has coordinates); the owner adds a city by picking a place from a list or on the map, and the
city carries the actions of its project. The game-like campaigns and characters move to a separate
Campaigns tab below Expeditions; Expeditions keeps real expeditions and the owner's own missions.
Parent: [INK-21](INK-21-empire-map-and-historical-characters.md),
[INK-20](INK-20-roman-campaigns-as-the-expeditions-view.md). Architecture:
[`empire-map.md`](../architecture/empire-map.md), decision: [ADR 0032](../adr/0032-cities-are-projects-anchored-to-a-map-place.md).

## Why
The owner (2026-12-21): the big empire map belongs in World Map, not in Expeditions; adding a city
should be a choice from a list or from the map with its coordinates, and the city should have
actions; the campaigns written for the world are entertainment and deserve their own tab; the
Rome pack must not keep Scout-specific art.

## What
1. World Map: the settlements mode and its toggle are removed; the initial zoom is 20% smaller
   (the territory stays the same, the image is shown a little further out).
2. A project gets an optional `place` (a place id of the active world's empire map). `POST
   /v1/projects` accepts it; `agentink-cli project add --place <id>` too. Lat/lon come from the world pack,
   so the project stores only the id.
3. Add City dialog: choose a place from a searchable list or click it on the map; the place is
   registered with the project; a city already holding a project is marked and opens its card.
4. City card: project name, path, open specs/missions, and the actions to start a mission or an
   expedition for that project.
5. New Campaigns tab (rail item below Expeditions): campaign cards, characters gallery and theatre
   launching move there; Expeditions keeps expeditions and the "+ New Expedition" own-mission form.
6. Rome pack: remove `explorers.json`, the explorer sprites and banners, and their loading.

## Out of scope
Removing the real Scout/Expeditions view or its sandbox (owner is still deciding what to do with the
sandbox). Edo and Forest worlds. Server-side validation of the place id against the pack.

## Plan
1. Spec, ADR 0032, architecture note (this commit, before code).
2. Web: drop the settlements mode, apply the -20% initial zoom.
3. Web: Campaigns tab; move cards and gallery; keep Expeditions lean.
4. Rome pack: remove the explorers files, loader and banner use; update `TestWorldPacks` and docs.
5. Backend: `Project.Place`, register request, CLI flag, tests first.
6. Web: Add City picker (list + map click), city card with actions, markers for cities.
7. Gate: node and go tests, provenance, live check, Tauri rebuild.

## Log
- 2026-12-21 — opened from the owner's request; Q&A: city = project, tab name Campaigns, Scout removal limited to the Rome pack files.
- 2026-12-21 — implemented: World Map empire-only, initial zoom 0.8x, Campaigns tab, Rome explorers removed, Project.place + Add City place picker + city card (uncommitted, awaiting owner review).
