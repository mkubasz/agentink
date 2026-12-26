package module_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
	"github.com/mkubasz/agentink/internal/worlds/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

func TestModule_RegistersTheWorldRoutes(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequestWithContext(t.Context(), method, "/v1/world", http.NoBody)
		if _, pattern := mux.Handler(req); pattern == "" {
			t.Errorf("%s /v1/world is not registered", method)
		}
	}
}

func TestModule_WebRoutesGuardOnlyThePut(t *testing.T) {
	t.Parallel()

	guard := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	}

	m := module.New(module.Deps{Guard: guard})
	mux := http.NewServeMux()
	m.RegisterWebRoutes(mux)

	put := httptest.NewRecorder()
	mux.ServeHTTP(put, httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/v1/world", http.NoBody))

	if put.Code != http.StatusTeapot {
		t.Errorf("PUT /v1/world = %d, want the guard", put.Code)
	}

	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/world", http.NoBody))

	if get.Code != http.StatusOK {
		t.Errorf("GET /v1/world = %d, want 200", get.Code)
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
