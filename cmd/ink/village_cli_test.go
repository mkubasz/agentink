package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestCLI_VillageOrchestratorRoundTrip(t *testing.T) {
	t.Parallel()

	sock, _ := daemon(t)
	repo := t.TempDir()

	if r := ink(sock, nil, repo, "", "project", "add", repo, "--slug", "demo"); r.code != exitOK {
		t.Fatalf("project add failed: %+v", r)
	}

	// Default village inferred from cwd.
	rShow := ink(sock, nil, repo, "", "village", "show", "--json")
	if rShow.code != exitOK {
		t.Fatalf("village show failed: %+v", rShow)
	}

	var pv api.ProjectVillage
	if err := json.Unmarshal([]byte(rShow.stdout), &pv); err != nil {
		t.Fatalf("decode show: %v", err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 {
		t.Fatalf("unexpected default village: %+v", pv)
	}

	// Add a custom building on free tile (1, 1).
	rAdd := ink(sock, nil, repo, "", "village", "add-building", "--type", "library", "--x", "1", "--y", "1", "--id", "b-payments", "--label", "Payments Lab", "--area", "payments", "--json")
	if rAdd.code != exitOK {
		t.Fatalf("add-building failed: %+v", rAdd)
	}

	if err := json.Unmarshal([]byte(rAdd.stdout), &pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "file" || len(pv.Layout.Buildings) != 10 {
		t.Fatalf("expected 10 buildings from file, got %+v", pv)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "village.json")); err != nil {
		t.Fatalf("expected .agentink/village.json on disk: %v", err)
	}

	// Move building to (2, 2).
	rMove := ink(sock, nil, repo, "", "village", "move-building", "b-payments", "--x", "2", "--y", "2", "--json")
	if rMove.code != exitOK {
		t.Fatalf("move-building failed: %+v", rMove)
	}

	// Add and remove road tile.
	rRoadAdd := ink(sock, nil, repo, "", "village", "road", "add", "0,0", "1,0", "--json")
	if rRoadAdd.code != exitOK {
		t.Fatalf("road add failed: %+v", rRoadAdd)
	}

	rRoadRm := ink(sock, nil, repo, "", "village", "road", "remove", "0,0", "--json")
	if rRoadRm.code != exitOK {
		t.Fatalf("road remove failed: %+v", rRoadRm)
	}

	// Remove building.
	rRm := ink(sock, nil, repo, "", "village", "remove-building", "b-payments", "--json")
	if rRm.code != exitOK {
		t.Fatalf("remove-building failed: %+v", rRm)
	}

	// Set full layout via stdin.
	stdinJSON := `{"buildings":[{"id":"b-solo","type":"forge","label":"Solo Forge","gx":4,"gy":4}],"roads":["4,5"]}`
	rSet := ink(sock, nil, repo, stdinJSON, "village", "set", "-", "--json")
	if rSet.code != exitOK {
		t.Fatalf("village set failed: %+v", rSet)
	}

	if err := json.Unmarshal([]byte(rSet.stdout), &pv); err != nil {
		t.Fatal(err)
	}

	if len(pv.Layout.Buildings) != 1 || pv.Layout.Buildings[0].ID != "b-solo" {
		t.Fatalf("unexpected set layout: %+v", pv)
	}

	// Reset back to default.
	rReset := ink(sock, nil, repo, "", "village", "reset", "--json")
	if rReset.code != exitOK {
		t.Fatalf("village reset failed: %+v", rReset)
	}

	if err := json.Unmarshal([]byte(rReset.stdout), &pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 {
		t.Fatalf("expected default after reset, got %+v", pv)
	}
}

func TestCLI_ProjectAddNameAndSlugOnly(t *testing.T) {
	t.Parallel()

	sock, _ := daemon(t)
	repo := t.TempDir()

	rAdd := ink(sock, nil, repo, "", "project", "add", "--name", "Empty City", "--slug", "empty-city", "--json")
	if rAdd.code != exitOK {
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
	if rPrev.code != exitOK {
		t.Fatalf("mission preview on empty project failed: %+v", rPrev)
	}
}
