package module_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
	"github.com/mkubasz/agentink/internal/steward/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

type fakeHandler struct{ closed int }

func ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func (*fakeHandler) HandleGetConfig(w http.ResponseWriter, r *http.Request)      { ok(w, r) }
func (*fakeHandler) HandleUpdateConfig(w http.ResponseWriter, r *http.Request)   { ok(w, r) }
func (*fakeHandler) HandleUpsertProvider(w http.ResponseWriter, r *http.Request) { ok(w, r) }
func (*fakeHandler) HandleDeleteProvider(w http.ResponseWriter, r *http.Request) { ok(w, r) }
func (*fakeHandler) HandleTestProvider(w http.ResponseWriter, r *http.Request)   { ok(w, r) }
func (*fakeHandler) HandleChat(w http.ResponseWriter, r *http.Request)           { ok(w, r) }
func (*fakeHandler) HandleCloseSession(w http.ResponseWriter, r *http.Request)   { ok(w, r) }

func (f *fakeHandler) Close() error {
	f.closed++

	return errors.New("sessions did not drain")
}

func code(t *testing.T, mux *http.ServeMux, method, path string) int {
	t.Helper()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))

	return rec.Code
}

var routes = []struct {
	method, path string
	write        bool
}{
	{http.MethodGet, "/v1/steward/config", false},
	{http.MethodPut, "/v1/steward/config", true},
	{http.MethodPut, "/v1/steward/providers/p", true},
	{http.MethodDelete, "/v1/steward/providers/p", true},
	{http.MethodPost, "/v1/steward/test", true},
	{http.MethodPost, "/v1/steward/chat", true},
	{http.MethodPost, "/v1/steward/sessions/s/close", true},
}

func TestModule_RegistersTheStewardRoutesUnguarded(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{Handler: &fakeHandler{}, Guard: func(http.Handler) http.Handler {
		t.Error("the guard must not run on the Unix socket surface")

		return nil
	}})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	for _, r := range routes {
		if got := code(t, mux, r.method, r.path); got != http.StatusOK {
			t.Errorf("%s %s = %d", r.method, r.path, got)
		}
	}
}

func TestModule_GuardedRoutesWrapOnlyTheWrites(t *testing.T) {
	t.Parallel()

	deny := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	}
	m := module.New(module.Deps{Handler: &fakeHandler{}, Guard: deny})
	mux := http.NewServeMux()
	m.RegisterGuardedRoutes(mux)

	for _, r := range routes {
		want := http.StatusOK
		if r.write {
			want = http.StatusForbidden
		}

		if got := code(t, mux, r.method, r.path); got != want {
			t.Errorf("%s %s = %d, want %d", r.method, r.path, got, want)
		}
	}
}

func TestModule_CloseIsIdempotentAndReportsTheFirstError(t *testing.T) {
	t.Parallel()

	h := &fakeHandler{}
	m := module.New(module.Deps{Handler: h})

	first := m.Close()
	second := m.Close()

	if first == nil || second == nil || first.Error() != second.Error() {
		t.Errorf("Close = %v then %v, want the same error twice", first, second)
	}

	if h.closed != 1 {
		t.Errorf("handler closed %d times, want 1", h.closed)
	}
}
