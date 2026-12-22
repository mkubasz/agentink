package village

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestGenerateLayoutAllStylesValidAndDeterministic(t *testing.T) {
	t.Parallel()

	styles := LayoutStyles()
	if len(styles) != 5 {
		t.Fatalf("LayoutStyles len = %d, want 5", len(styles))
	}

	for _, st := range styles {
		for _, theme := range []string{ThemeForest, ThemeEdo} {
			first := GenerateLayoutWithTheme("project-alpha", st.ID, theme, nil)
			second := GenerateLayoutWithTheme("project-alpha", st.ID, theme, nil)

			if len(first.Buildings) != 9 {
				t.Fatalf("style %s/%s buildings = %d, want 9", st.ID, theme, len(first.Buildings))
			}

			if first.GridSize != 10 {
				t.Fatalf("style %s/%s gridSize = %d, want 10 for 9 buildings", st.ID, theme, first.GridSize)
			}

			if first.Theme != theme {
				t.Fatalf("style %s/%s theme = %q, want %q", st.ID, theme, first.Theme, theme)
			}

			if len(first.Roads) == 0 {
				t.Fatalf("style %s/%s generated 0 roads", st.ID, theme)
			}

			if len(first.Tiles) == 0 {
				t.Fatalf("style %s/%s generated 0 procedural terrain tiles", st.ID, theme)
			}

			// Deterministic for identical seed + style + theme.
			b1, _ := json.Marshal(first)

			b2, _ := json.Marshal(second)
			if !bytes.Equal(b1, b2) {
				t.Fatalf("style %s/%s not deterministic for same seed", st.ID, theme)
			}

			assertBuildingSpacing(t, st.ID, theme, first)

			occ := buildingTileSet(first)
			assertRoadsAvoidBuildings(t, st.ID, theme, first, occ)
			assertBuildingsOnBuildableTerrain(t, st.ID, theme, first, occ)
			assertHasBiomeProp(t, st.ID, theme, first)
		}
	}

	// Different project slugs produce different island layouts.
	a, _ := json.Marshal(GenerateLayout("alpha-app", "", nil))

	b, _ := json.Marshal(GenerateLayout("zeta-service", "", nil))
	if bytes.Equal(a, b) {
		t.Fatal("expected distinct project seeds to produce different village layouts")
	}
}

// assertBuildingSpacing checks the strict spacing rule: Chebyshev >= 2 between every pair of buildings.
func assertBuildingSpacing(t *testing.T, style, theme string, layout api.VillageLayout) {
	t.Helper()

	for i := range layout.Buildings {
		for j := i + 1; j < len(layout.Buildings); j++ {
			a, b := layout.Buildings[i], layout.Buildings[j]
			if d := chebyshevDist(a.GX, a.GY, b.GX, b.GY); d < MinBuildingSpacing {
				t.Errorf("style %s/%s buildings %s(%d,%d) and %s(%d,%d) too close: chebyshev=%d", style, theme, a.ID, a.GX, a.GY, b.ID, b.GX, b.GY, d)
			}
		}
	}
}

func buildingTileSet(layout api.VillageLayout) map[string]bool {
	occ := make(map[string]bool, len(layout.Buildings))
	for _, b := range layout.Buildings {
		occ[fmt.Sprintf("%d,%d", b.GX, b.GY)] = true
	}

	return occ
}

// assertRoadsAvoidBuildings checks that roads never overlap building tiles.
func assertRoadsAvoidBuildings(t *testing.T, style, theme string, layout api.VillageLayout, occ map[string]bool) {
	t.Helper()

	for _, r := range layout.Roads {
		if occ[r] {
			t.Errorf("style %s/%s road %s overlaps a building tile", style, theme, r)
		}
	}
}

// assertBuildingsOnBuildableTerrain checks that no building sits on water, bridge or cliff.
func assertBuildingsOnBuildableTerrain(t *testing.T, style, theme string, layout api.VillageLayout, occ map[string]bool) {
	t.Helper()

	for _, tile := range layout.Tiles {
		k := fmt.Sprintf("%d,%d", tile.GX, tile.GY)
		if occ[k] && isUnbuildableTerrain(tile.Kind) {
			t.Errorf("style %s/%s building on unbuildable %s tile %s", style, theme, tile.Kind, k)
		}
	}
}

// assertHasBiomeProp checks that the terrain carries at least one prop of the theme's biome.
func assertHasBiomeProp(t *testing.T, style, theme string, layout api.VillageLayout) {
	t.Helper()

	hasBiomeProp := false

	for _, tile := range layout.Tiles {
		if theme == ThemeEdo && (tile.Prop == PropSakura || tile.Prop == PropBamboo || tile.Prop == PropLantern || tile.Prop == PropTorii) {
			hasBiomeProp = true
		}

		if theme == ThemeForest && (tile.Prop == PropPine || tile.Prop == PropOak) {
			hasBiomeProp = true
		}
	}

	if !hasBiomeProp {
		t.Errorf("style %s/%s missing biome props in terrain", style, theme)
	}
}

