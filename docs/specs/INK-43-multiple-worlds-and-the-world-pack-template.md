---
id: INK-43
title: Multiple worlds on one template, with Ancient Rome as the next world
step: qa
status: doing
mode: session
level: high
branch: feature/worlds
repo: agentink
vault: Tickets/INK-43-multiple-worlds-and-the-world-pack-template
created: 2026-12-20
updated: 2026-12-22
tags: [spec/INK-43, step/architect, branch/feature-worlds, status/todo, area/web, area/core]
---
<!-- spec-card -->

# INK-43 — Multiple worlds on one template, with Ancient Rome as the next world

## Summary
Let the owner pick one of several defined **worlds**, each with its own look, vocabulary, story
and map layout, all built to the same **world pack** template. Forest (today), Feudal Japan
(in progress) and **Ancient Rome** (new) are the first three. Scout stops being the setting and
becomes a core *expeditions* capability; the sandbox becomes a core capability of its own.
Reconnaissance: [`swiaty-rekonesans.md`](../research/swiaty-rekonesans.md).
Decision: [ADR 0029](../adr/0029-world-packs-and-core-capabilities.md).
Architecture: [`worlds.md`](../architecture/worlds.md). Art brief:
[`worlds-rome-art-brief.md`](../architecture/worlds-rome-art-brief.md).

## Why
The product has one setting hard-wired into code, API paths, CLI and styles, and a second one
arrives as a field of the village layout. Each new setting costs core changes, and the Scout
sandbox cannot be reused by anything else. Done means: a world is data plus art plus one optional
module, the owner switches worlds in Settings, exactly one is active, and adding Rome needs no core edit.

## What
**In:**
1. The **world pack template**, its JSON Schema, a loader and a conformance test.
2. `forest` and `edo` extracted into packs with no visible change.
3. `GET/PUT /v1/world`, event `WorldSelected`, SSE push, migration of `theme` values, a World row in
   Settings → Interface (INK-41).
4. **Rome** as a pack: theme, nine role sprites, tiles, vocabulary (en, pl), story, map rules.
5. Scout renamed to a neutral *expeditions* capability behind aliases (`/v1/scout/*`, `ink scout`).
6. The sandbox extracted into its own context with world-chosen profiles.
7. *Conquests* (Rome) designed as a world-owned module in a follow-up spec.

**Out:** world editor in the UI, downloadable community worlds, sound, multiplayer, any asset,
name, map or sound from Age of Empires or other commercial games, new sandbox runtimes.

**Constraints (researcher):** panel is zero-build with a strict CSP (INK-41); the active world must
come from the server (INK-16 snap-back race); `rome` is now the default (owner decision 2026-12-21; `forest` was the original default) and existing data keeps
working; the existing World Map view keeps its name; every new dependency needs an ADR and an
`ACKNOWLEDGMENTS.md` entry; art budget per world below 2 MB, matching INK-14.

## Clarify
One round, recommended answer first. The owner did not answer Q1-Q6 one by one but asked for the
whole Rome world to be implemented on its own branch (`feature/worlds`), so the recommended answers
were applied (1a, 2a, 3a, 4a, 5a, 6a) and are recorded here; Q7 was answered by the owner.

1. **Where is the active world stored?**
   a. (Recommended) Per hub, one world for the whole installation.
   b. Per city (project), so cities may differ.
2. **What are Conquests?**
   a. (Recommended) A campaign over missions with an objective, target provinces on the map,
      agents as legions and stages; expeditions remain research.
   b. A new name for expeditions only.
3. **Rename depth for Scout.**
   a. (Recommended) Neutral internal name with `/v1/scout/*` and `ink scout` kept as aliases.
   b. Keep every `scout` name and relabel only the UI.
4. **Switching.**
   a. (Recommended) Live switch without reload, from Settings.
   b. Switch on next start.
5. **Language of world text.**
   a. (Recommended) en and pl for terms and story; Latin names where they help the setting.
   b. en only first.
6. **Who makes the art?** A second agent works from the art brief in its own worktree. Accept
   generated or programmatically drawn art as long as source and licence are recorded?
   a. (Recommended) Yes, with provenance in the manifest and your review before merge.
   b. Only hand-made or licensed art.

## Characters and skills (owner round 2, 2026-12-20)
Scout is not a place but **skills**, acquired by **characters**; characters are LLM models and agents.

**What exists today (researcher, from the code):** an *agent profile* (`profiles.json`: `binary`,
`args`, `model_flag`, `default_model`, `allowed_models`, effort, default workflow) is a CLI plus the
models it may use; a mission picks a profile and a model at launch and keeps no identity afterwards
(no name, portrait, history or per-agent skills). The Steward's *providers* (`ProviderConfig`, ADR 0018)
are a second, unrelated list of models. *Skills* are rules in `skills.json` that inject read-first
preambles by project type, tag or workflow, backed by `.agents/skills`; they belong to no agent.
Scout's *equipment vault* holds tools and tokens. Expeditions produce reports.

