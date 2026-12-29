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
		{http.MethodGet, "/v1/specs"},
		{http.MethodGet, "/v1/projects/x/specs/y"},
		{http.MethodGet, "/v1/projects/x/specs/y/checks"},
		{http.MethodGet, "/v1/projects/x/specs/y/review-report"},
		{http.MethodGet, "/v1/plans"},
	} {
		if !registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s is not registered", tc.method, tc.path)
		}
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/v1/workflow-presets/p"},
		{http.MethodPost, "/v1/workflows/transform-prompt"},
		{http.MethodPost, "/v1/projects/x/specs"},
		{http.MethodPost, "/v1/projects/x/specs/y/move"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/G1/results"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/G1/pass"},
		{http.MethodPost, "/v1/workspace/refresh"},
	} {
		if registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s must not be an unguarded shared route", tc.method, tc.path)
		}
	}
}

func TestModule_WritesAreGuardedOnWebAndPassIsWebOnly(t *testing.T) {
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

	if guarded != 18 {
		t.Errorf("guard wrapped %d handlers, want 18", guarded)
	}

	sharedWrites := []struct{ method, path string }{
		{http.MethodPut, "/v1/workflow-presets/p"},
		{http.MethodDelete, "/v1/workflow-presets/p"},
		{http.MethodPut, "/v1/projects/x/workflow"},
		{http.MethodPost, "/v1/projects/x/workflow/sync-skills"},
		{http.MethodPost, "/v1/workflows/transform-prompt"},
		{http.MethodPost, "/v1/projects/x/specs"},
		{http.MethodPost, "/v1/projects/x/specs/y/move"},
		{http.MethodPost, "/v1/projects/x/specs/y/log"},
		{http.MethodPost, "/v1/projects/x/specs/y/level"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/G1/results"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/G1/waiver"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/plan"},
		{http.MethodPost, "/v1/projects/x/specs/y/checks/ready"},
		{http.MethodPost, "/v1/projects/x/specs/y/review-rounds"},
		{http.MethodPost, "/v1/projects/x/plans"},
		{http.MethodPatch, "/v1/projects/x/plans/p"},
		{http.MethodPost, "/v1/workspace/refresh"},
	}

	for _, mux := range []*http.ServeMux{socket, web} {
		for _, tc := range sharedWrites {
			if !registered(mux, tc.method, tc.path) {
				t.Errorf("%s %s is not registered", tc.method, tc.path)
			}
		}
	}

	if registered(socket, http.MethodPost, "/v1/projects/x/specs/y/checks/G1/pass") {
		t.Error("owner-only pass route must not be registered on the agent socket")
	}

	if !registered(web, http.MethodPost, "/v1/projects/x/specs/y/checks/G1/pass") {
		t.Error("owner-only pass route must be registered on the web surface")
	}
}

func TestModule_OwnsScannerLibraryChecksAndEditSpec(t *testing.T) {
	t.Parallel()

	m := newModule(t)
	if m.Scanner() == nil || m.Library() == nil || m.Store() == nil || m.Checks() == nil || m.EditSpec() == nil {
		t.Fatal("scanner, library, store, checks and editSpec must exist")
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
