package modulemap_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/projects/modulemap"
	"github.com/mkubasz/agentink/internal/projects/registerproject"
)

const (
	testProject  = "shop"
	testSupplier = "ocr"
	testModule   = "internal/store"
)

type fixture struct {
	handler *modulemap.Handler
	maps    *domain.ModuleMaps
	store   *eventlog.Store
	repo    string
}

func setup(t *testing.T) fixture {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	now := func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }
	b := bus.New(store, slog.New(slog.DiscardHandler))
	reg := domain.NewRegistry()
	maps := domain.NewModuleMaps()

	b.Subscribe("projects", func(_ context.Context, e eventlog.Envelope) error { return reg.Apply(e) })
	b.Subscribe("modules", func(_ context.Context, e eventlog.Envelope) error { return maps.Apply(e) })

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, filepath.FromSlash(testModule)), 0o750); err != nil {
		t.Fatal(err)
	}

	for slug, path := range map[string]string{testProject: repo, testSupplier: t.TempDir()} {
		if _, err := registerproject.New(b, reg, now).Handle(t.Context(), api.RegisterProjectRequest{Slug: slug, Path: path}); err != nil {
			t.Fatal(err)
		}
	}

	return fixture{handler: modulemap.New(b, reg, maps, now), maps: maps, store: store, repo: repo}
}

func moduleEvents(t *testing.T, store *eventlog.Store) []eventlog.Envelope {
	t.Helper()

	var out []eventlog.Envelope

	if err := store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == domain.EventModulesSet {
			out = append(out, e)
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	return out
}

func TestModuleMap_SetEmitsTheWholeMapWithTheNextRevision(t *testing.T) {
	t.Parallel()

	f := setup(t)

	got, err := f.handler.Set(t.Context(), testProject, modulemap.Command{Modules: []api.ProjectModule{
		{Path: testModule, Importance: domain.LevelHigh, Dependencies: []api.ModuleDependency{{Project: testSupplier, Path: "api"}}},
		{Path: "not/yet"},
	}})
	if err != nil {
		t.Fatalf("Set: %v", err)
	}

	if got.Revision != 1 || len(got.Modules) != 2 || got.ProductionRef != domain.DefaultProductionRef {
		t.Fatalf("map = %+v", got)
	}

	// A path that is not there is saved and flagged, not refused.
	if !slices.Equal(got.MissingPaths, []string{"not/yet"}) {
		t.Fatalf("missing paths = %v, want [not/yet]", got.MissingPaths)
	}

	events := moduleEvents(t, f.store)
	if len(events) != 1 || events[0].Project != testProject || events[0].Subject != "project/"+testProject || events[0].CorrelationID == "" {
		t.Fatalf("events = %+v", events)
	}

	var data domain.ModulesSet
	if err := json.Unmarshal(events[0].Data, &data); err != nil || data.Revision != 1 || len(data.Modules) != 2 {
		t.Fatalf("data = %+v, err %v", data, err)
	}
}

func TestModuleMap_StaleRevisionIsRefused(t *testing.T) {
	t.Parallel()

	f := setup(t)
	set := func(revision int, path string) error {
		_, err := f.handler.Set(t.Context(), testProject, modulemap.Command{Revision: revision, Modules: []api.ProjectModule{{Path: path}}})

		return err
	}

	if err := set(0, "a"); err != nil {
		t.Fatal(err)
	}

	for _, stale := range []int{0, 2} {
		if err := set(stale, "b"); !errors.Is(err, modulemap.ErrStale) {
			t.Fatalf("revision %d: err = %v, want ErrStale", stale, err)
		}
	}

	if got := f.maps.Get(testProject); got.Revision != 1 || got.Modules[0].Path != "a" {
		t.Fatalf("a refused write changed the map: %+v", got)
	}

	// Two edits that start from the same revision: one wins.
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		wins int
	)

	for range 8 {
		wg.Go(func() {
			if err := set(1, "c"); err == nil {
				mu.Lock()
				defer mu.Unlock()

				wins++
			}
		})
	}

	wg.Wait()

	if wins != 1 {
		t.Fatalf("%d writes from revision 1 succeeded, want 1", wins)
	}
}

func TestModuleMap_HTTP(t *testing.T) {
	t.Parallel()

	f := setup(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/projects/{slug}/modules", f.handler.HandleGet)
	mux.HandleFunc("PUT /v1/projects/{slug}/modules", f.handler.HandlePut)

	do := func(method, slug, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, "/v1/projects/"+slug+"/modules", bytes.NewBufferString(body)))

		return rec
	}

	cases := []struct {
		name, method, slug, body string
		want                     int
	}{
		{"empty map", http.MethodGet, testProject, "", http.StatusOK},
		{"unknown project", http.MethodGet, "nope", "", http.StatusNotFound},
		{"saved", http.MethodPut, testProject, `{"revision":0,"modules":[{"path":"internal/store","importance":"high"}]}`, http.StatusOK},
		{"stale", http.MethodPut, testProject, `{"revision":0,"modules":[]}`, http.StatusConflict},
		{"outside the project", http.MethodPut, testProject, `{"revision":1,"modules":[{"path":"../../etc"}]}`, http.StatusBadRequest},
		{"unregistered supplier", http.MethodPut, testProject, `{"revision":1,"modules":[{"path":"a","dependencies":[{"project":"ghost","path":"b"}]}]}`, http.StatusBadRequest},
		{"bad ref", http.MethodPut, testProject, `{"revision":1,"production_ref":"--all","modules":[]}`, http.StatusBadRequest},
		{"write to unknown project", http.MethodPut, "nope", `{"revision":0,"modules":[]}`, http.StatusNotFound},
		{"not JSON", http.MethodPut, testProject, `{`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		if rec := do(tc.method, tc.slug, tc.body); rec.Code != tc.want {
			t.Fatalf("%s: code = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	var got api.ProjectModulesResponse
	if err := json.Unmarshal(do(http.MethodGet, testProject, "").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Revision != 1 || len(got.Modules) != 1 || got.Modules[0].Importance != domain.LevelHigh || len(got.MissingPaths) != 0 {
		t.Fatalf("GET after the refused writes = %+v", got)
	}
}

// A disk that ignores letter case opens Internal/store too, but no file git
// lists is ever under that name: the owner has to see that the path is dead.
func TestModuleMap_OtherLetterCaseIsMissing(t *testing.T) {
	t.Parallel()

	f := setup(t)

	if err := os.Mkdir(filepath.Join(f.repo, "internal", "żółw"), 0o750); err != nil {
		t.Fatal(err)
	}

	paths := []string{testModule, "Internal/store", "internal/Store", "internal", "internal/żółw"}
	if got, want := modulemap.MissingPaths(f.repo, paths), []string{"Internal/store", "internal/Store"}; !slices.Equal(got, want) {
		t.Errorf("missing = %q, want %q", got, want)
	}
}
