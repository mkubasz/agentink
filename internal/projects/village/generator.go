package village

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Supported procedural village island layout styles.
const (
	StyleCrossroads = "crossroads"
	StyleCrescent   = "crescent"
	StyleCitadel    = "citadel"
	StyleClearing   = "clearing"
	StyleTwinLanes  = "twin-lanes"

	bTypePosthouse  = "posthouse"
	bTypeGuildboard = "guildboard"
	bTypeWatchtower = "watchtower"
	bTypeWindmill   = "windmill"
	bTypeForge      = "forge"
	bTypeGate       = "gate"
	bTypeOak        = "oak"
	bTypeGarrison   = "garrison"
	bTypeLibrary    = "library"

	bLabelPosthouse = "Post House"
	bLabelGarrison  = "Garrison"

	roleBacklog = "backlog"
	roleDone    = "done"
)

type gridCoord struct {
	x int
	y int
}

type stylePreset struct {
	info api.VillageStyleInfo
}

var villageStylePresets = []stylePreset{
	{
		info: api.VillageStyleInfo{
			ID:          StyleCrossroads,
			Label:       "Crossroads Square",
			Description: "Central workshop square with radial cobblestone avenues reaching every corner.",
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleCrescent,
			Label:       "Harbor Crescent",
			Description: "Semicircular rim of stage halls curving around an open southern meadow and stream.",
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleCitadel,
			Label:       "Hilltop Citadel",
			Description: "Fortified northern ridge of workflow towers above a southern Garrison & Post courtyard.",
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleClearing,
			Label:       "Forest Clearing",
			Description: "Organic perimeter of woodland halls ringing a sunlit central glade and spring.",
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleTwinLanes,
			Label:       "Twin Boulevards",
			Description: "Two parallel avenues separating discovery & planning halls from forge & QA gates.",
		},
	},
}

// LayoutStyles returns metadata for all supported procedural village archetypes.
func LayoutStyles() []api.VillageStyleInfo {
	out := make([]api.VillageStyleInfo, 0, len(villageStylePresets))
	for _, p := range villageStylePresets {
		out = append(out, p.info)
	}

	return out
}

// GenerateLayout deterministically builds a rule-compliant procedural village
// layout using the default Forest Herbarium theme.
func GenerateLayout(seed, style string, wf *api.WorkflowDefinition) api.VillageLayout {
	return GenerateLayoutWithTheme(seed, style, ThemeForest, wf)
}

// GenerateLayoutWithTheme deterministically builds a dynamic-size, rule-compliant
// procedural village layout (terrain, terraces, river/pond, bridges, plaza,
// buildings spaced >= 1 full tile apart in all 8 directions, roads, and biome props).
func GenerateLayoutWithTheme(seed, style, theme string, wf *api.WorkflowDefinition) api.VillageLayout {
	normTheme := NormalizeTheme(theme)
	if normTheme == "" {
		normTheme = ThemeForest
	}

	rng := newSplitMix(seed + "|" + strings.ToLower(strings.TrimSpace(style)) + "|" + normTheme)
	preset := pickStylePreset(style, rng)
	roster := buildVillageRoster(wf)
	size := GridSizeForBuildingCount(len(roster))

	terrain := generateTerrainGrid(size, preset.info.ID, normTheme, rng)
	plazaTiles, hub := carvePlaza(terrain, size, preset.info.ID, normTheme)

	buildings, ok := placeBuildingsWithRules(roster, terrain, size, preset.info.ID, hub, plazaTiles, rng)
	if !ok {
		// Rare fallback for very dense rosters: shrink water to a small corner pond and retry.
		clearWaterTiles(terrain, size)
		plazaTiles, hub = carvePlaza(terrain, size, preset.info.ID, normTheme)
		buildings, _ = placeBuildingsWithRules(roster, terrain, size, preset.info.ID, hub, plazaTiles, rng)
	}

	occupied := make(map[gridCoord]bool, len(buildings))
	for _, b := range buildings {
		occupied[gridCoord{b.GX, b.GY}] = true
	}

	roads := buildSmartRoadsAndBridges(buildings, hub, plazaTiles, terrain, size, occupied)

	roadSet := make(map[gridCoord]bool, len(roads))
	for _, r := range roads {
		if gx, gy, err := parseCoordPairBounds(r, size); err == nil {
			roadSet[gridCoord{gx, gy}] = true
		}
	}

	decorateBiomeProps(terrain, size, normTheme, buildings, occupied, roadSet, plazaTiles, rng)

	tiles := flattenTerrainGrid(terrain, size)

	clean, err := ValidateAndNormalize(api.VillageLayout{
		GridSize:  size,
		Theme:     normTheme,
		Style:     preset.info.ID,
		Seed:      trimRunes(strings.TrimSpace(seed), maxSeedLen),
		Buildings: buildings,
		Roads:     roads,
		Tiles:     tiles,
	})
	if err != nil {
		return fallbackSafeLayout(roster, size, normTheme, preset.info.ID, seed)
	}

	return clean
}

