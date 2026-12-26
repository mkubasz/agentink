package module_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
	"github.com/mkubasz/agentink/internal/scout/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

var (
	readRoutes = []struct{ method, path string }{
		{http.MethodGet, "/v1/scout/equipment"},
		{http.MethodGet, "/v1/scout/expeditions"},
		{http.MethodGet, "/v1/scout/expeditions/x"},
		{http.MethodGet, "/v1/scout/expeditions/x/preview"},
		{http.MethodGet, "/v1/scout/expeditions/x/sandbox"},
	}
	writeRoutes = []struct{ method, path string }{
		{http.MethodPut, "/v1/scout/equipment/x"},
		{http.MethodDelete, "/v1/scout/equipment/x"},
		{http.MethodPost, "/v1/scout/expeditions"},
		{http.MethodPut, "/v1/scout/expeditions/x/plan"},
		{http.MethodPost, "/v1/scout/expeditions/x/launch"},
		{http.MethodPost, "/v1/scout/expeditions/x/waypoints/w"},
		{http.MethodPost, "/v1/scout/expeditions/x/notes"},
		{http.MethodPost, "/v1/scout/expeditions/x/report"},
		{http.MethodPost, "/v1/scout/expeditions/x/export"},
		{http.MethodPost, "/v1/scout/expeditions/x/focus"},
		{http.MethodPost, "/v1/scout/expeditions/x/input"},
		{http.MethodPost, "/v1/scout/expeditions/x/stop"},
		{http.MethodPost, "/v1/scout/expeditions/x/sandbox/init"},
		{http.MethodPost, "/v1/scout/expeditions/x/sandbox/start"},
		{http.MethodPost, "/v1/scout/expeditions/x/sandbox/stop"},
		{http.MethodPut, "/v1/scout/expeditions/x/sandbox/file"},
	}
)

func registered(t *testing.T, mux *http.ServeMux, method, path string) bool {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody)
	_, pattern := mux.Handler(req)

	return pattern != ""
}

func TestModule_RegistersReadAndWriteRoutes(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{DataDir: t.TempDir()})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	for _, r := range append(append([]struct{ method, path string }{}, readRoutes...), writeRoutes...) {
		if !registered(t, mux, r.method, r.path) {
			t.Errorf("%s %s is not registered", r.method, r.path)
		}
	}
}

func TestModule_WebRoutesGuardOnlyTheWrites(t *testing.T) {
	t.Parallel()

	guarded := 0
	guard := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			guarded++

			w.WriteHeader(http.StatusTeapot)
		})
	}

	m := module.New(module.Deps{DataDir: t.TempDir(), Guard: guard})
	mux := http.NewServeMux()
	m.RegisterWebRoutes(mux)

	for _, r := range writeRoutes {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), r.method, r.path, http.NoBody))

		if rec.Code != http.StatusTeapot {
			t.Errorf("%s %s = %d, want the guard", r.method, r.path, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/scout/equipment", http.NoBody))

	if rec.Code == http.StatusTeapot {
		t.Error("GET /v1/scout/equipment went through the guard")
	}

	if guarded != len(writeRoutes) {
		t.Errorf("guard ran %d times, want %d", guarded, len(writeRoutes))
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{DataDir: t.TempDir()})

	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
