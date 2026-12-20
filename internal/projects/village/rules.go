package village

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	// MinGridSize is the smallest isometric island dimension (8x8 = 64 tiles).
	MinGridSize = 8
	// MaxGridSize is the largest isometric island dimension (14x14 = 196 tiles).
	MaxGridSize = 14
	// MinBuildingSpacing is the minimum Chebyshev distance between any two buildings
	// (2 means at least one empty buffer tile in all 8 directions).
	MinBuildingSpacing = 2

	// ThemeForest is the default woodland herbarium visual biome.
	ThemeForest = "forest"
	// ThemeEdo is the Old Japan (Edo / Sengoku) terraced visual biome.
	ThemeEdo = "edo"
	// ThemeRome is the Ancient Rome Mediterranean visual biome.
	ThemeRome = "rome"

	// TileGrass is default flat or elevated meadow terrain.
	TileGrass = "grass"
	// TileWater is an unbuildable river or pond tile.
	TileWater = "water"
	// TilePlaza is a cobblestone square or zen gravel courtyard tile.
	TilePlaza = "plaza"
	// TileBridge is a road crossing over water.
	TileBridge = "bridge"
	// TileCliff is an unbuildable steep rock tile.
	TileCliff = "cliff"
	// TileGarden is a mossy garden border tile.
	TileGarden = "garden"

	// PropPine is a conifer tree prop.
	PropPine = "pine"
	// PropOak is a broadleaf oak tree prop.
	PropOak = "oak"
	// PropSakura is a blossoming cherry tree prop.
	PropSakura = "sakura"
	// PropBamboo is a bamboo grove prop.
	PropBamboo = "bamboo"
	// PropRock is a decorative boulder or zen stone prop.
	PropRock = "rock"
	// PropFlowers is a wildflower or blossom petal patch prop.
	PropFlowers = "flowers"
	// PropLantern is a carved stone tōrō lantern prop.
	PropLantern = "lantern"
	// PropTorii is a ceremonial vermilion torii arch prop.
	PropTorii = "torii"
	// PropBush is a woodland shrub prop.
	PropBush = "bush"
	// PropCypress is a tall Mediterranean cypress prop.
	PropCypress = "cypress"
	// PropUmbrellaPine is a stone (umbrella) pine prop.
	PropUmbrellaPine = "umbrella-pine"
	// PropOlive is an olive tree prop.
	PropOlive = "olive"
	// PropStatue is a marble statue prop.
	PropStatue = "statue"
	// PropColumnRuin is a broken column prop.
	PropColumnRuin = "column-ruin"

	sourceDefault = "default"
)

var validTileKinds = map[string]bool{
	TileGrass:  true,
	TileWater:  true,
	TilePlaza:  true,
	TileBridge: true,
	TileCliff:  true,
	TileGarden: true,
}

var validProps = map[string]bool{
	"":          true,
	PropPine:    true,
	PropOak:     true,
	PropSakura:  true,
	PropBamboo:  true,
	PropRock:    true,
	PropFlowers: true,
	PropLantern: true,
	PropTorii:   true,
	PropBush:    true,

	PropCypress:      true,
	PropUmbrellaPine: true,
	PropOlive:        true,
	PropStatue:       true,
	PropColumnRuin:   true,
}

var villageThemes = []api.VillageThemeInfo{
	{
		ID:          ThemeForest,
		Label:       "Forest Herbarium",
		Description: "Lush woodland island with pine groves, dirt lanes, cobblestone square, and earth cliffs.",
	},
	{
		ID:          ThemeEdo,
		Label:       "Old Japan (Edo)",
		Description: "Feudal Japanese terraced island with ishigaki stonework, sakura groves, bamboo, koi river, taikobashi bridges, and zen gravel courtyards.",
	},
	{
		ID:          ThemeRome,
		Label:       "Ancient Rome",
		Description: "Mediterranean island with cypress and umbrella pine groves, a marble forum, paved roads, stone arch bridges, statues, and column ruins.",
	},
}

// Themes returns metadata for all supported village visual themes.
func Themes() []api.VillageThemeInfo {
	out := make([]api.VillageThemeInfo, len(villageThemes))
	copy(out, villageThemes)

	return out
}

// NormalizeTheme validates and normalizes a theme string, defaulting to ThemeForest.
func NormalizeTheme(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ThemeForest, "herbarium", sourceDefault:
		return ThemeForest
	case ThemeEdo, "japan", "feudal-japan", "sengoku", "kyoto":
		return ThemeEdo
	case ThemeRome, "roman", "ancient-rome", "rzym":
		return ThemeRome
	default:
		return ""
	}
}

// GridSizeForBuildingCount returns the dynamic island side length for n buildings:
// <=6 -> 8x8, 7..10 -> 10x10, 11..16 -> 12x12, 17..24 -> 14x14.
func GridSizeForBuildingCount(n int) int {
	switch {
	case n <= 6:
		return 8
	case n <= 10:
		return 10
	case n <= 16:
		return 12
	default:
		return MaxGridSize
	}
}

// ResolveGridSize determines the effective grid size for a layout.
func ResolveGridSize(in api.VillageLayout) (int, error) {
	if in.GridSize != 0 {
		if in.GridSize < MinGridSize || in.GridSize > MaxGridSize {
			return 0, fmt.Errorf("%w: gridSize %d out of %d..%d bounds", ErrInvalidVillage, in.GridSize, MinGridSize, MaxGridSize)
		}

		return in.GridSize, nil
	}

	return GridSizeForBuildingCount(len(in.Buildings)), nil
}