// DecorateLegacyTerrain adds non-intrusive procedural scenery (perimeter trees,
// flowers, and small accents) to a legacy village layout that lacked terrain tiles,
// without moving any existing buildings or roads.
func DecorateLegacyTerrain(layout api.VillageLayout, seed string) api.VillageLayout {
	size := layout.GridSize
	if size < MinGridSize {
		size = MinGridSize
	}

	theme := NormalizeTheme(layout.Theme)
	if theme == "" {
		theme = ThemeForest
	}

	rng := newSplitMix("legacy|" + seed + "|" + theme)
	terrain := makeTerrainGrid(size)

	occupied := make(map[gridCoord]bool, len(layout.Buildings))
	for _, b := range layout.Buildings {
		occupied[gridCoord{b.GX, b.GY}] = true
	}

	roadSet := make(map[gridCoord]bool, len(layout.Roads))
	for _, r := range layout.Roads {
		if gx, gy, err := parseCoordPairBounds(r, size); err == nil {
			roadSet[gridCoord{gx, gy}] = true
		}
	}

	// Mark an open center tile as plaza if unoccupied.
	plazaTiles := make(map[gridCoord]bool)
	cx, cy := size/2, size/2

	for dy := -1; dy <= 0; dy++ {
		for dx := -1; dx <= 0; dx++ {
			c := gridCoord{cx + dx, cy + dy}
			if inBounds(c, size) && !occupied[c] {
				terrain[c.y][c.x].Kind = TilePlaza
				plazaTiles[c] = true
			}
		}
	}

	decorateBiomeProps(terrain, size, theme, layout.Buildings, occupied, roadSet, plazaTiles, rng)
	layout.Tiles = flattenTerrainGrid(terrain, size)
	layout.Theme = theme

	return layout
}

func makeTerrainGrid(size int) [][]api.VillageTile {
	grid := make([][]api.VillageTile, size)
	for y := range size {
		grid[y] = make([]api.VillageTile, size)
		for x := range size {
			grid[y][x] = api.VillageTile{GX: x, GY: y, Kind: TileGrass}
		}
	}

	return grid
}

func generateTerrainGrid(size int, style, theme string, rng *splitMix) [][]api.VillageTile {
	grid := makeTerrainGrid(size)

	// 1. Elevation terraces (elevation = 1) driven by archetype & theme.
	carveElevationTerraces(grid, size, style, theme, rng)

	// 2. Water feature: meandering river (with rim waterfalls) or tranquil spring pond.
	usePond := style == StyleClearing && rng.intn(100) < 60
	if !usePond && rng.intn(100) < 20 {
		usePond = true
	}

	if usePond {
		carveSpringPond(grid, size, theme, rng)
	} else {
		carveMeanderingRiver(grid, size, style, rng)
	}

	// 3. In Edo theme, add serene mossy garden borders near hills/water.
	if theme == ThemeEdo {
		for y := range size {
			for x := range size {
				if grid[y][x].Kind == TileGrass && hasWaterNeighbor(grid, size, x, y) && rng.intn(100) < 42 {
					grid[y][x].Kind = TileGarden
				}
			}
		}
	}

	return grid
}

func carveElevationTerraces(grid [][]api.VillageTile, size int, style, theme string, rng *splitMix) {
	ridgeDepth := max(2, size/3)
	variant := rng.intn(4)

	for y := range size {
		for x := range size {
			elev := 0
			if terraceRaised(style, x, y, size, ridgeDepth, variant) {
				elev = 1
			}

			// Edo islands favour crisp terraced stonework plateaus.
			if theme == ThemeEdo && elev == 0 && y == 0 && x >= 2 && x <= size-3 && rng.intn(100) < 35 {
				elev = 1
			}

			grid[y][x].Elevation = elev
		}
	}
}

// terraceRaised reports whether the archetype raises tile (x, y) onto the plateau.
func terraceRaised(style string, x, y, size, ridgeDepth, variant int) bool {
	switch style {
	case StyleCitadel:
		return citadelRidge(x, y, size, ridgeDepth, variant)
	case StyleCrescent:
		return crescentRim(x, y, size, ridgeDepth)
	case StyleTwinLanes:
		return twinLaneFlanks(x, y, size, variant)
	case StyleClearing:
		return clearingHillocks(x, y, size)
	default: // StyleCrossroads
		return crossroadsPlateau(x, y, size, ridgeDepth, variant)
	}
}

// citadelRidge is the fortified northern / northwestern terraced ridge.
func citadelRidge(x, y, size, ridgeDepth, variant int) bool {
	return y < ridgeDepth || (y == ridgeDepth && x >= 1 && x < size-1 && (x+variant)%3 != 0)
}

// crescentRim is the curved highland rim around the north-west arc.
func crescentRim(x, y, size, ridgeDepth int) bool {
	return x+y <= ridgeDepth+2 && (x < size-2 && y < size-2)
}

// twinLaneFlanks are two elevated flanks separated by a valley boulevard.
func twinLaneFlanks(x, y, size, variant int) bool {
	if variant%2 == 0 {
		return y <= 1 || y >= size-2
	}

	return x <= 1 || x >= size-2
}

// clearingHillocks are subtle wooded corner hillocks ringing the glade.
func clearingHillocks(x, y, size int) bool {
	return (x <= 1 && y <= 1) || (x >= size-2 && y <= 1) || (x <= 1 && y >= size-2)
}

// crossroadsPlateau is the one corner highland plateau, rotated by seed.
func crossroadsPlateau(x, y, size, ridgeDepth, variant int) bool {
	switch variant {
	case 0:
		return x < ridgeDepth && y < ridgeDepth
	case 1:
		return x >= size-ridgeDepth && y < ridgeDepth
	case 2:
		return x < ridgeDepth && y >= size-ridgeDepth
	default:
		return x+y < ridgeDepth+1
	}
}

func carveMeanderingRiver(grid [][]api.VillageTile, size int, style string, rng *splitMix) {
	// Choose river orientation so it stays scenic without slicing through the central hub.
	horizontal := rng.intn(2) == 0
	if style == StyleCitadel {
		horizontal = true // river flows across the lower valley below the citadel ridge
	}

	if horizontal {
		carveHorizontalRiver(grid, size, style, rng)

		return
	}

	carveVerticalRiver(grid, size, rng)
}

