# Art brief: Ancient Rome world pack

For INK-43. Written for the agent that produces the visuals. Read
[`worlds.md`](worlds.md) first. Language of this file: English.

## Goal
Create the complete visual set of the **Ancient Rome** world pack in the same style and format as the
existing worlds, so the renderer needs no code change to draw it.

## Reference (read, do not copy)
Look at `internal/web/assets/sprites/edo/*.webp`, `internal/web/assets/tiles/edo/*.webp` and
`internal/web/assets/tiles/forest/*.webp`: painterly isometric pixel-art, soft shading, 3/4 view,
transparent background. Match their scale, light direction (top-left) and outline weight.
Age of Empires is a mood reference only (stone, terracotta, marble, bustling settlements). Do not
reproduce any asset, building design, name, UI element or sound from that game or any other
commercial game. Every file must be original work.

## Deliverables (all under `internal/web/assets/worlds/rome/`)

**Building sprites, 210x210 px, WebP with alpha, one per role (`sprites/<role>.webp`):**

| Role | Roman building | Notes |
|---|---|---|
| `forge` | Fabrica / armamentarium | smithy with a chimney, shields and gladii on racks |
| `garrison` | Castra gate and barracks | palisade, red banner |
| `gate` | Triumphal arch (Porta) | marble arch, gilded inscription band |
| `guildboard` | Album / notice board in the Forum | stone plinth, wooden tablets |
| `library` | Tabularium | columned hall, scroll niches |
| `oak` | Sacred grove (Lucus) with a small shrine | stone pines or an old oak, altar |
| `posthouse` | Mansio of the cursus publicus | roadside inn with stables and a milestone |
| `watchtower` | Specula tower | stone tower with a beacon brazier |
| `windmill` | Aqueduct arch with a water wheel | no windmill in Rome: use the aqueduct |

**Terrain tiles, WebP with alpha:** ground tiles 240x260 px (`grass`, `grass-alt`, `dirt`, `plaza`
(marble forum paving), `road` (paved Roman road, basalt), `water`, `bridge` (stone arch bridge));
props 200x220 px (`cypress`, `umbrella-pine`, `olive`, `rock`, `statue`, `column-ruin`).

**Island texture and map:** `img/island-empty.jpg` (the empty floating island, same framing as
`img/pixel-island-empty.jpg`, Mediterranean look) and `img/world-map.jpg` (Roman provinces, sea,
parchment edges, six clear slots as in the current `world-map.jpg`).

**Characters and icons:** `sprites/character.webp` (a centurion, the Scout counterpart, 210x210),
and 64x64 icons for the rail: `icons/expeditions.webp`, `icons/conquests.webp`, `icons/forum.webp`.

**Palette tokens:** a proposal in `palette.json` with light and dark values for background,
surface, text, primary (one terracotta/imperial red used for primary actions only), accent
(marble and bronze), and an agent surface colour distinct from the primary. Contrast must reach
WCAG AA for text.

## Rules
1. **Size budget:** all Rome assets together under 2 MB.
2. **Provenance:** write `PROVENANCE.md` listing, for every file, how it was made (tool, script,
   prompt or hand-drawn), the date and the licence. If you generate art with a program, commit the
   script under `scripts/world-art/rome/` so it can be reproduced.
3. **No text baked into images** (labels are rendered by the panel in en and pl).
4. **Check before you finish:** run a script that loads every file, verifies the dimensions above and
   the alpha channel, and prints the total size; record its output in `PROVENANCE.md`.
5. **Do not touch** `internal/web/assets/` outside `worlds/rome/`, the Go code, or other worlds.
6. Do not commit; leave the work in your worktree for review.

## Out of scope
The manifest, vocabulary, story and renderer parameters are written by the core team after the
template exists. Your files are referenced from the manifest by path.
