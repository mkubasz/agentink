package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func findValidSlot(layout api.VillageLayout, skip [][2]int) (int, int) {
	size := layout.GridSize
	if size == 0 {
		size = 8
	}

	blocked := make(map[[2]int]bool)

	for _, t := range layout.Tiles {
		if t.Kind == "water" || t.Kind == "bridge" || t.Kind == "cliff" {
			blocked[[2]int{t.GX, t.GY}] = true
		}
	}

	for _, s := range skip {
		blocked[s] = true
	}

	for y := range size {
		for x := range size {
			if !blocked[[2]int{x, y}] && clearOfBuildings(x, y, layout.Buildings) {
				return x, y
			}
		}
	}

	return 0, 0
}

// clearOfBuildings reports whether the tile keeps the spacing rule: at least
// two tiles (Chebyshev) from every building.
func clearOfBuildings(x, y int, buildings []api.VillageBuilding) bool {
	for _, b := range buildings {
		dx := x - b.GX
		if dx < 0 {
			dx = -dx
		}

		dy := y - b.GY
		if dy < 0 {
			dy = -dy
		}

		if max(dx, dy) < 2 {
			return false
		}
	}

	return true
}

func TestCLI_VillageOrchestratorRoundTrip(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	repo := t.TempDir()

	if r := ink(sock, nil, repo, "", "project", "add", repo, "--slug", "demo"); r.code != clikit.ExitOK {
		t.Fatalf("project add failed: %+v", r)
	}

	var pv api.ProjectVillage

	requireDefaultVillage(t, sock, repo, &pv)
	requireBuildingAddedAndMoved(t, sock, repo, &pv)
	requireEdoVillageGenerated(t, sock, repo, &pv)
	requireRoadsAndBuildingRemoved(t, sock, repo, &pv)
	requireLayoutSetAndReset(t, sock, repo, &pv)
}