// carveHorizontalRiver runs the river west to east in a band away from the
// center (either the southern or the northern valley).
func carveHorizontalRiver(grid [][]api.VillageTile, size int, style string, rng *splitMix) {
	y := size - 2 - rng.intn(2)
	if style != StyleCitadel && rng.intn(2) == 0 {
		y = 1 + rng.intn(2)
	}

	for x := range size {
		grid[y][x].Kind = TileWater
		grid[y][x].Elevation = 0

		if x > 1 && x < size-2 && rng.intn(100) < 38 {
			step := rng.intn(3) - 1

			ny := y + step
			if ny >= 1 && ny <= size-2 {
				if ny != y {
					// Fill corner so the river stays 4-connected and continuous.
					grid[ny][x].Kind = TileWater
					grid[ny][x].Elevation = 0
				}

				y = ny
			}
		}
	}
}

// carveVerticalRiver runs the river north to south along a side valley.
func carveVerticalRiver(grid [][]api.VillageTile, size int, rng *splitMix) {
	x := 1 + rng.intn(2)
	if rng.intn(2) == 0 {
		x = size - 2 - rng.intn(2)
	}

	for y := range size {
		grid[y][x].Kind = TileWater
		grid[y][x].Elevation = 0

		if y > 1 && y < size-2 && rng.intn(100) < 38 {
			step := rng.intn(3) - 1

			nx := x + step
			if nx >= 1 && nx <= size-2 {
				if nx != x {
					grid[y][nx].Kind = TileWater
					grid[y][nx].Elevation = 0
				}

				x = nx
			}
		}
	}
}

func carveSpringPond(grid [][]api.VillageTile, size int, theme string, rng *splitMix) {
	// Place a scenic 2x2 or L-shaped koi/woodland pond near a side meadow.
	px := 1 + rng.intn(max(1, size-4))

	py := 1 + rng.intn(max(1, size-4))
	if absInt(px-size/2) <= 1 && absInt(py-size/2) <= 1 {
		px = size - 3
		py = size - 3
	}

	offsets := []gridCoord{{0, 0}, {1, 0}, {0, 1}, {1, 1}}
	if theme == ThemeEdo && size >= 10 {
		offsets = append(offsets, gridCoord{2, 1})
	}

	for _, d := range offsets {
		c := gridCoord{px + d.x, py + d.y}
		if inBounds(c, size) {
			grid[c.y][c.x].Kind = TileWater
			grid[c.y][c.x].Elevation = 0
		}
	}
}

func clearWaterTiles(grid [][]api.VillageTile, size int) {
	for y := range size {
		for x := range size {
			if grid[y][x].Kind == TileWater || grid[y][x].Kind == TileBridge {
				grid[y][x].Kind = TileGrass
			}
		}
	}
}

func carvePlaza(grid [][]api.VillageTile, size int, style, theme string) (map[gridCoord]bool, gridCoord) {
	hub := dryPlazaHub(grid, size, plazaHubFor(style, size))

	plazaSet := make(map[gridCoord]bool)
	plazaOffsets := []gridCoord{{0, 0}, {-1, 0}, {0, -1}, {-1, -1}}

	for _, d := range plazaOffsets {
		c := gridCoord{hub.x + d.x, hub.y + d.y}
		if inBounds(c, size) && grid[c.y][c.x].Kind != TileWater {
			grid[c.y][c.x].Kind = TilePlaza
			grid[c.y][c.x].Elevation = 0
			plazaSet[c] = true
		}
	}

	if theme == ThemeEdo {
		// Ensure at least 2x2 zen garden feel without overwriting water.
		for c := range plazaSet {
			grid[c.y][c.x].Kind = TilePlaza
		}
	}

	return plazaSet, hub
}

// plazaHubFor returns the archetype's preferred plaza hub before any water nudge.
func plazaHubFor(style string, size int) gridCoord {
	switch style {
	case StyleCrescent, StyleCitadel:
		return gridCoord{size / 2, min(size-3, size/2+1)}
	default:
		return gridCoord{size / 2, size / 2}
	}
}

// dryPlazaHub nudges the hub off water to the first dry tile of the smallest
// surrounding square that has one.
func dryPlazaHub(grid [][]api.VillageTile, size int, hub gridCoord) gridCoord {
	if grid[hub.y][hub.x].Kind != TileWater {
		return hub
	}

	for r := 1; r < size; r++ {
		if c, found := firstDryTileWithin(grid, size, hub, r); found {
			return c
		}
	}

	return hub
}

// firstDryTileWithin scans the (2r+1) square around center row by row for a
// dry in-bounds tile.
func firstDryTileWithin(grid [][]api.VillageTile, size int, center gridCoord, r int) (gridCoord, bool) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			c := gridCoord{center.x + dx, center.y + dy}
			if inBounds(c, size) && grid[c.y][c.x].Kind != TileWater {
				return c, true
			}
		}
	}

	return gridCoord{}, false
}

