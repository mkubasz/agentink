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
