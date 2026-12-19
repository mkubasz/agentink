package village

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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

	assertAbsentVillageLoadsDefault(t, repo)
	saveCustomVillage(t, repo)
	assertSavedVillageReloads(t, repo)
	assertResetRemovesVillage(t, repo)
}

// assertAbsentVillageLoadsDefault checks that an absent file returns the default layout.
func assertAbsentVillageLoadsDefault(t *testing.T, repo string) {
	t.Helper()

	def, present, err := Load(repo)
	if err != nil || present {
		t.Fatalf("Load absent = (%v, %v, %v), want default with present=false", def, present, err)
	}

	if len(def.Buildings) != 9 {
		t.Fatalf("default buildings = %d, want 9", len(def.Buildings))
	}
}

// saveCustomVillage saves a custom layout and checks its normalized form.
func saveCustomVillage(t *testing.T, repo string) {
	t.Helper()

	custom := api.VillageLayout{
		Buildings: []api.VillageBuilding{
			{Type: bTypeForge, Label: "API Forge", GX: 1, GY: 2, FilterArea: "api"},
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
}

// assertSavedVillageReloads reloads the saved layout from disk.
func assertSavedVillageReloads(t *testing.T, repo string) {
	t.Helper()

	loaded, present, err := Load(repo)
	if err != nil || !present {
		t.Fatalf("Load after save = (%v, %v, %v)", loaded, present, err)
	}

	if len(loaded.Buildings) != 2 || loaded.Buildings[0].FilterArea != "api" {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}
}

// assertResetRemovesVillage checks that Reset deletes .agentink/village.json and returns the default.
func assertResetRemovesVillage(t *testing.T, repo string) {
	t.Helper()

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
				Buildings: []api.VillageBuilding{{Type: bTypeForge, GX: 8, GY: 0}},
			},
		},
		{
			name: "duplicate tile",
			layout: api.VillageLayout{
				Buildings: []api.VillageBuilding{
					{Type: bTypeForge, GX: 2, GY: 3},
					{Type: bTypeOak, GX: 2, GY: 3},
				},
			},
		},
		{
			name: "adjacent orthogonal buildings rejected",
			layout: api.VillageLayout{
				GridSize: 8,
				Buildings: []api.VillageBuilding{
					{Type: bTypeForge, GX: 2, GY: 3},
					{Type: bTypeOak, GX: 3, GY: 3},
				},
			},
		},
		{
			name: "adjacent diagonal buildings rejected",
			layout: api.VillageLayout{
				GridSize: 8,
				Buildings: []api.VillageBuilding{
					{Type: bTypeForge, GX: 2, GY: 3},
					{Type: bTypeOak, GX: 3, GY: 4},
				},
			},
		},
		{
			name: "building on water rejected",
			layout: api.VillageLayout{
				GridSize: 8,
				Buildings: []api.VillageBuilding{
					{Type: bTypeForge, GX: 2, GY: 3},
				},
				Tiles: []api.VillageTile{
					{GX: 2, GY: 3, Kind: TileWater},
				},
			},
		},
		{
			name: "unknown theme rejected",
			layout: api.VillageLayout{
				GridSize: 8,
				Theme:    "mars",
			},
		},
		{
			name: "invalid road coordinate",
			layout: api.VillageLayout{
				GridSize: 8,
				Roads:    []string{"9,1"},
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

	if err := os.MkdirAll(filepath.Join(repo, ".agentink"), 0o750); err != nil {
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

	var pv api.ProjectVillage

	assertGetDefaultVillage(t, mux, &pv)
	assertPutCustomVillage(t, mux, bus, &pv)
	assertListVillages(t, mux)
	assertDeleteResetsVillage(t, mux, bus)
}

func serveVillageRequest(t *testing.T, mux *http.ServeMux, method, target string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, body))

	return rec
}

// assertGetDefaultVillage checks GET returns the default layout when none is saved.
func assertGetDefaultVillage(t *testing.T, mux *http.ServeMux, pv *api.ProjectVillage) {
	t.Helper()

	rec := serveVillageRequest(t, mux, http.MethodGet, "/v1/projects/demo/village", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "default" || len(pv.Layout.Buildings) != 9 {
		t.Fatalf("unexpected default response: %+v", *pv)
	}
}

// assertPutCustomVillage checks PUT saves a custom layout and emits one update event.
func assertPutCustomVillage(t *testing.T, mux *http.ServeMux, bus *fakeBus, pv *api.ProjectVillage) {
	t.Helper()

	body := `{"buildings":[{"type":"library","label":"Backend Lab","gx":1,"gy":1,"filterArea":"backend"}],"roads":["1,2"]}`
	rec := serveVillageRequest(t, mux, http.MethodPut, "/v1/projects/demo/village", bytes.NewBufferString(body))

	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), pv); err != nil {
		t.Fatal(err)
	}

	if pv.Source != "file" || len(pv.Layout.Buildings) != 1 || pv.Layout.Buildings[0].Label != "Backend Lab" {
		t.Fatalf("unexpected PUT response: %+v", *pv)
	}

	if len(bus.events) != 1 || bus.events[0].Type != EventVillageLayoutUpdated {
		t.Fatalf("expected 1 VillageLayoutUpdated event, got %+v", bus.events)
	}
}