func placeBuildingsWithRules(
	roster []api.VillageBuilding,
	grid [][]api.VillageTile,
	size int,
	style string,
	hub gridCoord,
	plaza map[gridCoord]bool,
	rng *splitMix,
) ([]api.VillageBuilding, bool) {
	// Place high-zoning-priority buildings first (watchtower, garrison, guildboard, posthouse)
	// so landmark buildings claim their signature spots before general buildings fill in.
	order := make([]int, len(roster))
	for i := range roster {
		order[i] = i
	}

	slices.SortStableFunc(order, func(a, b int) int {
		return placementPriority(roster[b].Type) - placementPriority(roster[a].Type)
	})

	placed := make([]api.VillageBuilding, len(roster))
	usedCoords := make([]gridCoord, 0, len(roster))

	for _, idx := range order {
		item := roster[idx]

		bestCoord, found := pickBestBuildingTile(item, grid, size, style, hub, plaza, usedCoords, rng)
		if !found {
			return nil, false
		}

		item.GX = bestCoord.x

		item.GY = bestCoord.y
		if item.ID == "" {
			item.ID = fmt.Sprintf("b-%s-%d", item.Type, idx+1)
		}

		placed[idx] = item

		usedCoords = append(usedCoords, bestCoord)
	}

	return placed, true
}

func placementPriority(bType string) int {
	switch bType {
	case bTypeGarrison:
		return 90
	case bTypeWatchtower:
		return 85
	case bTypeGuildboard, bTypePosthouse:
		return 75
	case bTypeForge:
		return 65
	case bTypeGate:
		return 60
	case bTypeWindmill:
		return 55
	default:
		return 40
	}
}

func pickBestBuildingTile(
	item api.VillageBuilding,
	grid [][]api.VillageTile,
	size int,
	style string,
	hub gridCoord,
	plaza map[gridCoord]bool,
	used []gridCoord,
	rng *splitMix,
) (gridCoord, bool) {
	bestScore := math.Inf(-1)

	var best gridCoord

	found := false

	for y := range size {
		for x := range size {
			c := gridCoord{x, y}

			t := grid[y][x]
			if isUnbuildableTerrain(t.Kind) || plaza[c] {
				continue
			}

			crowding := measureCrowding(c, used)
			if crowding.tooClose {
				continue
			}

			score := 0.0
			if len(used) > 0 {
				// Reward generous breathing room while capping extreme corner clinging.
				score += float64(min(crowding.minDist, 5)) * 12.0
			}

			score -= crowding.isoPenalty
			score += roleZoningScore(item.Type, c, t, grid, size, hub)
			score += styleAffinityScore(style, item.Type, c, size, hub)
			score += float64(rng.intn(11)) // deterministic seed variety

			if !found || score > bestScore {
				bestScore = score
				best = c
				found = true
			}
		}
	}

	return best, found
}

// tileCrowding summarises how a candidate tile sits among the buildings placed so far.
type tileCrowding struct {
	tooClose   bool
	minDist    int
	isoPenalty float64
}

// measureCrowding applies the hard spacing rule (Chebyshev distance >=
// MinBuildingSpacing, i.e. one full tile gap in all 8 directions) and totals the
// isometric overlap penalty against every used tile.
func measureCrowding(c gridCoord, used []gridCoord) tileCrowding {
	crowding := tileCrowding{minDist: 99}

	for _, u := range used {
		cd := chebyshevDist(c.x, c.y, u.x, u.y)
		if cd < MinBuildingSpacing {
			crowding.tooClose = true

			break
		}

		if cd < crowding.minDist {
			crowding.minDist = cd
		}

		crowding.isoPenalty += isoOverlapPenalty(c, u)
	}

	return crowding
}

// isoOverlapPenalty penalizes vertical isometric overlap (same visual X column
// (x-y), close depth (x+y)) so sprites and floating labels never stack directly
// on top of each other.
func isoOverlapPenalty(c, u gridCoord) float64 {
	screenDX := absInt((c.x - c.y) - (u.x - u.y))
	screenDY := absInt((c.x + c.y) - (u.x + u.y))

	switch {
	case screenDX == 0 && screenDY <= 4:
		return 32.0
	case screenDX <= 1 && screenDY <= 2:
		return 18.0
	default:
		return 0
	}
}

func roleZoningScore(bType string, c gridCoord, t api.VillageTile, grid [][]api.VillageTile, size int, hub gridCoord) float64 {
	distHub := chebyshevDist(c.x, c.y, hub.x, hub.y)

	switch bType {
	case bTypeWatchtower:
		return watchtowerZoning(t, c, size)
	case bTypeGarrison:
		return garrisonZoning(t, distHub)
	case bTypePosthouse, bTypeGuildboard:
		return hubServiceZoning(distHub)
	case bTypeGate:
		return gateZoning(c, size, hasWaterNeighbor(grid, size, c.x, c.y))
	case bTypeOak, bTypeLibrary:
		return archiveZoning(t, c, size, hasWaterNeighbor(grid, size, c.x, c.y))
	case bTypeForge:
		return forgeZoning(t, distHub)
	case bTypeWindmill:
		return windmillZoning(t, c, size)
	default:
		return 0
	}
}

func isEdgeTile(c gridCoord, size int) bool {
	return c.x == 0 || c.y == 0 || c.x == size-1 || c.y == size-1
}

func watchtowerZoning(t api.VillageTile, c gridCoord, size int) float64 {
	score := 0.0
	if t.Elevation > 0 {
		score += 28
	}

	if c.y <= size/3 {
		score += 10
	}

	return score
}

func garrisonZoning(t api.VillageTile, distHub int) float64 {
	score := 0.0
	if t.Elevation > 0 {
		score += 16
	}

	if distHub >= 2 && distHub <= 4 {
		score += 14
	}

	return score
}

func hubServiceZoning(distHub int) float64 {
	if distHub <= 3 {
		return 22
	}

	return -float64(distHub) * 2.5
}

