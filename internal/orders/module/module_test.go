package module_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/module"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

// fakeRoutes registers one read and one write route the way the manage handler does.
type fakeRoutes struct {
	socketCalls int
}

func (f *fakeRoutes) RegisterRoutes(mux *http.ServeMux, wrapWrite func(http.Handler) http.Handler) {
	var write http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	if wrapWrite != nil {
		write = wrapWrite(write)
	}

	mux.Handle("GET /v1/orders", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	mux.Handle("POST /v1/orders", write)
}

func (f *fakeRoutes) RegisterSocketRoutes(mux *http.ServeMux) {
	f.socketCalls++
	f.RegisterRoutes(mux, nil)
}

type fakeImprove struct {
	active int
	closed int
}

func (f *fakeImprove) RegisterRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	mux.Handle("GET /v1/improve/settings", guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
}

func (f *fakeImprove) ActiveCount() int { return f.active }

func (f *fakeImprove) Close() { f.closed++ }

func serve(t *testing.T, mux *http.ServeMux, method, path string) int {
	t.Helper()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))

	return rec.Code
}

func TestModule_RegistersTheOrdersRoutesUnguardedAndOmitsImproveOnSocket(t *testing.T) {
	t.Parallel()

	routes := &fakeRoutes{}
	imp := &fakeImprove{active: 1}
	m := module.New(module.Deps{Handler: routes, Improve: imp, Guard: func(http.Handler) http.Handler {
		t.Error("the guard must not run on the Unix socket surface")

		return nil
	}})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	if routes.socketCalls != 1 {
		t.Errorf("RegisterSocketRoutes calls = %d, want 1", routes.socketCalls)
	}

	if got := serve(t, mux, http.MethodGet, "/v1/orders"); got != http.StatusOK {
		t.Errorf("GET /v1/orders = %d", got)
	}

	if got := serve(t, mux, http.MethodPost, "/v1/orders"); got != http.StatusNoContent {
		t.Errorf("POST /v1/orders = %d", got)
	}

	if got := serve(t, mux, http.MethodGet, "/v1/improve/settings"); got != http.StatusNotFound {
		t.Errorf("GET /v1/improve/settings on socket = %d, want 404", got)
	}

	if got := m.ImproveActiveCount(); got != 1 {
		t.Errorf("ImproveActiveCount = %d, want 1", got)
	}
}

func TestModule_GuardedRoutesWrapWritesAndImprove(t *testing.T) {
	t.Parallel()

	deny := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	}
	m := module.New(module.Deps{Handler: &fakeRoutes{}, Improve: &fakeImprove{}, Guard: deny})
	mux := http.NewServeMux()
	m.RegisterGuardedRoutes(mux)

	if got := serve(t, mux, http.MethodGet, "/v1/orders"); got != http.StatusOK {
		t.Errorf("GET /v1/orders = %d, reads are not guarded", got)
	}

	if got := serve(t, mux, http.MethodPost, "/v1/orders"); got != http.StatusForbidden {
		t.Errorf("POST /v1/orders = %d, writes are guarded", got)
	}

	if got := serve(t, mux, http.MethodGet, "/v1/improve/settings"); got != http.StatusForbidden {
		t.Errorf("GET /v1/improve/settings = %d, improve routes are guarded", got)
	}
}

func TestModule_CloseDrainsImproveAndIsIdempotent(t *testing.T) {
	t.Parallel()

	imp := &fakeImprove{}
	m := module.New(module.Deps{Handler: &fakeRoutes{}, Improve: imp})

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	if imp.closed != 2 {
		t.Errorf("improve Close calls = %d, want 2", imp.closed)
	}
}