// requireDefaultVillage reads the default village, inferred from cwd.
func requireDefaultVillage(t *testing.T, sock, repo string, pv *api.ProjectVillage) {
	t.Helper()

	rShow := ink(sock, nil, repo, "", "village", "show", "--json")
	if rShow.code != clikit.ExitOK {
		t.Fatalf("village show failed: %+v", rShow)
	}

	if err := json.Unmarshal([]byte(rShow.stdout), pv); err != nil {
		t.Fatalf("decode show: %v", err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 || pv.Layout.GridSize != 10 {
		t.Fatalf("unexpected default village: %+v", *pv)
	}
}

// requireBuildingAddedAndMoved adds a building on a free tile, checks the
// spacing rule refuses a tile next to another building, then moves it.
func requireBuildingAddedAndMoved(t *testing.T, sock, repo string, pv *api.ProjectVillage) {
	t.Helper()

	// Add a custom building on a valid rule-compliant free tile.
	addX, addY := findValidSlot(pv.Layout, nil)

	rAdd := ink(sock, nil, repo, "", "village", "add-building", "--type", "library", "--x", strconv.Itoa(addX), "--y", strconv.Itoa(addY), "--id", "b-payments", "--label", "Payments Lab", "--area", "payments", "--json")
	if rAdd.code != clikit.ExitOK {
		t.Fatalf("add-building failed: %+v", rAdd)
	}

	if err := json.Unmarshal([]byte(rAdd.stdout), pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "file" || len(pv.Layout.Buildings) != 10 {
		t.Fatalf("expected 10 buildings from file, got %+v", *pv)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "village.json")); err != nil {
		t.Fatalf("expected .agentink/village.json on disk: %v", err)
	}

	// Verify spacing rule rejects placing a building adjacent to an existing one.
	firstB := pv.Layout.Buildings[0]

	adjX := firstB.GX + 1
	if adjX >= pv.Layout.GridSize {
		adjX = firstB.GX - 1
	}

	rTooClose := ink(sock, nil, repo, "", "village", "move-building", "b-payments", "--x", strconv.Itoa(adjX), "--y", strconv.Itoa(firstB.GY), "--json")
	if rTooClose.code == clikit.ExitOK || !strings.Contains(rTooClose.stderr, "too close") {
		t.Fatalf("expected spacing refusal when moving adjacent to %s, got: %+v", firstB.ID, rTooClose)
	}

	// Move building to another valid rule-compliant tile.
	moveX, moveY := findValidSlot(pv.Layout, [][2]int{{addX, addY}})

	rMove := ink(sock, nil, repo, "", "village", "move-building", "b-payments", "--x", strconv.Itoa(moveX), "--y", strconv.Itoa(moveY), "--json")
	if rMove.code != clikit.ExitOK {
		t.Fatalf("move-building failed: %+v", rMove)
	}
}

// requireEdoVillageGenerated generates an Old Japan (Edo) themed procedural village.
func requireEdoVillageGenerated(t *testing.T, sock, repo string, pv *api.ProjectVillage) {
	t.Helper()

	rEdo := ink(sock, nil, repo, "", "village", "generate", "--theme", "edo", "--style", "citadel", "--seed", "kyoto-cli", "--json")
	if rEdo.code != clikit.ExitOK {
		t.Fatalf("village generate --theme edo failed: %+v", rEdo)
	}

	if err := json.Unmarshal([]byte(rEdo.stdout), pv); err != nil {
		t.Fatal(err)
	}

	if pv.Layout.Theme != "edo" || pv.Layout.GridSize != 10 || len(pv.Layout.Tiles) == 0 {
		t.Fatalf("unexpected edo generated village: theme=%q grid=%d tiles=%d", pv.Layout.Theme, pv.Layout.GridSize, len(pv.Layout.Tiles))
	}
}

// requireRoadsAndBuildingRemoved adds and removes a road tile, then re-adds
// and removes a building.
func requireRoadsAndBuildingRemoved(t *testing.T, sock, repo string, pv *api.ProjectVillage) {
	t.Helper()

	rRoadAdd := ink(sock, nil, repo, "", "village", "road", "add", "0,0", "1,0", "--json")
	if rRoadAdd.code != clikit.ExitOK {
		t.Fatalf("road add failed: %+v", rRoadAdd)
	}

	rRoadRm := ink(sock, nil, repo, "", "village", "road", "remove", "0,0", "--json")
	if rRoadRm.code != clikit.ExitOK {
		t.Fatalf("road remove failed: %+v", rRoadRm)
	}

	rmX, rmY := findValidSlot(pv.Layout, nil)
	if rReAdd := ink(sock, nil, repo, "", "village", "add-building", "--type", "library", "--x", strconv.Itoa(rmX), "--y", strconv.Itoa(rmY), "--id", "b-temp", "--json"); rReAdd.code != clikit.ExitOK {
		t.Fatalf("re-add building failed: %+v", rReAdd)
	}

	rRm := ink(sock, nil, repo, "", "village", "remove-building", "b-temp", "--json")
	if rRm.code != clikit.ExitOK {
		t.Fatalf("remove-building failed: %+v", rRm)
	}
}

// requireLayoutSetAndReset sets a full layout through stdin, then resets back
// to the default.
func requireLayoutSetAndReset(t *testing.T, sock, repo string, pv *api.ProjectVillage) {
	t.Helper()

	stdinJSON := `{"buildings":[{"id":"b-solo","type":"forge","label":"Solo Forge","gx":4,"gy":4}],"roads":["4,5"]}`

	rSet := ink(sock, nil, repo, stdinJSON, "village", "set", "-", "--json")
	if rSet.code != clikit.ExitOK {
		t.Fatalf("village set failed: %+v", rSet)
	}

	if err := json.Unmarshal([]byte(rSet.stdout), pv); err != nil {
		t.Fatal(err)
	}

	if len(pv.Layout.Buildings) != 1 || pv.Layout.Buildings[0].ID != "b-solo" {
		t.Fatalf("unexpected set layout: %+v", *pv)
	}

	rReset := ink(sock, nil, repo, "", "village", "reset", "--json")
	if rReset.code != clikit.ExitOK {
		t.Fatalf("village reset failed: %+v", rReset)
	}

	if err := json.Unmarshal([]byte(rReset.stdout), pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 {
		t.Fatalf("expected default after reset, got %+v", *pv)
	}
}

func TestCLI_ProjectAddNameAndSlugOnly(t *testing.T) {
	t.Parallel()

	sock, _ := hubDaemon(t)
	repo := t.TempDir()

	rAdd := ink(sock, nil, repo, "", "project", "add", "--name", "Empty City", "--slug", "empty-city", "--json")
	if rAdd.code != clikit.ExitOK {
		t.Fatalf("project add with name+slug only failed: %+v", rAdd)
	}

	var proj api.Project
	if err := json.Unmarshal([]byte(rAdd.stdout), &proj); err != nil {
		t.Fatalf("decode project: %v", err)
	}

	if proj.Slug != "empty-city" || proj.Name != "Empty City" || proj.Path != repo {
		t.Fatalf("unexpected registered project: %+v (want path=%s)", proj, repo)
	}

	// Mission preview works immediately on a brand-new empty project.
	rPrev := ink(sock, nil, repo, "", "mission", "preview", "--project", "empty-city", "hello world", "--json")
	if rPrev.code != clikit.ExitOK {
		t.Fatalf("mission preview on empty project failed: %+v", rPrev)
	}
}