// ExpandGridIfNeeded expands layout's grid size when its building count requires
// a larger island tier, shifting existing buildings, roads, and tiles inward by
// (newSize-oldSize)/2 so the settlement remains centered with fresh outer tiles.
func ExpandGridIfNeeded(layout api.VillageLayout) api.VillageLayout {
	oldSize := layout.GridSize
	if oldSize < MinGridSize {
		oldSize = MinGridSize
	}

	wantSize := GridSizeForBuildingCount(len(layout.Buildings))
	if wantSize <= oldSize {
		layout.GridSize = oldSize

		return layout
	}

	if wantSize > MaxGridSize {
		wantSize = MaxGridSize
	}

	shift := (wantSize - oldSize) / 2
	out := api.VillageLayout{
		GridSize:  wantSize,
		Theme:     layout.Theme,
		Style:     layout.Style,
		Seed:      layout.Seed,
		Buildings: make([]api.VillageBuilding, len(layout.Buildings)),
		Roads:     make([]string, 0, len(layout.Roads)),
		Tiles:     make([]api.VillageTile, 0, len(layout.Tiles)),
	}

	for i, b := range layout.Buildings {
		b.GX += shift
		b.GY += shift
		out.Buildings[i] = b
	}

	for _, r := range layout.Roads {
		gx, gy, err := parseCoordPairBounds(r, oldSize)
		if err != nil {
			continue
		}

		out.Roads = append(out.Roads, fmt.Sprintf("%d,%d", gx+shift, gy+shift))
	}

	for _, t := range layout.Tiles {
		t.GX += shift
		t.GY += shift

		if t.GX >= 0 && t.GX < wantSize && t.GY >= 0 && t.GY < wantSize {
			out.Tiles = append(out.Tiles, t)
		}
	}

	return out
}

func chebyshevDist(ax, ay, bx, by int) int {
	dx := ax - bx
	if dx < 0 {
		dx = -dx
	}

	dy := ay - by
	if dy < 0 {
		dy = -dy
	}

	if dx > dy {
		return dx
	}

	return dy
}

func isUnbuildableTerrain(kind string) bool {
	return kind == TileWater || kind == TileBridge || kind == TileCliff
}

// ValidateBuildingPlacement checks whether a building can be placed at (gx, gy)
// according to village rules (bounds, buildable terrain, occupancy, Chebyshev >= 2 spacing).
func ValidateBuildingPlacement(layout api.VillageLayout, gx, gy int, ignoreID string) error {
	size, err := ResolveGridSize(layout)
	if err != nil {
		return err
	}

	if gx < 0 || gx >= size || gy < 0 || gy >= size {
		return fmt.Errorf("%w: coordinates (%d,%d) out of 0..%d bounds", ErrInvalidVillage, gx, gy, size-1)
	}

	if err := checkTerrainBuildable(layout.Tiles, gx, gy); err != nil {
		return err
	}

	return checkBuildingSpacing(layout.Buildings, gx, gy, ignoreID)
}

func checkTerrainBuildable(tiles []api.VillageTile, gx, gy int) error {
	for _, t := range tiles {
		if t.GX == gx && t.GY == gy && isUnbuildableTerrain(strings.ToLower(strings.TrimSpace(t.Kind))) {
			return fmt.Errorf("%w: tile (%d,%d) is %s and cannot hold a building", ErrInvalidVillage, gx, gy, t.Kind)
		}
	}

	return nil
}

func checkBuildingSpacing(buildings []api.VillageBuilding, gx, gy int, ignoreID string) error {
	for _, b := range buildings {
		if ignoreID != "" && b.ID == ignoreID {
			continue
		}

		if b.GX == gx && b.GY == gy {
			return fmt.Errorf("%w: tile (%d,%d) is already occupied by %q", ErrInvalidVillage, gx, gy, b.Label)
		}

		if chebyshevDist(gx, gy, b.GX, b.GY) < MinBuildingSpacing {
			return fmt.Errorf("%w: tile (%d,%d) is too close to %q at (%d,%d) (minimum %d-tile spacing required)", ErrInvalidVillage, gx, gy, b.Label, b.GX, b.GY, MinBuildingSpacing-1)
		}
	}

	return nil
}

// FindFirstValidBuildingSlot returns the first valid (gx, gy) slot on layout
// satisfying all placement rules, or false if none exist.
func FindFirstValidBuildingSlot(layout api.VillageLayout) (int, int, bool) {
	size, err := ResolveGridSize(layout)
	if err != nil {
		return 0, 0, false
	}

	for gy := range size {
		for gx := range size {
			if ValidateBuildingPlacement(layout, gx, gy, "") == nil {
				return gx, gy, true
			}
		}
	}

	return 0, 0, false
}

// sortTilesCanonical keeps serialized tiles deterministic for clean git diffs.
func sortTilesCanonical(tiles []api.VillageTile) {
	slices.SortFunc(tiles, func(a, b api.VillageTile) int {
		if a.GY != b.GY {
			return a.GY - b.GY
		}

		return a.GX - b.GX
	})
}
