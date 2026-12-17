package village

import (
	"fmt"
	"hash/fnv"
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
	info  api.VillageStyleInfo
	slots []gridCoord
	hub   gridCoord
}

var villageStylePresets = []stylePreset{
	{
		info: api.VillageStyleInfo{
			ID:          StyleCrossroads,
			Label:       "Crossroads Square",
			Description: "Central workshop square with radial cobblestone avenues reaching every corner.",
		},
		hub: gridCoord{3, 4},
		slots: []gridCoord{
			{0, 2},
			{2, 0},
			{5, 0},
			{7, 2},
			{3, 3},
			{5, 5},
			{0, 5},
			{2, 7},
			{6, 7},
			{1, 1},
			{6, 1},
			{7, 5},
			{1, 6},
			{4, 1},
			{4, 6},
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleCrescent,
			Label:       "Harbor Crescent",
			Description: "Semicircular rim of stage halls curving around an open southern meadow.",
		},
		hub: gridCoord{3, 3},
		slots: []gridCoord{
			{0, 4},
			{0, 2},
			{1, 0},
			{3, 0},
			{5, 0},
			{7, 1},
			{7, 4},
			{5, 6},
			{2, 6},
			{3, 3},
			{1, 5},
			{6, 6},
			{4, 2},
			{2, 2},
			{6, 3},
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleCitadel,
			Label:       "Hilltop Citadel",
			Description: "Fortified northern ridge of workflow towers above a southern Garrison & Post courtyard.",
		},
		hub: gridCoord{4, 3},
		slots: []gridCoord{
			{1, 0},
			{3, 0},
			{6, 0},
			{0, 2},
			{3, 2},
			{6, 2},
			{1, 5},
			{4, 5},
			{7, 5},
			{2, 7},
			{5, 7},
			{0, 6},
			{7, 2},
			{4, 1},
			{2, 4},
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleClearing,
			Label:       "Forest Clearing",
			Description: "Organic perimeter of woodland halls ringing a sunlit central glade.",
		},
		hub: gridCoord{4, 4},
		slots: []gridCoord{
			{0, 1},
			{3, 0},
			{6, 1},
			{7, 3},
			{6, 6},
			{3, 7},
			{0, 6},
			{0, 3},
			{4, 3},
			{2, 2},
			{5, 2},
			{2, 5},
			{5, 5},
			{7, 6},
			{1, 0},
		},
	},
	{
		info: api.VillageStyleInfo{
			ID:          StyleTwinLanes,
			Label:       "Twin Boulevards",
			Description: "Two parallel avenues separating discovery & planning halls from forge & QA gates.",
		},
		hub: gridCoord{3, 3},
		slots: []gridCoord{
			{0, 1},
			{2, 1},
			{5, 1},
			{7, 1},
			{0, 4},
			{3, 4},
			{6, 4},
			{2, 7},
			{5, 7},
			{7, 6},
			{0, 7},
			{4, 0},
			{1, 3},
			{4, 6},
			{7, 3},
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

// GenerateLayout deterministically builds a balanced 8x8 village layout for seed
// and optional style ("", "auto", or one of LayoutStyles()). When wf is provided
// and non-default (or syncWorkflow is requested), buildings adapt cleanly to wf.Stages.
func GenerateLayout(seed, style string, wf *api.WorkflowDefinition) api.VillageLayout {
	rng := newSplitMix(seed)
	preset := pickStylePreset(style, rng)
	roster := buildVillageRoster(wf)

	slots := append([]gridCoord(nil), preset.slots...)
	shuffleWithSeed(slots, rng)

	// Add gentle deterministic spatial variety so two projects sharing the same
	// style still have noticeably different silhouettes without colliding.
	used := make(map[gridCoord]bool, len(roster))
	buildings := make([]api.VillageBuilding, 0, len(roster))

	for i, item := range roster {
		pos := pickSlot(slots, used, rng)
		used[pos] = true

		item.GX = pos.x
		item.GY = pos.y

		if item.ID == "" {
			item.ID = fmt.Sprintf("b-%s-%d", item.Type, i+1)
		}

		buildings = append(buildings, item)
	}

	roads := buildVillageRoads(buildings, preset.hub, used)

	clean, err := ValidateAndNormalize(api.VillageLayout{
		Buildings: buildings,
		Roads:     roads,
	})
	if err != nil {
		return DefaultLayout()
	}

	return clean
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

func pickSlot(slots []gridCoord, used map[gridCoord]bool, rng *splitMix) gridCoord {
	// First pass: prefer candidates that have no adjacent occupied building (gives breathing room).
	for _, s := range slots {
		if !used[s] && !hasOrthogonalNeighbor(s, used) {
			return s
		}
	}

	// Second pass: any free slot from the style preset.
	for _, s := range slots {
		if !used[s] {
			return s
		}
	}

	// Fallback: any free tile on the 8x8 island.
	start := rng.intn(GridSize * GridSize)

	for offset := range GridSize * GridSize {
		idx := (start + offset) % (GridSize * GridSize)

		c := gridCoord{x: idx % GridSize, y: idx / GridSize}
		if !used[c] {
			return c
		}
	}

	return gridCoord{0, 0}
}

func hasOrthogonalNeighbor(c gridCoord, used map[gridCoord]bool) bool {
	dirs := [4]gridCoord{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for _, d := range dirs {
		if used[gridCoord{c.x + d.x, c.y + d.y}] {
			return true
		}
	}

	return false
}

func buildVillageRoads(buildings []api.VillageBuilding, hub gridCoord, occupied map[gridCoord]bool) []string {
	roadSet := make(map[gridCoord]bool)

	// Ensure hub is an open plaza tile if possible.
	if occupied[hub] {
		hub = findNearestFreeTile(hub, occupied)
	}

	if !occupied[hub] {
		roadSet[hub] = true
	}

	// Connect key buildings (up to first 7) toward the hub using clean L-shaped paths.
	limit := min(len(buildings), 7)
	for i := range limit {
		b := buildings[i]
		start := gridCoord{b.GX, b.GY}
		carveRoadPath(start, hub, occupied, roadSet)
	}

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

func findNearestFreeTile(origin gridCoord, occupied map[gridCoord]bool) gridCoord {
	for r := 1; r < GridSize; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				c := gridCoord{origin.x + dx, origin.y + dy}
				if c.x >= 0 && c.x < GridSize && c.y >= 0 && c.y < GridSize && !occupied[c] {
					return c
				}
			}
		}
	}

	return origin
}

func carveRoadPath(from, to gridCoord, occupied, roads map[gridCoord]bool) {
	cur := from

	for range GridSize * 2 {
		if cur == to {
			return
		}

		cand := stepToward(cur, to)
		if occupied[cand] && cand != to {
			cand = sidestepCoord(cur, cand, to)
		}

		cur = cand
		if !occupied[cand] && len(roads) < 18 {
			roads[cand] = true
		}
	}
}

func stepToward(cur, to gridCoord) gridCoord {
	if cur.x != to.x {
		return gridCoord{cur.x + stepDir(to.x-cur.x), cur.y}
	}

	return gridCoord{cur.x, cur.y + stepDir(to.y-cur.y)}
}

func sidestepCoord(cur, blocked, to gridCoord) gridCoord {
	if blocked.x != cur.x && cur.y != to.y {
		return gridCoord{cur.x, cur.y + stepDir(to.y-cur.y)}
	}

	if blocked.y != cur.y && cur.x != to.x {
		return gridCoord{cur.x + stepDir(to.x-cur.x), cur.y}
	}

	return blocked
}

func stepDir(delta int) int {
	if delta > 0 {
		return 1
	}

	if delta < 0 {
		return -1
	}

	return 0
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

func shuffleWithSeed(coords []gridCoord, rng *splitMix) {
	// Keep the first 2 anchor slots slightly biased while shuffling the layout meaningfully.
	for i := len(coords) - 1; i > 0; i-- {
		j := rng.intn(i + 1)
		coords[i], coords[j] = coords[j], coords[i]
	}
}
