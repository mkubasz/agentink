package village

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type fakeProjects map[string]api.Project

func (f fakeProjects) Get(slug string) (api.Project, error) {
	p, ok := f[slug]
	if !ok {
		return api.Project{}, errors.New("not found")
	}

	return p, nil
}

func (f fakeProjects) List() []api.Project {
	out := make([]api.Project, 0, len(f))
	for _, p := range f {
		out = append(out, p)
	}

	return out
}

type fakeBus struct {
	events []eventlog.Envelope
}

func (b *fakeBus) Publish(_ context.Context, e eventlog.Envelope) error {
	b.events = append(b.events, e)

	return nil
}

func TestLoadSaveResetVillage(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()

	// Absent file returns default layout.
	def, present, err := Load(repo)
	if err != nil || present {
		t.Fatalf("Load absent = (%v, %v, %v), want default with present=false", def, present, err)
	}

	if len(def.Buildings) != 9 {
		t.Fatalf("default buildings = %d, want 9", len(def.Buildings))
	}

	// Save custom layout.
	custom := api.VillageLayout{
		Buildings: []api.VillageBuilding{
			{Type: "forge", Label: "API Forge", GX: 1, GY: 2, FilterArea: "api"},
			{Type: "garrison", GX: 4, GY: 4},
		},
		Roads: []string{"2,2", "3,2", "2,2"},
	}

	saved, err := Save(repo, custom)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	if len(saved.Buildings) != 2 || saved.Buildings[0].ID != "b-forge-1-2" || saved.Buildings[1].Label != "Garrison" {
		t.Fatalf("unexpected saved buildings: %+v", saved.Buildings)
	}

	if len(saved.Roads) != 2 {
		t.Fatalf("expected deduplicated roads len=2, got %+v", saved.Roads)
	}

	// Reload from disk.
	loaded, present, err := Load(repo)
	if err != nil || !present {
		t.Fatalf("Load after save = (%v, %v, %v)", loaded, present, err)
	}

	if len(loaded.Buildings) != 2 || loaded.Buildings[0].FilterArea != "api" {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}

	// Reset deletes .agentink/village.json and returns default.
	afterReset, err := Reset(repo)
	if err != nil {
		t.Fatalf("Reset: %v", err)
	}

	if len(afterReset.Buildings) != 9 {
		t.Fatalf("afterReset buildings = %d, want 9", len(afterReset.Buildings))
	}

	if _, err := os.Stat(filepath.Join(repo, ConfigRelPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected village.json to be removed, stat err = %v", err)
	}
}

func TestValidateRejectsInvalidLayouts(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		layout api.VillageLayout
	}{
		{
			name: "unknown building type",
			layout: api.VillageLayout{
				Buildings: []api.VillageBuilding{{Type: "castle", GX: 0, GY: 0}},
			},
		},
		{
			name: "out of bounds coordinates",
			layout: api.VillageLayout{
				Buildings: []api.VillageBuilding{{Type: "forge", GX: 8, GY: 0}},
			},
		},
		{
			name: "duplicate tile",
			layout: api.VillageLayout{
				Buildings: []api.VillageBuilding{
					{Type: "forge", GX: 2, GY: 3},
					{Type: "oak", GX: 2, GY: 3},
				},
			},
		},
		{
			name: "invalid road coordinate",
			layout: api.VillageLayout{
				Roads: []string{"9,1"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := ValidateAndNormalize(tc.layout); !errors.Is(err, ErrInvalidVillage) {
				t.Fatalf("ValidateAndNormalize(%s) err = %v, want ErrInvalidVillage", tc.name, err)
			}
		})
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "village.json")
	if err := os.WriteFile(outside, []byte(`{"buildings":[],"roads":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(repo, ".agentink"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(repo, ".agentink", "village.json")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := Load(repo); !errors.Is(err, ErrInvalidVillage) {
		t.Fatalf("Load symlink err = %v, want ErrInvalidVillage", err)
	}
}

func TestHTTPHandlerRoundTrip(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	bus := &fakeBus{}
	h := NewHandler(fakeProjects{"demo": {Slug: "demo", Name: "Demo", Path: repo}}, bus, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/villages", h.HandleList)
	mux.HandleFunc("GET /v1/projects/{slug}/village", h.HandleGet)
	mux.HandleFunc("PUT /v1/projects/{slug}/village", h.HandlePut)
	mux.HandleFunc("DELETE /v1/projects/{slug}/village", h.HandleDelete)

	// GET default
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/projects/demo/village", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var pv api.ProjectVillage
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 {
		t.Fatalf("unexpected default response: %+v", pv)
	}

	// PUT custom
	body := `{"buildings":[{"type":"library","label":"Backend Lab","gx":1,"gy":1,"filterArea":"backend"}],"roads":["1,2"]}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/projects/demo/village", bytes.NewBufferString(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "file" || len(pv.Layout.Buildings) != 1 || pv.Layout.Buildings[0].Label != "Backend Lab" {
		t.Fatalf("unexpected PUT response: %+v", pv)
	}

	if len(bus.events) != 1 || bus.events[0].Type != EventVillageLayoutUpdated {
		t.Fatalf("expected 1 VillageLayoutUpdated event, got %+v", bus.events)
	}

	// GET /v1/villages
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/villages?project=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("LIST status = %d", rec.Code)
	}

	var list api.VillagesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}

	if len(list.Villages) != 1 || list.Villages[0].Source != "file" {
		t.Fatalf("unexpected list response: %+v", list)
	}

	// DELETE resets to default
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/projects/demo/village", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if len(bus.events) != 2 {
		t.Fatalf("expected 2 events after DELETE, got %d", len(bus.events))
	}
}
