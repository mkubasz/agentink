# Worlds: core capabilities and world packs

Status: proposed (INK-19, ADR 0029). Describes the target shape; nothing here is built yet.

## Vocabulary

| Term | Meaning |
|---|---|
| **World** (code name `realm`) | One complete setting: look, vocabulary, story and map layout. Exactly one is active at any time. |
| **World pack** | The data and assets of one world, built to one template. `forest`, `edo`, `rome`. |
| **Capability** | A world-agnostic function of the product: missions, inbox, specs, orders, knowledge, steward, **expeditions**, **sandbox**. |
| **Role** | A stable name a world must fill: the nine building roles, terrain kinds, character, nav entries. |

The existing **World Map** view (cities, `app/world-map.js`) is unrelated and keeps its name.

## Split: core and world

```
                 core (identical in every world)               world pack (per world)
 Go     missions, events, workflow, steward, knowledge,        manifest, story, vocabulary,
        orders, specs, expeditions engine, sandbox runner      map rules, sandbox profile
 Web    shell, views, settings, ui-primitives, i18n engine,    theme tokens, sprites, tiles,
        renderer engine (terrain/sprite pipeline)              renderer parameters, copy
 Data   event log, project data, steward config                the active world id (one event)
```

Rules:
1. Core never names a world. It asks the active pack for a **role**, a **term** or a **token**.
2. A world never reaches into core internals. It declares data, and may ship one small ES module
   that implements the renderer contract.
3. A world may enable, rename or hide a capability. It may add **one world-owned module** when it
   needs a capability the core lacks (Rome: *Conquests*).

## World pack template (every world, same shape)

```
internal/web/assets/worlds/<id>/
  world.json        manifest, validated by contracts/world.schema.json
  theme.css         custom-property tokens only (CSP: no inline styles)
  sprites/*.webp    one file per building role
  tiles/*.webp      terrain and prop tiles
  index.js          optional: renderer parameters and the world-owned module
```

Terms and story text live inline in `world.json` (`terms.en`, `terms.pl`); a term key must already exist in the panel's i18n table, and a world overrides only the keys it names. `world.json` fields: `id`, `name`, `era`, `version`, `requires` (core contract version),
`capabilities` (enabled, with `term` keys), `layout` (rail order, default view, hidden views),
`theme` (palette light/dark, font stack), `map` (biome, grid bounds, role → sprite, terrain
generator parameters), `story` (premise, characters, chapters, event flavour), `sandbox`
(policy preset and lab template ids), `assets` (path, size, licence and provenance for each file).

A **conformance test** walks every pack: the manifest validates, every referenced asset exists and
fits the size budget, every role is filled, every core term key exists in en and pl, themes define
every required token, and no pack uses an inline style or HTML-string sink.

## Selection and persistence

- Server is the source of truth: `GET /v1/world` and `PUT /v1/world`, event `WorldSelected`
  appended to the event log (ADR 0005), pushed over SSE. The browser never decides on its own
  (the INK-16 theme snap-back race came from exactly that).
- Always exactly one world; default `rome` (was `forest`; changed 2026-12-21, existing selections are kept). Existing `theme: forest|edo` values in
  `.agentink/village.json` migrate to the world id on first read.
- Switching re-renders in place: `data-world` on `<html>`, theme stylesheet swapped, pack module
  imported dynamically, views re-render from the new vocabulary.

## Characters and skills (core)

| Entity | Meaning |
|---|---|
| Character | A persistent agent profile plus model, with name, portrait, class, skills and mission history. |
| Skill | A reusable capability in a shared library; origin is an expedition, a completed mission or an owner decision. |
| Assignment | A character masters a skill at a level. |

Today profiles (`profiles.json`), Steward providers and skills rules (`skills.json`) are separate lists
with no identity; the character entity joins profile and model and the skill library replaces ad-hoc
injection rules over time. A world only maps classes, portraits and names onto these entities.

## Expeditions, conquests and the sandbox

- **Expeditions** are today's Scout engine (topic, plan, waypoints, report, equipment) under a neutral
  name. API paths `/v1/scout/*` and `agentink-cli scout` stay as aliases. A world supplies the terms
  (Forest: *Scout*, Rome: *Expedition*).
- **Conquests** (Rome) are a world-owned module on top of core missions: a campaign has an
  objective, target *provinces* on the map, *legions* (agents) and stages. Detailed design is a
  separate spec once the template exists.
- **Sandbox** becomes its own core capability. The `SandboxRunner` interface, the OpenShell runner and
  the policy builder move out of `internal/scout` into a neutral context. A world picks a
  **sandbox profile** (policy preset, lab template, terms) but never its own runtime.

## Art pipeline

Assets come from a separate art task against the template in
[`worlds-rome-art-brief.md`](worlds-rome-art-brief.md). Inspiration from Age of Empires is
stylistic only: no assets, names, sounds or maps from that game.

## Adding a world

1. Create `internal/web/assets/worlds/<id>/world.json` and the art, following the template above.
2. Add the id to `KNOWN_WORLD_IDS` in `app/worlds.js` and to `Known()` in `internal/worlds/domain`.
3. Add a theme to `internal/projects/village` if the world needs its own props.
4. Run `node --test internal/web/tests/*.test.mjs` and `go test ./internal/web ./internal/worlds/... ./contracts/...`;
   the conformance tests fail until the pack is complete.

## Layouts across worlds

A stored village layout keeps its geometry when the world changes; only the skin changes. Ground
textures follow the tile kind, building sprites and default names follow the role, and a prop the new
world does not have is replaced by one of the same family (tree, shrub, rock, feature), chosen by a tile
hash so it is stable. Names the owner typed are never rewritten.
