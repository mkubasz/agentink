# Provenance: Ancient Rome world pack (INK-19)

Date: 2026-12-20. Licence of every file: original work of this repository (same licence as the repository);
no third-party, stock, AI-image-model or commercial-game material was used or consulted for content.
Age of Empires was a mood reference only (stone, terracotta, marble); nothing was copied.
The existing edo/forest assets were looked at only to match scale, light direction (top-left) and outline weight.

Tool: hand-written Python 3 scripts using Pillow and numpy (no image-generation model, no downloads other than
those two pip packages). Everything is drawn programmatically (isometric polygons, ellipses, procedural noise),
then upscaled 2x with nearest-neighbour for the pixel-art look. All randomness is seeded, so a rebuild is reproducible:

    cd scripts/world-art/rome && PYTHON=<python with Pillow+numpy> ./build.sh

| Files | Script | How |
|---|---|---|
| palette.json | scripts/world-art/rome/palette.py | token proposal; WCAG AA contrast computed by the script (min ratio listed inside the file) |
| sprites/{forge,garrison,gate,guildboard,library,oak,posthouse,watchtower,windmill}.webp | buildings.py (+ lib.py) | isometric boxes, gable/pyramid roofs, columns, arches, masonry joints, grain, auto outline; 105x105 drawn, 2x |
| sprites/character.webp | misc.py | centurion drawn from flat polygons (front 3/4, not isometric) |
| icons/{expeditions,conquests,forum}.webp | misc.py | 32x32 drawn, 2x |
| tiles/{grass,grass-alt,dirt,plaza,road,water,bridge}.webp | tiles.py | per-pixel surface function over a floating-island block, noise rock skirt, waterfall; bridge adds a 3D box deck |
| tiles/{cypress,umbrella-pine,olive,rock,statue,column-ruin}.webp | tiles.py | blobs, polygons and boxes |
| img/island-empty.jpg | island.py | same renderer at island scale, props from tiles.py shrunk and placed |
| img/world-map.jpg | map.py | original work, fully procedural: numpy-noise Mediterranean-style coast with bay, paved roads with milestones, river with arched bridges, aqueduct, walled towns, castra, cypress/umbrella pines/olive groves/vineyards, lighthouse, triremes, compass rose, SPQR cartouche (letters drawn as strokes, no font); six flat empty site patches at 39/19, 17/28, 61/31, 22/65, 44/60, 65/70 percent |
| img/empire-map.jpg (4096x2304, 1082784 B) | empire.py (+ empire_geo.py, empire_places.py, lib-free) | original work, fully procedural Imperium map: equirectangular, 12W-48E, 27N-60N. Coastlines, islands, lakes, rivers, mountain ranges, deserts, forests, the Roman Empire of about 117 AD (plus Trajan's short-lived eastern gains, lighter) and the main Roman roads are hand-written longitude/latitude polylines from general geographic knowledge (no map data, atlas scan or tracing was used), smoothed with Catmull-Rom splines and roughened with fractal wobble; relief is a numpy hillshade plus drawn hill glyphs, trees, olives and triremes. No text anywhere in the image |
| empire-cities.json (40874 B) | empire.py (+ empire_places.py) | marker data (id, en/pl name, lon/lat, kind, tier 1-3, pixel x/y computed by the same projection the script draws with); validates against contracts/empire-map.schema.json. Place coordinates are general geographic knowledge; Thebae is the Boeotian Thebes because Egyptian Thebes (25.7N) lies below the map edge |

No text is baked into any image except the stroke-drawn SPQR on the world-map cartouche (letters drawn by map.py, no font file).

## Verification output (scripts/world-art/rome/verify.py)

```
ok   icons/conquests.webp               64x64 RGBA      1586 B 
ok   icons/expeditions.webp             64x64 RGBA      1712 B 
ok   icons/forum.webp                   64x64 RGBA       992 B 
ok   img/island-empty.jpg               1344x756 RGB     109818 B 
ok   img/world-map.jpg                  1344x756 RGB     215398 B 
ok   palette.json                           1498 B
ok   sprites/character.webp             210x210 RGBA      4876 B 
ok   sprites/forge.webp                 210x210 RGBA      4476 B 
ok   sprites/garrison.webp              210x210 RGBA      4110 B 
ok   sprites/gate.webp                  210x210 RGBA      6436 B 
ok   sprites/guildboard.webp            210x210 RGBA      3910 B 
ok   sprites/library.webp               210x210 RGBA      4980 B 
ok   sprites/oak.webp                   210x210 RGBA      4562 B 
ok   sprites/posthouse.webp             210x210 RGBA      4278 B 
ok   sprites/watchtower.webp            210x210 RGBA      4498 B 
ok   sprites/windmill.webp              210x210 RGBA      4518 B 
ok   tiles/bridge.webp                  240x260 RGBA      7774 B 
ok   tiles/column-ruin.webp             200x220 RGBA      2638 B 
ok   tiles/cypress.webp                 200x220 RGBA      1576 B 
ok   tiles/dirt.webp                    240x260 RGBA      5504 B 
ok   tiles/grass-alt.webp               240x260 RGBA      5302 B 
ok   tiles/grass.webp                   240x260 RGBA      5692 B 
ok   tiles/olive.webp                   200x220 RGBA      2690 B 
ok   tiles/plaza.webp                   240x260 RGBA      7768 B 
ok   tiles/road.webp                    240x260 RGBA      6092 B 
ok   tiles/rock.webp                    200x220 RGBA      2374 B 
ok   tiles/statue.webp                  200x220 RGBA      2468 B 
ok   tiles/umbrella-pine.webp           200x220 RGBA      2498 B 
ok   tiles/water.webp                   240x260 RGBA      7336 B 
files: 29  total: 437360 B = 0.42 MiB (budget 2 MiB)  OK
```

## Characters (portraits and figures)

Original work, generated by `scripts/world-art/rome/characters.py` (Pillow + numpy, reuses `lib.py`; no external or downloaded
artwork, no image model, no font). Eight characters (Caesar, Cleopatra VII, Hannibal Barca, Marcus Aurelius, centurion, legionary,
Carthaginian warrior, Gaul), each as `portrait-<id>.webp` (256x256 bust, 128x128 drawn then 2x nearest-neighbour) and
`figure-<id>.webp` (210x210 standing figure, 105x105 drawn then 2x, soft ground shadow). Shapes are shaded polygons with four-tone
top-left lighting (same direction as the buildings) and an auto outline. Costume details follow general historical knowledge only.
Descriptions live in `characters.json` (6515 B, validated by `contracts/characters.schema.json`). Licence: original work (project).

| File | Bytes |
|---|---|
| characters/ total | 95958 B |

## Explorers (1998-style sprites)

All sprites under `explorers/` are generated by `scripts/world-art/rome/explorers.py`
(Python, Pillow, numpy; reuses `lib.py` for isometric solids and the shared palette).
No external artwork, no image-generation model, no text in any image. The look
(small isometric sprites, hard dark outline, three flat tones per colour, light from
the top left, at most 24 colours per sprite) is a style target only; the shapes,
names and colours are original.

- Regenerate: `python scripts/world-art/rome/explorers.py internal/web/assets/worlds/rome/explorers`
- Format: lossless WebP, folder about 17 KB (budget 260 KB).
- `-sw` and `-nw` frames are exact horizontal mirrors of `-se` and `-ne`.
- Licence: original work, same as the repository.

## Landmarks

`landmarks/*.webp` (22 sprites, 384x384, WebP quality 82) and `landmarks.json` were generated by
`scripts/world-art/rome/landmarks.py` (helpers in `landmarks_lib.py`, built on `lib.py`).
Everything is original procedural art written for AgentInk with Python, Pillow and numpy: no external
artwork, no image-generation model, no text in images. Building shapes follow general historical forms
(Colosseum, Pantheon, Pharos, Cothon, Giza and so on); no game or third-party asset was copied or traced.
Age of Empires IV was used only as a mood and quality target. Projection: 2:1 isometric, light from the top left.
Licence: same as the repository.

Characters redrawn at higher quality (INK-21): portraits 512x512, figures 384x384, three-quarter view; `characters.py` now also needs scipy.

| file | size |
|---|---|
| characters/figure-caesar.webp | 9698 B |
| characters/figure-carthaginian.webp | 10252 B |
| characters/figure-centurion.webp | 10870 B |
| characters/figure-cleopatra.webp | 8618 B |
| characters/figure-gaul.webp | 10162 B |
| characters/figure-hannibal.webp | 9838 B |
| characters/figure-legionary.webp | 10724 B |
| characters/figure-marcus-aurelius.webp | 9196 B |
| characters/portrait-caesar.webp | 16418 B |
| characters/portrait-carthaginian.webp | 12846 B |
| characters/portrait-centurion.webp | 19904 B |
| characters/portrait-cleopatra.webp | 14412 B |
| characters/portrait-gaul.webp | 17290 B |
| characters/portrait-hannibal.webp | 15834 B |
| characters/portrait-legionary.webp | 14434 B |
| characters/portrait-marcus-aurelius.webp | 14710 B |

## Maps repainted (INK-21)

| Asset | Bytes | Method | External data |
|---|---|---|---|
| `img/empire-map.jpg` (4096x2304, no text) | 1931054 | Generated by `scripts/world-art/rome/empire.py` (+ `empire_geo.py`, `empire_places.py`, `paint.py`): hand-written lon/lat geography, domain-warped coast, multi-octave noise terrain, noise relief and hillshade, painted canopy, dunes, patchwork fields, deltas, foam and shallow-water gradients, sparse ships and caravans. Python, Pillow, numpy. | none; no downloaded artwork, map data or image model |
| `img/world-map.jpg` (2688x1512) | 863101 | Generated by `scripts/world-art/rome/map.py` (+ `paint.py`, `lib.py`): procedural painted terrain and sea, drawn Roman province features at 2x. Python, Pillow, numpy. | none; no downloaded artwork, map data or image model |

`empire-cities.json` is unchanged (byte-identical). Reproduce: `python empire.py <pack-dir>`, `python map.py <out.jpg>`.
