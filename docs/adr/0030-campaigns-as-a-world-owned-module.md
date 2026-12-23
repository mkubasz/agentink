# 0030 — Campaigns as a world-owned module on top of Scout expeditions

- **Status:** proposed
- **Date:** 2026-12-21
- **Spec:** INK-44; builds on ADR 0029 (world packs)

## Context
ADR 0029 made worlds data and kept Scout as a core *expeditions* capability. Giving Rome only new
labels for the Scout lab did not fit the setting. Rome needs its own structure: wars and the growth
of the city as campaigns.

## Decision
1. **Campaigns are content of the world pack** (`campaigns.json`, validated by
   `contracts/campaigns.schema.json`). A world without it has no campaigns module.
2. **Core owns the engine.** An expedition gains an optional `campaign_ref`
   (`<campaign>/<theatre>`). Core never knows what a campaign is; it stores the string.
3. **Status is derived**, not stored: theatre open, underway or conquered, computed in the client
   from the expeditions list. No new event and no second source of truth.
4. **The view belongs to the world**: a Campaigns tab shown only for worlds that declare the
   capability; the Scout tabs remain.
5. Content is short, neutral and general knowledge; names and dates are checkable.

## Consequences
- Adding Gallic Wars to another world is a JSON file, not a core change.
- A deleted campaign leaves expeditions with a dangling ref; they stay valid and show as unlinked.
- A theatre with several expeditions is conquered when any one completed.

## Rejected
- A separate campaign event stream and projection: more state, no benefit while status is derivable.
- Hard-coding Rome's history in the client: repeats the problem ADR 0029 removed.
