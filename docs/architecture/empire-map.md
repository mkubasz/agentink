# Empire map

Architecture note for INK-21.

```
world.json --empireMap--> empire-cities.json --image--> empire-map.jpg (label-free)
campaigns.json theatre.place ------------------------> place id
expeditions (campaign_ref) --derived status--> marker colour + card
```

- **Assets:** one image and one JSON per world; the pack budget is 100 MiB (raised from 2 MiB in INK-21 at the owner's request; packs are embedded in the binary, so keep real packs far below it), enforced by `TestWorldPacks`.
- **Projection:** equirectangular over `extent`; places carry baked pixel positions plus lon/lat.
- **Viewport:** state `{ scale, x, y }`, stage drawn with `translate(x, y) scale(scale)`; minimum scale makes the
  image cover the viewport (full width), maximum is 6x the fitted scale. See `app/map-viewport.js`.
- **Markers:** inside the stage, counter-scaled by `1/scale` so labels keep their size; tiers by zoom ratio.
- **CSP:** positions are set through the CSSOM, never `style` attributes.
- **Why DOM and not PixiJS:** a hundred markers and one image need no GPU scene graph, and DOM gives focus,
  labels and translation for free. Revisit if markers pass a few hundred.
