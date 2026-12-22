# Empire map

Architecture note for INK-45.

```
world.json --empireMap--> empire-cities.json --image--> empire-map.jpg (label-free)
campaigns.json theatre.place ------------------------> place id
expeditions (campaign_ref) --derived status--> marker colour + card
```

- **Assets:** one image and one JSON per world; the pack budget is 100 MiB (raised from 2 MiB in INK-45 at the owner's request; packs are embedded in the binary, so keep real packs far below it), enforced by `TestWorldPacks`.
- **Projection:** equirectangular over `extent`; places carry baked pixel positions plus lon/lat.
- **Viewport:** state `{ scale, x, y }`, stage drawn with `translate(x, y) scale(scale)`; minimum scale makes the
  image cover the viewport (full width), maximum is 6x the fitted scale. See `app/map-viewport.js`.
- **Markers:** inside the stage, counter-scaled by `1/scale` so labels keep their size; tiers by zoom ratio.
- **CSP:** positions are set through the CSSOM, never `style` attributes.
- **Why DOM and not PixiJS:** a hundred markers and one image need no GPU scene graph, and DOM gives focus,
  labels and translation for free. Revisit if markers pass a few hundred.

## Cities and tabs (INK-48)

- The World Map view shows only this map; the settlements mode is gone for worlds with an empire map.
- A city is a project with an optional `place` (place id, ADR 0032); the Add City dialog picks it from a list or the map.
- Campaigns, characters and theatre launching live in the Campaigns tab; Expeditions keeps real expeditions and the own-mission form.
- The initial zoom is 20% below the fitted scale so the territory is visible with margin; the minimum zoom still covers the viewport.