func gateZoning(c gridCoord, size int, nearWater bool) float64 {
	score := 0.0
	if c.y >= size-3 || c.x >= size-3 {
		score += 16
	}

	if nearWater {
		score += 10
	}

	return score
}

func archiveZoning(t api.VillageTile, c gridCoord, size int, nearWater bool) float64 {
	score := 0.0
	if nearWater {
		score += 14
	}

	if t.Kind == TileGarden {
		score += 14
	}

	if isEdgeTile(c, size) {
		score += 6
	}

	return score
}

func forgeZoning(t api.VillageTile, distHub int) float64 {
	if t.Elevation == 0 && distHub >= 2 && distHub <= 4 {
		return 16
	}

	return 4
}

func windmillZoning(t api.VillageTile, c gridCoord, size int) float64 {
	score := 0.0
	if t.Elevation > 0 {
		score += 14
	}

	if !isEdgeTile(c, size) {
		score += 6
	}

	return score
}

func styleAffinityScore(style, bType string, c gridCoord, size int, hub gridCoord) float64 {
	mid := float64(size-1) / 2.0
	radius := math.Hypot(float64(c.x)-mid, float64(c.y)-mid)

	switch style {
	case StyleCrossroads:
		// Favor buildings along the 4 quadrants around the crossroads plaza.
		if absInt(c.x-hub.x) >= 2 && absInt(c.y-hub.y) >= 2 {
			return 10
		}

		return 2
	case StyleCrescent:
		// Semicircular arc along the north/west/east leaving the south meadow open.
		if c.y <= size/2+1 && radius >= mid*0.45 {
			return 14
		}

		return 0
	case StyleCitadel:
		return citadelAffinity(bType, c, size)
	case StyleClearing:
		// Perimeter ring around the sunlit central glade.
		if radius >= mid*0.6 {
			return 15
		}

		return -4
	case StyleTwinLanes:
		// Two parallel bands separated by an avenue.
		if c.y <= 2 || c.y >= size-3 {
			return 12
		}

		return 2
	default:
		return 0
	}
}

func citadelAffinity(bType string, c gridCoord, size int) float64 {
	if (bType == bTypeWatchtower || bType == bTypeWindmill || bType == bTypeGarrison) && c.y <= size/2 {
		return 16
	}

	if (bType == bTypePosthouse || bType == bTypeGate) && c.y >= size/2 {
		return 14
	}

	return 4
}

func buildSmartRoadsAndBridges(
	buildings []api.VillageBuilding,
	hub gridCoord,
	plaza map[gridCoord]bool,
	grid [][]api.VillageTile,
	size int,
	occupied map[gridCoord]bool,
) []string {
	roadSet := make(map[gridCoord]bool)
	target := roadTarget(hub, plaza, grid, occupied)

	// Route each building's entry tile to the central plaza using weighted Dijkstra
	// so roads share clean avenues and cross water via minimal scenic bridges.
	for _, b := range buildings {
		start, ok := pickBuildingEntryTile(gridCoord{b.GX, b.GY}, target, grid, size, occupied)
		if !ok {
			continue
		}

		path := findRoadPath(start, target, grid, size, occupied, roadSet, plaza)
		layRoadPath(path, grid, occupied, roadSet, plaza)
	}

	return roadStrings(roadSet)
}

// roadTarget is the tile every road leads to: the hub, or the first free
// plaza tile in row-major (y, x) order when the hub is built over or underwater.
func roadTarget(hub gridCoord, plaza map[gridCoord]bool, grid [][]api.VillageTile, occupied map[gridCoord]bool) gridCoord {
	if !occupied[hub] && grid[hub.y][hub.x].Kind != TileWater {
		return hub
	}

	candidates := make([]gridCoord, 0, len(plaza))
	for p := range plaza {
		if !occupied[p] && grid[p.y][p.x].Kind != TileWater {
			candidates = append(candidates, p)
		}
	}

	if len(candidates) == 0 {
		return hub
	}

	slices.SortFunc(candidates, func(a, b gridCoord) int {
		if a.y != b.y {
			return a.y - b.y
		}

		return a.x - b.x
	})

	return candidates[0]
}

// layRoadPath marks a routed path as road, bridging any water tile it crosses.
func layRoadPath(path []gridCoord, grid [][]api.VillageTile, occupied, roadSet, plaza map[gridCoord]bool) {
	for _, c := range path {
		if occupied[c] {
			continue
		}

		if grid[c.y][c.x].Kind == TileWater {
			grid[c.y][c.x].Kind = TileBridge
			grid[c.y][c.x].Prop = ""
		}

		if !plaza[c] {
			roadSet[c] = true
		}
	}
}

// roadStrings renders the road tiles as "x,y" strings in row-major order.
func roadStrings(roadSet map[gridCoord]bool) []string {
	coords := make([]gridCoord, 0, len(roadSet))
	for c := range roadSet {
		coords = append(coords, c)
	}

	slices.SortFunc(coords, func(a, b gridCoord) int {
		if a.y != b.y {
			return a.y - b.y
		}

		return a.x - b.x
	})

	roads := make([]string, 0, len(coords))
	for _, c := range coords {
		roads = append(roads, fmt.Sprintf("%d,%d", c.x, c.y))
	}

	return roads
}

func pickBuildingEntryTile(bPos, target gridCoord, grid [][]api.VillageTile, size int, occupied map[gridCoord]bool) (gridCoord, bool) {
	dirs := [4]gridCoord{{0, 1}, {1, 0}, {0, -1}, {-1, 0}}
	bestScore := math.MaxInt

	var best gridCoord

	found := false

	for _, d := range dirs {
		c := gridCoord{bPos.x + d.x, bPos.y + d.y}
		if !inBounds(c, size) || occupied[c] {
			continue
		}

		cost := absInt(c.x-target.x) + absInt(c.y-target.y)
		if grid[c.y][c.x].Kind == TileWater {
			cost += 20
		}

		if !found || cost < bestScore {
			bestScore = cost
			best = c
			found = true
		}
	}

	return best, found
}