// assertListVillages checks GET /v1/villages lists the saved village.
func assertListVillages(t *testing.T, mux *http.ServeMux) {
	t.Helper()

	rec := serveVillageRequest(t, mux, http.MethodGet, "/v1/villages?project=demo", nil)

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
}

// assertDeleteResetsVillage checks DELETE resets to the default and emits a second event.
func assertDeleteResetsVillage(t *testing.T, mux *http.ServeMux, bus *fakeBus) {
	t.Helper()

	rec := serveVillageRequest(t, mux, http.MethodDelete, "/v1/projects/demo/village", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if len(bus.events) != 2 {
		t.Fatalf("expected 2 events after DELETE, got %d", len(bus.events))
	}
}

func TestLegacyVillageFileLoadsBackwardsCompatibly(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".agentink"), 0o750); err != nil {
		t.Fatal(err)
	}

	// Pre-INK-14 layout with adjacent buildings and no gridSize/tiles fields.
	legacy := `{"buildings":[{"id":"b1","type":"forge","label":"Forge","gx":2,"gy":2},{"id":"b2","type":"oak","label":"Oak","gx":3,"gy":2}],"roads":["2,3","3,3"]}`
	if err := os.WriteFile(filepath.Join(repo, ".agentink", "village.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, present, err := Load(repo)
	if err != nil || !present {
		t.Fatalf("legacy Load failed: present=%v err=%v", present, err)
	}

	if loaded.GridSize != 8 || loaded.Theme != ThemeForest || len(loaded.Buildings) != 2 {
		t.Fatalf("unexpected legacy loaded layout: %+v", loaded)
	}

	if len(loaded.Tiles) == 0 {
		t.Fatalf("expected synthesized decorative terrain for legacy layout")
	}
}

func TestExpandGridIfNeededCentersExistingVillage(t *testing.T) {
	t.Parallel()

	layout := api.VillageLayout{
		GridSize: 8,
		Theme:    ThemeEdo,
		Buildings: []api.VillageBuilding{
			{ID: "b1", Type: bTypeForge, GX: 0, GY: 0},
			{ID: "b2", Type: bTypeOak, GX: 2, GY: 0},
			{ID: "b3", Type: "gate", GX: 4, GY: 0},
			{ID: "b4", Type: "garrison", GX: 6, GY: 0},
			{ID: "b5", Type: "library", GX: 0, GY: 2},
			{ID: "b6", Type: "posthouse", GX: 2, GY: 2},
			{ID: "b7", Type: "watchtower", GX: 4, GY: 2}, // 7th building triggers 8 -> 10
		},
		Roads: []string{"1,1"},
		Tiles: []api.VillageTile{{GX: 5, GY: 5, Kind: TileWater}},
	}

	expanded := ExpandGridIfNeeded(layout)
	if expanded.GridSize != 10 {
		t.Fatalf("expanded GridSize = %d, want 10", expanded.GridSize)
	}

	if expanded.Buildings[0].GX != 1 || expanded.Buildings[0].GY != 1 {
		t.Fatalf("expected building shifted by +1,+1, got (%d,%d)", expanded.Buildings[0].GX, expanded.Buildings[0].GY)
	}

	if expanded.Roads[0] != "2,2" || expanded.Tiles[0].GX != 6 || expanded.Tiles[0].GY != 6 {
		t.Fatalf("expected roads and tiles shifted by +1,+1, got roads=%v tiles=%+v", expanded.Roads, expanded.Tiles)
	}
}
