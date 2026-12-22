# 0029 — World packs and core capabilities

- **Status:** proposed
- **Date:** 2026-12-20
- **Spec:** [INK-19](../specs/INK-19-multiple-worlds-and-the-world-pack-template.md)
- **Builds on:** ADR 0001 (contexts and slices), ADR 0008 (contracts), ADR 0014/0015 (Scout and sandbox), ADR 0026 (Settings)

## Context

AgentInk has one fixed setting, the "Leśny zielnik" forest village with Scout expeditions, and a
second one in progress (Feudal Japan, today a `theme` field of a project's village layout). The
owner wants several complete worlds, the way Age of Empires has civilisations: each with its own
layout, story and look, chosen from a defined list, exactly one active at a time. The next world is
ancient Rome, where Scout becomes *conquests and expeditions*. Scout's code (97 files) names the
setting in API paths, CLI, events and styles, and the Scout sandbox is a generic isolation feature
trapped in that context.

## Decision

1. **A world is a pack built to one template**: `world.json` (validated by
   `contracts/world.schema.json`), theme tokens, i18n terms and story, sprites and tiles, and an
   optional small ES module. All worlds, including `forest` and `edo`, use the same template; a
   conformance test enforces it.
2. **Core and world are split by role, not by file.** Core asks the active pack for a role, a term
   or a token and never names a world. A pack never imports core internals.
3. **Capabilities are core.** Scout becomes the neutral *expeditions* capability; its API paths and
   CLI stay as aliases. A world supplies terms, not behaviour.
4. **The sandbox becomes a core capability** with its own context. `SandboxRunner`, the OpenShell
   runner and the policy builder move out of `internal/scout`; worlds choose a *sandbox profile*.
5. **A world may own one module** for a function the core lacks (Rome: *Conquests*), designed in
   its own spec after the template exists.
6. **The server holds the active world.** `GET/PUT /v1/world`, event `WorldSelected`, SSE push;
   default `rome` (changed from `forest` at the owner's request on 2026-12-21; an existing selection is kept); the old `theme` values migrate to world ids. The code name is `realm`, the UI
   word is "World"; the existing **World Map** view keeps its name.
7. **Assets are original.** The Age of Empires inspiration is stylistic only. Each asset records its
   source and licence in the manifest.

8. **Characters and skills are core entities.** A *character* is a persistent pair of an agent
   profile and a chosen model, with a name, portrait, class, assigned skills and mission history; the
   same pair is the same character. Steward providers stay configuration. *Skills* live in a shared
   library, each with an origin (an expedition, a completed mission or an owner decision) and are
   assigned to characters with a mastery level. Worlds give portraits, classes and names only.

## Alternatives

- **Worlds as CSS themes only:** rejected; vocabulary, story, map rules and capability naming differ.
- **One Go package per world:** rejected for the first iterations; data plus one JS module covers
  Forest, Edo and Rome and keeps core free of world imports.
- **Rename Scout everywhere now:** rejected; aliases keep CLI, API and saved data working.
- **Leave the sandbox inside Scout:** rejected; Conquests and later worlds need it too.

## Consequences

- A new JSON Schema, a registry, three packs, a conformance test and two endpoints.
- Scout code is renamed in steps behind aliases; the sandbox move touches `internal/scout`,
  `internal/app` and `cmd/agentink-cli`.
- Art becomes a per-world deliverable with a size budget and provenance entries.
- Every new world costs data and art, not core changes.
