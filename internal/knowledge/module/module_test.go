package module_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/knowledge/module"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

type fakeHandler struct{}

func ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func (fakeHandler) HandleGetGraph(w http.ResponseWriter, r *http.Request)       { ok(w, r) }
func (fakeHandler) HandleListReports(w http.ResponseWriter, r *http.Request)    { ok(w, r) }
func (fakeHandler) HandleEnrich(w http.ResponseWriter, r *http.Request)         { ok(w, r) }
func (fakeHandler) HandleGenerateReport(w http.ResponseWriter, r *http.Request) { ok(w, r) }
func (fakeHandler) HandleInstallDuckPGQ(w http.ResponseWriter, r *http.Request) { ok(w, r) }

type fakeAuto struct {
	handled chan string
	closed  int
}

func (f *fakeAuto) Handle(_ context.Context, e eventlog.Envelope) error {
	f.handled <- e.Type

	return nil
}

func (f *fakeAuto) Close() { f.closed++ }

type noAppend struct{}

func (noAppend) Append(eventlog.Envelope) error { return nil }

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
	{http.MethodGet, "/v1/knowledge/graph", false},
	{http.MethodGet, "/v1/knowledge/reports", false},
	{http.MethodPost, "/v1/knowledge/enrich", true},
	{http.MethodPost, "/v1/knowledge/report", true},
	{http.MethodPost, "/v1/knowledge/duckpgq/install", true},
}

func TestModule_RegistersTheKnowledgeRoutesUnguarded(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{Handler: fakeHandler{}, Guard: func(http.Handler) http.Handler {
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
	m := module.New(module.Deps{Handler: fakeHandler{}, Guard: deny})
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

func TestModule_ReactsToTheAutoEnrichEvents(t *testing.T) {
	t.Parallel()

	auto := &fakeAuto{handled: make(chan string, 2)}
	m := module.New(module.Deps{Handler: fakeHandler{}, Auto: auto, AutoEvents: []string{"MissionFinished"}})
	b := bus.New(noAppend{}, nil)
	m.RegisterReactions(b)

	for _, typ := range []string{"Other", "MissionFinished"} {
		if err := b.Publish(t.Context(), eventlog.Envelope{ID: "e-" + typ, Type: typ, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}

	if got := <-auto.handled; got != "MissionFinished" {
		t.Errorf("auto worker saw %q, want only MissionFinished", got)
	}

	select {
	case extra := <-auto.handled:
		t.Errorf("auto worker also saw %q", extra)
	default:
	}
}

func TestModule_CloseStopsTheWorkerOnce(t *testing.T) {
	t.Parallel()

	auto := &fakeAuto{handled: make(chan string, 1)}
	m := module.New(module.Deps{Handler: fakeHandler{}, Auto: auto})

	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}

	if auto.closed != 1 {
		t.Errorf("worker closed %d times, want 1", auto.closed)
	}
}

func TestModule_WithoutAutoWorkerCloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{Handler: fakeHandler{}})
	m.RegisterReactions(bus.New(noAppend{}, nil))

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
