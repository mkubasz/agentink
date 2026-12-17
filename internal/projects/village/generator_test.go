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
		first := GenerateLayout("project-alpha", st.ID, nil)
		second := GenerateLayout("project-alpha", st.ID, nil)

		if len(first.Buildings) != 9 {
			t.Fatalf("style %s buildings = %d, want 9", st.ID, len(first.Buildings))
		}

		if len(first.Roads) == 0 {
			t.Fatalf("style %s generated 0 roads", st.ID)
		}

		// Deterministic for identical seed + style.
		b1, _ := json.Marshal(first)

		b2, _ := json.Marshal(second)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("style %s not deterministic for same seed", st.ID)
		}

		// Roads must never overlap building tiles.
		occ := make(map[string]bool, len(first.Buildings))
		for _, b := range first.Buildings {
			occ[fmt.Sprintf("%d,%d", b.GX, b.GY)] = true
		}

		for _, r := range first.Roads {
			if occ[r] {
				t.Errorf("style %s road %s overlaps a building tile", st.ID, r)
			}
		}
	}

	// Different project slugs produce different island layouts.
	a, _ := json.Marshal(GenerateLayout("alpha-app", "", nil))

	b, _ := json.Marshal(GenerateLayout("zeta-service", "", nil))
	if bytes.Equal(a, b) {
		t.Fatal("expected distinct project seeds to produce different village layouts")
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

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/projects/demo/village/generate",
		bytes.NewBufferString(`{"style":"crescent","seed":"s1","sync_workflow":true}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST generate = %d: %s", rec.Code, rec.Body.String())
	}

	var pv api.ProjectVillage
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if pv.Source != "file" || len(pv.Layout.Buildings) != 6 {
		t.Fatalf("unexpected generated village: %+v", pv)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "village.json")); err != nil {
		t.Fatalf("expected .agentink/village.json persisted: %v", err)
	}

	if len(bus.events) != 1 || bus.events[0].Type != EventVillageLayoutUpdated {
		t.Fatalf("expected 1 VillageLayoutUpdated event, got %+v", bus.events)
	}
}