func findRoadPath(
	start, goal gridCoord,
	grid [][]api.VillageTile,
	size int,
	occupied, existingRoads, plaza map[gridCoord]bool,
) []gridCoord {
	n := size * size
	dist := make([]int, n)
	prev := make([]int, n)
	visited := make([]bool, n)

	for i := range n {
		dist[i] = math.MaxInt / 4
		prev[i] = -1
	}

	idxOf := func(c gridCoord) int { return c.y*size + c.x }
	coordOf := func(idx int) gridCoord { return gridCoord{idx % size, idx / size} }

	startIdx := idxOf(start)
	goalIdx := idxOf(goal)
	dist[startIdx] = 0

	dirs := [4]gridCoord{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	for range n {
		u := closestUnvisited(dist, visited)
		if u < 0 || u == goalIdx {
			break
		}

		visited[u] = true
		uc := coordOf(u)

		for _, d := range dirs {
			vc := gridCoord{uc.x + d.x, uc.y + d.y}
			if !inBounds(vc, size) {
				continue
			}

			if occupied[vc] && vc != goal {
				continue
			}

			v := idxOf(vc)
			if visited[v] {
				continue
			}

			stepCost := roadStepCost(uc, vc, grid, existingRoads, plaza)
			if dist[u]+stepCost < dist[v] {
				dist[v] = dist[u] + stepCost
				prev[v] = u
			}
		}
	}

	if dist[goalIdx] >= math.MaxInt/4 {
		return nil
	}

	return tracePath(prev, startIdx, goalIdx, coordOf)
}

// tracePath walks the predecessor chain from goal back to start and returns the
// path in travel order.
func tracePath(prev []int, startIdx, goalIdx int, coordOf func(int) gridCoord) []gridCoord {
	var path []gridCoord
	for cur := goalIdx; cur >= 0; cur = prev[cur] {
		path = append(path, coordOf(cur))
		if cur == startIdx {
			break
		}
	}

	slices.Reverse(path)

	return path
}

// closestUnvisited returns the lowest-index unvisited node with the smallest
// finite distance, or -1 when none is reachable.
func closestUnvisited(dist []int, visited []bool) int {
	u := -1

	best := math.MaxInt / 4
	for i := range dist {
		if !visited[i] && dist[i] < best {
			best = dist[i]
			u = i
		}
	}

	return u
}

// roadStepCost weighs stepping from uc onto vc: existing roads and plaza are
// cheapest, then bridges, flat land, elevation changes and finally open water.
func roadStepCost(uc, vc gridCoord, grid [][]api.VillageTile, existingRoads, plaza map[gridCoord]bool) int {
	switch {
	case existingRoads[vc] || plaza[vc]:
		return 1
	case grid[vc.y][vc.x].Kind == TileBridge:
		return 2
	case grid[vc.y][vc.x].Kind == TileWater:
		return 11
	case grid[vc.y][vc.x].Elevation != grid[uc.y][uc.x].Elevation:
		return 5
	default:
		return 3
	}
}

func decorateBiomeProps(
	grid [][]api.VillageTile,
	size int,
	theme string,
	buildings []api.VillageBuilding,
	occupied, roadSet, plaza map[gridCoord]bool,
	rng *splitMix,
) {
	// Keep the tile directly in front of each building clear so sprites & overhead labels stay readable.
	buildingFronts := make(map[gridCoord]bool, len(buildings)*2)
	for _, b := range buildings {
		buildingFronts[gridCoord{b.GX + 1, b.GY}] = true
		buildingFronts[gridCoord{b.GX, b.GY + 1}] = true
		buildingFronts[gridCoord{b.GX + 1, b.GY + 1}] = true
	}

	scatter := &propScatter{rng: rng}

	for y := range size {
		for x := range size {
			c := gridCoord{x, y}

			t := &grid[y][x]
			if occupied[c] || roadSet[c] || plaza[c] || isPropBlockingKind(t.Kind) {
				continue
			}

			site := propSite{
				nearRoad:   hasCoordNeighbor(c, roadSet),
				nearPlaza:  hasCoordNeighbor(c, plaza),
				nearBridge: hasKindNeighbor(grid, size, x, y, TileBridge),
				nearWater:  hasWaterNeighbor(grid, size, x, y),
				onEdge:     isEdgeTile(c, size),
				inFront:    buildingFronts[c],
			}

			switch theme {
			case ThemeEdo:
				scatter.edo(t, site)
			case ThemeRome:
				t.Prop = romeProp(rng, site.inFront, site.nearPlaza || site.nearBridge, site.onEdge || t.Elevation > 0, &scatter.statuesPlaced)
			default:
				scatter.forest(t, site)
			}
		}
	}
}

func isPropBlockingKind(kind string) bool {
	return kind == TileWater || kind == TileBridge || kind == TileCliff
}

// propSite describes what surrounds a tile that may receive a decorative prop.
type propSite struct {
	nearRoad, nearPlaza, nearBridge, nearWater bool
	onEdge, inFront                            bool
}

// propBand assigns prop to rolls below the exclusive upper bound; bands are
// listed with ascending bounds and the first match wins.
type propBand struct {
	below int
	prop  string
}

// Forest Herbarium prop distributions.
var (
	forestRidgeBands = []propBand{{46, PropPine}, {70, PropOak}, {80, PropBush}, {88, PropRock}}
	forestShoreBands = []propBand{{26, PropOak}, {46, PropFlowers}, {60, PropRock}, {72, PropBush}}
	forestLawnBands  = []propBand{{14, PropPine}, {22, PropOak}, {34, PropFlowers}, {42, PropBush}, {48, PropRock}}
)

// Edo prop distributions.
var (
	edoRidgeBands = []propBand{{38, PropSakura}, {64, PropBamboo}, {76, PropRock}, {86, PropFlowers}}
	edoShoreBands = []propBand{{34, PropSakura}, {52, PropRock}, {68, PropFlowers}}
	edoLawnBands  = []propBand{{14, PropSakura}, {24, PropBamboo}, {34, PropRock}, {44, PropFlowers}}
)

const (
	forestFrontFlowerPct = 22
	edoFrontFlowerPct    = 18
	edoToriiLimit        = 2
)

// propScatter rolls props from the shared random source and counts the Torii
// gates placed so far.
type propScatter struct {
	rng           *splitMix
	toriiPlaced   int
	statuesPlaced int
}

// forest decorates a tile with Forest Herbarium props.
func (p *propScatter) forest(t *api.VillageTile, s propSite) {
	if s.inFront {
		p.frontFlowers(t, forestFrontFlowerPct)

		return
	}

	p.roll(t, pickBands(t, s, forestRidgeBands, forestShoreBands, forestLawnBands))
}

// edo decorates a tile with Edo props: Torii gates, lanterns, sakura and bamboo.
func (p *propScatter) edo(t *api.VillageTile, s propSite) {
	if p.placeTorii(t, s) || p.placeLantern(t, s) {
		return
	}

	if s.inFront {
		p.frontFlowers(t, edoFrontFlowerPct)

		return
	}

	p.roll(t, pickBands(t, s, edoRidgeBands, edoShoreBands, edoLawnBands))
}

// placeTorii places up to two ceremonial gates next to bridges or plaza approach roads.
func (p *propScatter) placeTorii(t *api.VillageTile, s propSite) bool {
	eligible := !s.inFront && p.toriiPlaced < edoToriiLimit && (s.nearBridge || (s.nearPlaza && s.nearRoad))
	if !eligible || p.rng.intn(100) >= 45 {
		return false
	}

	t.Prop = PropTorii
	p.toriiPlaced++

	return true
}

// placeLantern places stone tōrō lanterns beside plaza corners and road crossings.
func (p *propScatter) placeLantern(t *api.VillageTile, s propSite) bool {
	if (!s.nearPlaza && !s.nearBridge) || p.rng.intn(100) >= 42 {
		return false
	}

	t.Prop = PropLantern

	return true
}

func (p *propScatter) frontFlowers(t *api.VillageTile, pct int) {
	if p.rng.intn(100) < pct {
		t.Prop = PropFlowers
	}
}

// roll draws one die and sets the first band prop it falls under, if any.
func (p *propScatter) roll(t *api.VillageTile, bands []propBand) {
	roll := p.rng.intn(100)
	for _, b := range bands {
		if roll < b.below {
			t.Prop = b.prop

			return
		}
	}
}

// pickBands chooses the distribution for perimeter and terrace tiles, shore
// tiles or open lawn, in that order of precedence.
func pickBands(t *api.VillageTile, s propSite, ridge, shore, lawn []propBand) []propBand {
	switch {
	case s.onEdge || t.Elevation > 0:
		return ridge
	case s.nearWater:
		return shore
	default:
		return lawn
	}
}

func flattenTerrainGrid(grid [][]api.VillageTile, size int) []api.VillageTile {
	out := make([]api.VillageTile, 0, size*size/2)
	for y := range size {
		for x := range size {
			t := grid[y][x]
			if t.Kind == TileGrass && t.Elevation == 0 && t.Prop == "" {
				continue
			}

			out = append(out, t)
		}
	}

	sortTilesCanonical(out)

	return out
}

func fallbackSafeLayout(roster []api.VillageBuilding, size int, theme, style, seed string) api.VillageLayout {
	buildings := make([]api.VillageBuilding, 0, len(roster))
	idx := 0

	for y := 0; y < size && idx < len(roster); y += 2 {
		for x := 0; x < size && idx < len(roster); x += 2 {
			item := roster[idx]
			item.GX = x

			item.GY = y
			if item.ID == "" {
				item.ID = fmt.Sprintf("b-%s-%d", item.Type, idx+1)
			}

			buildings = append(buildings, item)
			idx++
		}
	}

	return api.VillageLayout{
		GridSize:  size,
		Theme:     theme,
		Style:     style,
		Seed:      seed,
		Buildings: buildings,
		Roads:     []string{"1,1", "1,2", "2,1"},
	}
}

func hasWaterNeighbor(grid [][]api.VillageTile, size, x, y int) bool {
	return hasKindNeighbor(grid, size, x, y, TileWater)
}

func hasKindNeighbor(grid [][]api.VillageTile, size, x, y int, kind string) bool {
	dirs := [4]gridCoord{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for _, d := range dirs {
		nx, ny := x+d.x, y+d.y
		if nx >= 0 && nx < size && ny >= 0 && ny < size && grid[ny][nx].Kind == kind {
			return true
		}
	}

	return false
}

func hasCoordNeighbor(c gridCoord, set map[gridCoord]bool) bool {
	dirs := [4]gridCoord{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for _, d := range dirs {
		if set[gridCoord{c.x + d.x, c.y + d.y}] {
			return true
		}
	}

	return false
}

func inBounds(c gridCoord, size int) bool {
	return c.x >= 0 && c.x < size && c.y >= 0 && c.y < size
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

func pickStylePreset(style string, rng *splitMix) stylePreset {
	norm := strings.ToLower(strings.TrimSpace(style))
	if norm != "" && norm != "auto" && norm != "random" {
		for _, p := range villageStylePresets {
			if p.info.ID == norm {
				return p
			}
		}
	}

	return villageStylePresets[rng.intn(len(villageStylePresets))]
}

func buildVillageRoster(wf *api.WorkflowDefinition) []api.VillageBuilding {
	if wf == nil || len(wf.Stages) == 0 || isDefaultSevenStageSpecFlow(*wf) {
		return []api.VillageBuilding{
			{ID: "b-posthouse", Type: bTypePosthouse, Label: bLabelPosthouse},
			{ID: "b-guildboard", Type: bTypeGuildboard, Label: "Guild Board", StageRole: roleBacklog, BoundStages: []string{roleBacklog}},
			{ID: "b-watchtower", Type: bTypeWatchtower, Label: "Watchtower", StageRole: "analysis", BoundStages: []string{"analyst", "researcher"}},
			{ID: "b-windmill", Type: bTypeWindmill, Label: "Architect Study", StageRole: "architecture", BoundStages: []string{"architect"}},
			{ID: "b-forge", Type: bTypeForge, Label: "Blacksmith Forge", StageRole: "development", BoundStages: []string{"developer"}},
			{ID: "b-gate", Type: bTypeGate, Label: "Stone Gate", StageRole: "qa", BoundStages: []string{"qa"}},
			{ID: "b-oak", Type: bTypeOak, Label: "Oak Archive", StageRole: roleDone, BoundStages: []string{roleDone}},
			{ID: "b-garrison", Type: bTypeGarrison, Label: bLabelGarrison},
			{ID: "b-library", Type: bTypeLibrary, Label: "Herbarium Study"},
		}
	}

	roster := make([]api.VillageBuilding, 0, len(wf.Stages)+2)
	roster = append(roster,
		api.VillageBuilding{ID: "b-posthouse", Type: bTypePosthouse, Label: bLabelPosthouse},
		api.VillageBuilding{ID: "b-garrison", Type: bTypeGarrison, Label: bLabelGarrison},
	)

	for i, st := range wf.Stages {
		if len(roster) >= MaxBuildings {
			break
		}

		bType := buildingTypeForStage(st)

		label := strings.TrimSpace(st.Label)
		if label == "" {
			label = buildingDefaultNames[bType]
		}

		roster = append(roster, api.VillageBuilding{
			ID:          fmt.Sprintf("b-stage-%s-%d", st.ID, i+1),
			Type:        bType,
			Label:       label,
			StageRole:   st.Role,
			BoundStages: []string{st.ID},
		})
	}

	return roster
}

func buildingTypeForStage(st api.StageDefinition) string {
	switch strings.ToLower(strings.TrimSpace(st.Role)) {
	case roleBacklog:
		return bTypeGuildboard
	case "analysis", "research":
		return bTypeWatchtower
	case "architecture":
		return bTypeWindmill
	case "development":
		return bTypeForge
	case "qa":
		return bTypeGate
	case roleDone:
		return bTypeOak
	default:
		if st.Terminal {
			return bTypeOak
		}

		return bTypeLibrary
	}
}

func isDefaultSevenStageSpecFlow(wf api.WorkflowDefinition) bool {
	if wf.ID != "spec-flow" || len(wf.Stages) != 7 {
		return false
	}

	want := []string{"backlog", "analyst", "researcher", "architect", "developer", "qa", "done"}
	for i, id := range want {
		if wf.Stages[i].ID != id {
			return false
		}
	}

	return true
}

type splitMix struct {
	state uint64
}

func newSplitMix(seed string) *splitMix {
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.TrimSpace(seed)))

	s := h.Sum64()
	if s == 0 {
		s = 0x9e3779b97f4a7c15
	}

	return &splitMix{state: s}
}

func (s *splitMix) next() uint64 {
	s.state += 0x9e3779b97f4a7c15
	z := s.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb

	return z ^ (z >> 31)
}

func (s *splitMix) intn(n int) int {
	if n <= 1 {
		return 0
	}

	return int(s.next() % uint64(n)) //nolint:gosec // n is small positive slice length
}

// romeProp picks the prop of one Ancient Rome tile; statues stand only at the forum and bridges, at most three.
func romeProp(rng *splitMix, inFront, nearForum, outer bool, statues *int) string {
	switch {
	case inFront:
		return pickWeighted(rng, weightedProp{PropFlowers, 18})
	case nearForum && *statues < 3 && rng.intn(100) < 30:
		*statues++

		return PropStatue
	case outer:
		return pickWeighted(rng, weightedProp{PropCypress, 36}, weightedProp{PropUmbrellaPine, 26},
			weightedProp{PropOlive, 16}, weightedProp{PropRock, 8})
	}

	return pickWeighted(rng, weightedProp{PropOlive, 14}, weightedProp{PropColumnRuin, 8}, weightedProp{PropCypress, 8})
}

type weightedProp struct {
	prop   string
	weight int
}

// pickWeighted rolls once against percent weights summed in order; an empty result means no prop.
func pickWeighted(rng *splitMix, options ...weightedProp) string {
	roll, acc := rng.intn(100), 0

	for _, o := range options {
		acc += o.weight
		if roll < acc {
			return o.prop
		}
	}

	return ""
}
