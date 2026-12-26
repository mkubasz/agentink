package module_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
	"github.com/mkubasz/agentink/internal/specflow/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

func registered(mux *http.ServeMux, method, path string) bool {
	_, pattern := mux.Handler(httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))

	return pattern != ""
}

func newModule(t *testing.T) *module.Module {
	t.Helper()

	return module.New(module.Deps{
		WorkflowDir: t.TempDir(),
		SyncSkills:  func(http.ResponseWriter, *http.Request) {},
	})
}

func TestModule_RegistersTheReadRoutes(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	newModule(t).RegisterRoutes(mux)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/workflows"},
		{http.MethodGet, "/v1/workflow-presets"},
		{http.MethodGet, "/v1/projects/x/workflow"},
		{http.MethodPost, "/v1/workflows/transform-prompt"},
		{http.MethodGet, "/v1/specs"},
		{http.MethodGet, "/v1/projects/x/specs/y"},
		{http.MethodPost, "/v1/projects/x/specs/y/move"},
		{http.MethodPost, "/v1/projects/x/specs/y/log"},
		{http.MethodPost, "/v1/projects/x/specs/y/level"},
		{http.MethodPost, "/v1/projects/x/specs"},
		{http.MethodGet, "/v1/plans"},
		{http.MethodPost, "/v1/workspace/refresh"},
	} {
		if !registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s is not registered", tc.method, tc.path)
		}
	}

	if registered(mux, http.MethodPut, "/v1/workflow-presets/p") {
		t.Error("a write must not be a shared route")
	}
}

func TestModule_WritesAreOnBothSurfacesAndGuardedOnTheWebOne(t *testing.T) {
	t.Parallel()

	m := newModule(t)

	socket := http.NewServeMux()
	m.RegisterSocketRoutes(socket)

	guarded := 0
	web := http.NewServeMux()
	m.RegisterWebRoutes(web, func(next http.Handler) http.Handler {
		guarded++

		return next
	})

	if guarded != 6 {
		t.Errorf("guard wrapped %d handlers, want 6", guarded)
	}

	for _, mux := range []*http.ServeMux{socket, web} {
		for _, tc := range []struct{ method, path string }{
			{http.MethodPut, "/v1/workflow-presets/p"},
			{http.MethodDelete, "/v1/workflow-presets/p"},
			{http.MethodPut, "/v1/projects/x/workflow"},
			{http.MethodPost, "/v1/projects/x/workflow/sync-skills"},
			{http.MethodPost, "/v1/projects/x/plans"},
			{http.MethodPatch, "/v1/projects/x/plans/p"},
		} {
			if !registered(mux, tc.method, tc.path) {
				t.Errorf("%s %s is not registered", tc.method, tc.path)
			}
		}
	}
}

func TestModule_OwnsTheScannerAndLibrary(t *testing.T) {
	t.Parallel()

	m := newModule(t)
	if m.Scanner() == nil || m.Library() == nil || m.Store() == nil {
		t.Fatal("scanner, library and store must exist")
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := newModule(t)
	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
