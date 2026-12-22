---
id: INK-44
title: Roman campaigns as the Expeditions view of the Ancient Rome world
step: qa
status: doing
mode: session
level: high
branch: develop
repo: agentink
created: 2026-12-21
updated: 2026-12-22
tags: [spec/INK-44, area/web, area/scout, area/worlds]
---
<!-- spec-card -->

# INK-44 — Roman campaigns as the Expeditions view

## Summary
In the Ancient Rome world, *Expeditions* are the wars and growth of Rome, not a renamed Scout
laboratory. The view is a **campaign map**: campaigns made of **theatres**, each backed by a real
research expedition. Conquering a theatre means its expedition finished. Decision:
[ADR 0030](../adr/0030-campaigns-as-a-world-owned-module.md). Architecture:
[`campaigns.md`](../architecture/campaigns.md). Parent: [INK-43](INK-43-multiple-worlds-and-the-world-pack-template.md).

## Why
The owner looked at the Rome world and found the Expeditions view wrong: it was the Scout research
lab (Scholar, Marimo sandbox, equipment) with Roman labels. The owner's brief: expeditions are the
**wars and expeditions of the Romans, including the wars with Carthage, the growth of Rome as a city,
the conquest of Gaul and of the Near East**. Done means: opening Expeditions in Rome shows these
campaigns, the owner can launch an expedition for any theatre, and progress is visible.

## What
- **Campaigns (content, owned by the world pack):** four in Rome.
  1. *Growth of Rome* (753-27 BC): the city and Italy.
  2. *The Punic Wars* (264-146 BC): Rome against Carthage.
  3. *The Conquest of Gaul* (58-50 BC).
  4. *The Near East* (200-53 BC).
  Each has 4-6 **theatres** (a battle, a siege or a building programme) with a year, a short
  description and a suggested research topic and objective, in English and Polish.
- **Progress (core):** an expedition may carry an optional `campaign_ref` (`<campaign>/<theatre>`).
  A theatre is *open* (no expedition), *underway* (one is running or planned) or *conquered*
  (one done). Nothing is stored twice: status is derived from the expeditions.
- **View:** the first tab of Expeditions when the active world declares `campaigns`; the Scout tabs
  (Plan, Report, Sandbox, Journal, Equipment) stay behind it, unchanged, as the engine.
- Worlds without campaigns (Forest, Edo) are untouched.

## Out of scope
Skill rewards and the character library (INK-43 step 6b), a drawn campaign map with armies,
and Edo or Forest campaigns. The history shown is general knowledge, kept short and neutral.

## Plan
- [x] **0. Docs:** this spec, ADR 0030, `docs/architecture/campaigns.md`.
- [x] **1. Contract:** `contracts/campaigns.schema.json` and examples; Go and Python tests.
- [x] **2. Rome content:** `worlds/rome/campaigns.json`, referenced by the manifest; conformance test.
- [x] **3. Scout `campaign_ref`:** API request, event payload, state; domain and API tests.
- [x] **4. Client:** world loader reads campaigns; Campaigns tab, theatre status, Launch opens the
  new-expedition dialog prefilled. Proof: node tests and a live check in light and dark.
- [ ] **5. Close:** gate, docs updated, owner review of the content and the wording.

## Log
- 2026-12-21 — opened after the owner's brief on the Expeditions view.
- 2026-12-21 — implemented steps 1-4. Live check (headless Chromium): Rome shows 4 campaigns and 22 theatres, launching Alesia created an expedition with `campaign_ref` `gaul/alesia`, its theatre turned *underway*, and Forest hides the panel. Also found that the Python contract registry lacked `world`; added with `campaigns`. Not done: step 5 (owner review of content and wording), a conquered-state check with a finished expedition (covered by node tests only).
- 2026-12-22 — renumbered from INK-20 to INK-44, because `main` uses INK-20 for another spec; earlier commits still say INK-20.