func TestGenerateLayoutAdaptsToCustomWorkflow(t *testing.T) {
	t.Parallel()

	wf := api.WorkflowDefinition{
		ID:    "bug-ops",
		Label: "Bug Ops",
		Stages: []api.StageDefinition{
			{ID: "triage", Label: "Triage", Role: "backlog"},
			{ID: "investigate", Label: "Investigate", Role: "research"},
			{ID: "fix", Label: "Fix", Role: "development"},
			{ID: "verified", Label: "Verified", Role: "done", Terminal: true},
		},
	}

	layout := GenerateLayout("bug-seed", StyleCitadel, &wf)
	if len(layout.Buildings) != 6 { // posthouse + garrison + 4 stages
		t.Fatalf("expected 6 buildings (posthouse + garrison + 4 stages), got %d: %+v", len(layout.Buildings), layout.Buildings)
	}

	seenStage := make(map[string]string)

	for _, b := range layout.Buildings {
		for _, s := range b.BoundStages {
			seenStage[s] = b.Type
		}
	}

	if seenStage["triage"] != bTypeGuildboard || seenStage["investigate"] != bTypeWatchtower || seenStage["fix"] != bTypeForge || seenStage["verified"] != bTypeOak {
		t.Fatalf("unexpected workflow stage building bindings: %+v", seenStage)
	}
}

func TestRoadTarget_DeterministicWhenHubOccupiedOrWater(t *testing.T) {
	t.Parallel()

	const size = 6

	grid := make([][]api.VillageTile, size)
	for y := range size {
		grid[y] = make([]api.VillageTile, size)
		for x := range size {
			grid[y][x] = api.VillageTile{GX: x, GY: y, Kind: TileGrass}
		}
	}

	hub := gridCoord{x: 3, y: 3}
	grid[hub.y][hub.x].Kind = TileWater

	plaza := map[gridCoord]bool{
		{x: 3, y: 3}: true,
		{x: 4, y: 3}: true,
		{x: 2, y: 4}: true,
		{x: 3, y: 2}: true,
		{x: 1, y: 2}: true,
		{x: 2, y: 2}: true,
	}
	occupied := map[gridCoord]bool{
		{x: 1, y: 2}: true, // occupied, must be skipped
	}

	want := gridCoord{x: 2, y: 2}

	for i := range 50 {
		got := roadTarget(hub, plaza, grid, occupied)
		if got != want {
			t.Fatalf("iter %d roadTarget = %+v, want deterministic %+v", i, got, want)
		}
	}
}

func TestHTTPGenerateVillagePersistsAndSyncsWorkflow(t *testing.T) {
	t.Parallel()

	const slugDemo = "demo"

	repo := t.TempDir()
	projs := fakeProjects{slugDemo: {Slug: slugDemo, Name: "Demo", Path: repo}}
	bus := &fakeBus{}
	h := NewHandler(projs, bus, nil).WithWorkflowLookup(func(slug string) (api.WorkflowDefinition, bool) {
		return api.WorkflowDefinition{
			ID: "lean",
			Stages: []api.StageDefinition{
				{ID: roleBacklog, Label: "Backlog", Role: roleBacklog},
				{ID: "discovery", Label: "Discovery", Role: "research"},
				{ID: "build", Label: "Build", Role: "development"},
				{ID: roleDone, Label: "Done", Role: roleDone, Terminal: true},
			},
		}, slug == slugDemo
	})

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/village/generate", h.HandleGenerate)
	mux.HandleFunc("GET /v1/village-styles", h.HandleStyles)

	pv := postGenerateVillage(t, mux, "", `{"style":"crescent","seed":"s1","sync_workflow":true}`)
	if pv.Source != "file" || len(pv.Layout.Buildings) != 6 {
		t.Fatalf("unexpected generated village: %+v", pv)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "village.json")); err != nil {
		t.Fatalf("expected .agentink/village.json persisted: %v", err)
	}

	if len(bus.events) != 1 || bus.events[0].Type != EventVillageLayoutUpdated {
		t.Fatalf("expected 1 VillageLayoutUpdated event, got %+v", bus.events)
	}

	// Verify Edo theme generation over HTTP.
	pvEdo := postGenerateVillage(t, mux, " edo", `{"style":"citadel","theme":"edo","seed":"kyoto-1"}`)
	if pvEdo.Layout.Theme != ThemeEdo || pvEdo.Layout.GridSize != 10 {
		t.Fatalf("expected edo 10x10 layout, got theme=%q grid=%d", pvEdo.Layout.Theme, pvEdo.Layout.GridSize)
	}

	assertVillageStylesEndpoint(t, mux)
}

