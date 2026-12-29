package module_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
	"github.com/mkubasz/agentink/internal/projects/module"
)

const villagePath = "/v1/projects/x/village"

var _ platformmodule.Module = (*module.Module)(nil)

func registered(mux *http.ServeMux, method, path string) bool {
	_, pattern := mux.Handler(httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))

	return pattern != ""
}

func TestModule_RegistersTheSharedRoutes(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	module.New(module.Deps{Shipped: func(http.ResponseWriter, *http.Request) {}}).RegisterRoutes(mux)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/projects"},
		{http.MethodGet, "/v1/villages"},
		{http.MethodGet, "/v1/village-styles"},
		{http.MethodGet, villagePath},
		{http.MethodGet, "/v1/projects/x/modules"},
		{http.MethodGet, "/v1/projects/x/modules/shipped"},
	} {
		if !registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s is not registered", tc.method, tc.path)
		}
	}

	// Writes belong to one surface each.
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/v1/projects"},
		{http.MethodPut, villagePath},
		{http.MethodPut, "/v1/projects/x/modules"},
	} {
		if registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s must not be a shared route", tc.method, tc.path)
		}
	}
}

func TestModule_SocketHasVillageWritesButNoModuleWrite(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	module.New(module.Deps{}).RegisterSocketRoutes(mux)

	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, "/v1/projects", true},
		{http.MethodPut, villagePath, true},
		{http.MethodDelete, villagePath, true},
		{http.MethodPost, "/v1/projects/x/village/generate", true},
		{http.MethodPut, "/v1/projects/x/modules", false},
	} {
		if got := registered(mux, tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s registered = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestModule_WebWritesGoThroughTheGuard(t *testing.T) {
	t.Parallel()

	guarded := 0
	guard := func(next http.Handler) http.Handler {
		guarded++

		return next
	}

	mux := http.NewServeMux()
	module.New(module.Deps{}).RegisterWebRoutes(mux, guard)

	if guarded != 5 {
		t.Errorf("guard wrapped %d handlers, want 5 (project register, three village writes and the module map)", guarded)
	}

	if !registered(mux, http.MethodPost, "/v1/projects") {
		t.Error("POST /v1/projects is not registered on the web surface")
	}

	if !registered(mux, http.MethodPut, "/v1/projects/x/modules") {
		t.Error("PUT /v1/projects/{slug}/modules is not registered on the web surface")
	}
}

func TestModule_OwnsTheProjections(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	if m.Registry() == nil || m.Modules() == nil {
		t.Fatal("registry and module maps must exist")
	}

	if got := len(m.Registry().List()); got != 0 {
		t.Errorf("a new registry holds %d projects", got)
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