**Decided by the owner:**
- Skills come from **both sources**: expeditions (research) and completed missions / the owner's
  decisions (INK-9 memory), each skill keeping its origin.
- Skills live in a **shared library** and are **assigned** to characters, who master them with a level.
- The **world gives look and names** only (Rome: legionaries, centurions, training); characters and
  skills are the same core entities in every world.

**Decided (Clarify 7, owner, 2026-12-20): option a.** A *character* is
a. A persistent character = an agent profile plus a chosen model, with name, portrait,
   class, assigned skills and mission history; the same pair is the same character. Steward
   providers stay configuration.
Rejected: model as race with agent as character (larger data model); agents only.

## Plan
- [x] **0. Contract:** `contracts/world.schema.json` and examples; schema tests. Proof: `just contracts`.
- [x] **1. Loader and conformance test** over a minimal pack; failing test first.
- [x] **2. Extract `forest`** into a pack, no visual change. Proof: web tests and a screenshot diff.
- [x] **3. Extract `edo`;** migrate `theme` values. Proof: village tests.
- [x] **4. World API and event:** `GET/PUT /v1/world`, `WorldSelected`, SSE. Proof: handler tests.
- [x] **5. Settings row and live switch.** Proof: live check at 1440 and 600 px, light and dark.
- [x] **6. Rome pack** from the art brief; vocabulary and story. Proof: conformance test passes.
- [ ] **6b. Characters and skill library (core):** after Clarify 7. Character entity, skill library with origin and level, assignment; world supplies portraits, classes and names.
- [ ] **7. Expeditions rename behind aliases.** Proof: old API paths and CLI still pass their tests.
- [ ] **8. Sandbox extraction** with profiles. Proof: runner tests unchanged, new profile test.
- [ ] **9. Conquests spec** (separate), then build.
- [ ] **10. Full `just gate`** on `feature/worlds` (test, lint, provenance) plus `just race`; only the parts were run so far.
- [ ] **11. Live check of the Edo pack** (light and dark, switch from and to Forest); only Forest and Rome were checked in a browser.
- [ ] **12. Console-clean assertion:** the stray 404 is `/favicon.ico` (the hub serves none, pre-existing); add a favicon or whitelist it, then assert a clean console in the live check.
- [ ] **13. Rome art fixes:** world map, centurion (flat, not isometric), guildboard, gate, garrison, windmill, road, bridge, rock, statue, column ruin. Proof: side-by-side sheet against Edo sprites, light and dark.
- [x] **15. World map per world:** image and six pin slots come from the manifest (`map.worldMap`, `map.worldMapSlots`); `WorldSelected` was missing from both SSE event lists and is now registered (a change made in another panel did not reach open panels). Proof: live check in headless Chromium, node tests.
- [ ] **14. Clarify answers:** Q1-Q6 were applied as recommended without a per-question answer; ask the owner to confirm or change them.

**Gate rows:** G1 `just gate`; G2 `node --test internal/web/tests/*.test.mjs`; G3 every pack passes
conformance; G4 no inline style or HTML-string sink in any pack; G5 switching worlds never reverts
(regression test for INK-16); G6 asset size budget and provenance entries present.

## Log
- 2026-12-20 — opened from the owner's request: several worlds on one template, Rome as the next
  world, Scout replaced by conquests and expeditions, a second agent produces the art.
- 2026-12-20 — implemented steps 0-6 on `feature/worlds`: `contracts/world.schema.json` (Go and Python
  prove the examples), packs `forest`, `edo`, `rome` under `internal/web/assets/worlds/`, the
  registry and controller (`app/worlds.js`, `app/world-controller.js`), the Go context
  `internal/worlds` (`GET/PUT /v1/world`, event `WorldSelected`, state rebuilt from the log),
  Rome in the village generator, a World row in Settings, Rome art from the art agent.
  Deviations: terms live inline in `world.json` (not `i18n/*.json`); a layout keeps its shape across
  worlds and props are substituted by family; the village theme is now the hub's active world;
  unedited default building names follow the world (this also renames them in Edo).
  Not built here: 6b characters and skills, 7 expeditions rename, 8 sandbox extraction,
  9 Conquests (the Rome pack only relabels the Scout views and lists the `conquests` capability).
- 2026-12-21 — default world changed from forest to rome (owner request); fresh hubs start in Rome, saved selections are unchanged.
- 2026-12-22 — renumbered from INK-19 to INK-43, because `main` uses INK-19 for another spec; earlier commits still say INK-19.
