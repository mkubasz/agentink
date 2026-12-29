package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app/scopegate"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func composedHub(t *testing.T) *App {
	t.Helper()

	a, err := New(config.Config{DataDir: t.TempDir()}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	if _, err := a.accounts.Create(tenancy.DefaultUser, "work", ""); err != nil {
		t.Fatal(err)
	}

	return a
}

func requestFor(pattern string) *http.Request {
	method, path, _ := strings.Cut(pattern, " ")
	for strings.Contains(path, "{") {
		i, j := strings.Index(path, "{"), strings.Index(path, "}")
		path = path[:i] + "x" + path[j+1:]
	}

	return httptest.NewRequestWithContext(context.Background(), method, "http://127.0.0.1"+path, http.NoBody)
}

// Every route of class profile is served by the runtime's own mux (ADR 0072): a composed profile
// cannot fall back to the default profile's handlers for a route it forgot.
func TestComposedProfile_EveryProfileRouteIsInItsOwnMux(t *testing.T) {
	t.Parallel()

	a := composedHub(t)

	rt, release, err := a.runtimes.Acquire(t.Context(), tenancy.Scope{User: tenancy.DefaultUser, Profile: "work"})
	if err != nil {
		t.Fatal(err)
	}

	defer release()

	served := 0

	for _, pattern := range scopegate.Patterns() {
		if class, _ := scopegate.ClassOf(pattern); class != scopegate.Profile || pattern == "GET /v1/session" {
			continue
		}

		if _, got := rt.pmux.Handler(requestFor(pattern)); got == pattern {
			served++
		}

		// Each mux has the routes of the default profile's twin, no more and no less (some routes are web-only).
		for name, pair := range map[string][2]*http.ServeMux{"socket": {a.mux, rt.pmux}, "web": {a.webMux, rt.pwebMux}} {
			_, inDefault := pair[0].Handler(requestFor(pattern))
			_, inComposed := pair[1].Handler(requestFor(pattern))

			if (inDefault == pattern) != (inComposed == pattern) {
				t.Errorf("%s mux: %q is %v on the default profile and %v on the composed one", name, pattern, inDefault == pattern, inComposed == pattern)
			}
		}
	}

	if served < 80 {
		t.Errorf("the composed profile's mux serves only %d profile routes; the check is vacuous", served)
	}
}

// A composed profile owns its services: none of its module instances, stores or buses is the default's.
func TestComposedProfile_SharesNothingWithTheDefault(t *testing.T) {
	t.Parallel()

	a := composedHub(t)

	rt, release, err := a.runtimes.Acquire(t.Context(), tenancy.Scope{User: tenancy.DefaultUser, Profile: "work"})
	if err != nil {
		t.Fatal(err)
	}

	defer release()

	d := a.ProfileRuntime

	same := map[string]bool{
		"store": rt.store == d.store, "duck": rt.duck == d.duck, "bus": rt.bus == d.bus, "sse": rt.sse == d.sse,
		"registry": rt.registry == d.registry, "missions": rt.missions == d.missions, "inbox": rt.inbox == d.inbox,
		"questions": rt.questions == d.questions, "specstore": rt.specstore == d.specstore, "workspace": rt.workspace == d.workspace,
		"installer": rt.installer == d.installer, "resume": rt.resume == d.resume, "activity": rt.activity == d.activity,
		"knowledge": rt.knowledgeStore == d.knowledgeStore, "orders": rt.ordersStore == d.ordersStore,
		"improve": rt.improveHandler == d.improveHandler, "specflow": rt.specflowModule == d.specflowModule,
		"worlds": rt.worldsModule == d.worldsModule, "projects": rt.projectsModule == d.projectsModule, "scanner": rt.scanner == d.scanner,
	}

	for name, shared := range same {
		if shared {
			t.Errorf("the composed profile shares %s with the default one", name)
		}
	}

	if rt.hostLink != nil || rt.branches != nil {
		t.Error("a composed profile must not own the machines' link")
	}
}

// A composed profile closes completely on an idle close, and a reopen starts from its logs.
func TestComposedProfile_IdleCloseStopsItAndReopensWithItsState(t *testing.T) {
	t.Parallel()

	a := composedHub(t)
	h := a.Handler()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1"+path, strings.NewReader(body))
		req.Header.Set(tenancy.ProfileHeader, "work")

		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		return rec
	}

	if rec := do(http.MethodPost, "/v1/projects", `{"slug":"kept","path":"`+t.TempDir()+`"}`); rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}

	before := runtime.NumGoroutine()

	// The default profile is held by the hub; only "work" is idle.
	if n, err := a.runtimes.CloseIdle(0); n != 1 || err != nil {
		t.Fatalf("CloseIdle = %d, %v; want the composed profile closed", n, err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if rec := do(http.MethodGet, "/v1/projects", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kept"`) {
		t.Fatalf("after reopen: %d %s", rec.Code, rec.Body.String())
	}
}

// An archived profile opens as not found, and an archived default one cannot exist.
func TestComposedProfile_ArchivedOpensAsNotFound(t *testing.T) {
	t.Parallel()

	a := composedHub(t)

	if err := a.accounts.Archive(tenancy.DefaultUser, "work"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1/v1/projects", http.NoBody)
	req.Header.Set(tenancy.ProfileHeader, "work")

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("archived profile = %d, want 404", rec.Code)
	}
}

// A17: closing a non-default composed profile must not close the shared
// HostRuntime.hostsModule used by the default profile and instance.
func TestComposedProfile_CloseDoesNotCloseHostMachines(t *testing.T) {
	t.Parallel()

	const workProfile = "work"

	a := composedHub(t)

	// Open and then close the non-default "work" profile via CloseIdle.
	rt, release, err := a.runtimes.Acquire(t.Context(), tenancy.Scope{User: tenancy.DefaultUser, Profile: workProfile})
	if err != nil {
		t.Fatal(err)
	}

	if rt.ordersModule == nil || rt.specflowModule == nil {
		t.Fatal("composed profile missing orders or specflow module")
	}

	release()

	if n, err := a.runtimes.CloseIdle(0); n != 1 || err != nil {
		t.Fatalf("CloseIdle = %d, %v; want 1", n, err)
	}

	// Host-level hostsModule must still be open and functional on the default hub.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/hosts", strings.NewReader(`{"name":"worker-1"}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/hosts after closing non-default profile = %d (%s), want 201", rec.Code, rec.Body.String())
	}

	listRec := httptest.NewRecorder()
	a.Handler().ServeHTTP(listRec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://unix/v1/hosts", http.NoBody))

	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), `"worker-1"`) {
		t.Fatalf("GET /v1/hosts after closing non-default profile = %d (%s)", listRec.Code, listRec.Body.String())
	}
}