// postGenerateVillage posts body to the generate route and decodes the village;
// label only tags failure messages.
func postGenerateVillage(t *testing.T, mux *http.ServeMux, label, body string) api.ProjectVillage {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/projects/demo/village/generate",
		bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST generate%s = %d: %s", label, rec.Code, rec.Body.String())
	}

	var pv api.ProjectVillage
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatalf("decode%s response: %v", label, err)
	}

	return pv
}

// assertVillageStylesEndpoint verifies /v1/village-styles returns both styles and themes.
func assertVillageStylesEndpoint(t *testing.T, mux *http.ServeMux) {
	t.Helper()

	recStyles := httptest.NewRecorder()
	mux.ServeHTTP(recStyles, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/village-styles", nil))

	if recStyles.Code != http.StatusOK {
		t.Fatalf("GET styles = %d", recStyles.Code)
	}

	var styleResp struct {
		Styles []api.VillageStyleInfo `json:"styles"`
		Themes []api.VillageThemeInfo `json:"themes"`
	}
	if err := json.Unmarshal(recStyles.Body.Bytes(), &styleResp); err != nil {
		t.Fatalf("decode styles: %v", err)
	}

	if len(styleResp.Styles) != 5 || len(styleResp.Themes) != 3 {
		t.Fatalf("expected 5 styles and 3 themes, got %d styles / %d themes", len(styleResp.Styles), len(styleResp.Themes))
	}
}

func TestGenerateLayoutDynamicGridScalingByBuildingCount(t *testing.T) {
	t.Parallel()

	makeStages := func(n int) []api.StageDefinition {
		out := make([]api.StageDefinition, n)
		for i := range n {
			out[i] = api.StageDefinition{ID: fmt.Sprintf("s%d", i+1), Label: fmt.Sprintf("Stage %d", i+1), Role: "development"}
		}

		return out
	}

	cases := []struct {
		stages   int
		wantBld  int
		wantGrid int
	}{
		{stages: 4, wantBld: 6, wantGrid: 8},
		{stages: 8, wantBld: 10, wantGrid: 10},
		{stages: 12, wantBld: 14, wantGrid: 12},
		{stages: 18, wantBld: 20, wantGrid: 14},
	}

	for _, tc := range cases {
		wf := api.WorkflowDefinition{ID: fmt.Sprintf("wf-%d", tc.stages), Stages: makeStages(tc.stages)}
		layout := GenerateLayoutWithTheme(fmt.Sprintf("scale-%d", tc.stages), StyleCrossroads, ThemeEdo, &wf)

		if len(layout.Buildings) != tc.wantBld {
			t.Fatalf("stages=%d: got %d buildings, want %d", tc.stages, len(layout.Buildings), tc.wantBld)
		}

		if layout.GridSize != tc.wantGrid {
			t.Fatalf("stages=%d: got gridSize=%d, want %d", tc.stages, layout.GridSize, tc.wantGrid)
		}

		if _, err := ValidateAndNormalize(layout); err != nil {
			t.Fatalf("stages=%d: generated layout failed strict validation: %v", tc.stages, err)
		}
	}
}

func TestGenerateLayout_RomeThemeUsesRomanProps(t *testing.T) {
	t.Parallel()

	if got := NormalizeTheme("Rzym"); got != ThemeRome {
		t.Fatalf("NormalizeTheme(Rzym) = %q, want %q", got, ThemeRome)
	}

	layout := GenerateLayoutWithTheme("rome-seed", StyleCrossroads, ThemeRome, nil)

	if layout.Theme != ThemeRome {
		t.Fatalf("layout theme = %q, want rome", layout.Theme)
	}

	roman := map[string]bool{
		"": true, PropCypress: true, PropUmbrellaPine: true, PropOlive: true, PropRock: true,
		PropStatue: true, PropColumnRuin: true, PropFlowers: true,
	}
	seen := map[string]int{}

	for _, tile := range layout.Tiles {
		if !roman[tile.Prop] {
			t.Fatalf("Rome tile (%d,%d) has foreign prop %q", tile.GX, tile.GY, tile.Prop)
		}

		seen[tile.Prop]++
	}

	if seen[PropCypress] == 0 || seen[PropUmbrellaPine] == 0 {
		t.Fatalf("expected cypress and umbrella pine groves, got %v", seen)
	}

	if _, err := ValidateAndNormalize(layout); err != nil {
		t.Fatalf("rome layout must pass the village rules: %v", err)
	}
}

func TestThemes_ListsRome(t *testing.T) {
	t.Parallel()

	ids := map[string]bool{}
	for _, th := range Themes() {
		ids[th.ID] = true
	}

	for _, want := range []string{ThemeForest, ThemeEdo, ThemeRome} {
		if !ids[want] {
			t.Errorf("Themes() lacks %q", want)
		}
	}
}
