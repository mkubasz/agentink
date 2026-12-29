package scopegate_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mkubasz/agentink/internal/app/scopegate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

type ctxKey struct{}

// probe records how the gate used its Acquirer.
type probe struct {
	acquired, released atomic.Int32
	scope              atomic.Value
	failWith           error
}

func (p *probe) acquire(ctx context.Context, scope tenancy.Scope) (context.Context, func(), error) {
	if p.failWith != nil {
		return nil, nil, p.failWith
	}

	p.acquired.Add(1)
	p.scope.Store(scope)

	return context.WithValue(ctx, ctxKey{}, "runtime"), func() { p.released.Add(1) }, nil
}

func serve(p *probe, pattern, header string, next http.Handler) *httptest.ResponseRecorder {
	gate := scopegate.Gate(func(*http.Request) string { return pattern }, p.acquire, next)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
	if header != "" {
		req.Header.Set(tenancy.ProfileHeader, header)
	}

	rec := httptest.NewRecorder()
	gate.ServeHTTP(rec, req)

	return rec
}

func TestGate_AProfileRouteHoldsTheRuntimeUntilTheHandlerReturns(t *testing.T) {
	t.Parallel()

	p := &probe{}

	var heldInside int32

	rec := serve(p, "GET /v1/inbox", "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		heldInside = p.acquired.Load() - p.released.Load()

		if r.Context().Value(ctxKey{}) != "runtime" {
			t.Error("the handler did not get the runtime's context")
		}

		w.WriteHeader(http.StatusNoContent)
	}))

	if rec.Code != http.StatusNoContent || heldInside != 1 || p.released.Load() != 1 {
		t.Fatalf("code=%d held inside=%d released=%d", rec.Code, heldInside, p.released.Load())
	}

	if got, _ := p.scope.Load().(tenancy.Scope); got != tenancy.DefaultScope() {
		t.Fatalf("no header must mean the default profile, got %+v", got)
	}
}

func TestGate_OtherClassesAndNoRouteNeverOpenARuntime(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{"GET /healthz/live", "POST /v1/system/pick-folder", "GET /v1/devices", ""} {
		p := &probe{failWith: errors.New("must not be called")}

		rec := serve(p, pattern, "ghost", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
		if rec.Code != http.StatusAccepted {
			t.Errorf("%q: code %d, want the handler's", pattern, rec.Code)
		}
	}
}

func TestGate_ARefusalIsItsStatusAndNeverReachesTheHandler(t *testing.T) {
	t.Parallel()

	p := &probe{failWith: &scopegate.StatusError{Code: http.StatusNotFound, Err: errors.New("profile not found")}}

	rec := serve(p, "GET /v1/inbox", "ghost", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler ran") }))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", rec.Code)
	}

	p = &probe{failWith: errors.New("disk on fire")}

	if rec := serve(p, "GET /v1/inbox", "", http.NotFoundHandler()); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("an opener failure = %d, want 503", rec.Code)
	}
}

func TestGate_ABadProfileHeaderIs400BeforeAnything(t *testing.T) {
	t.Parallel()

	p := &probe{}

	for _, bad := range []string{"../x", "A B", "x/y"} {
		rec := serve(p, "GET /v1/inbox", bad, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler ran") }))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("header %q = %d, want 400", bad, rec.Code)
		}
	}

	if p.acquired.Load() != 0 {
		t.Fatal("a bad header opened a runtime")
	}
}

func TestGate_AnUnclassifiedRouteIsServedAsAProfileRoute(t *testing.T) {
	t.Parallel()

	p := &probe{}

	if rec := serve(p, "GET /v1/brand-new", "", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); rec.Code != http.StatusOK || p.acquired.Load() != 1 {
		t.Fatalf("code=%d acquired=%d: an unknown route must fail closed", rec.Code, p.acquired.Load())
	}
}

func TestClassOf_KnowsTheClassesAndPatternsAreSorted(t *testing.T) {
	t.Parallel()

	for pattern, want := range map[string]scopegate.Class{
		"GET /healthz/ready": scopegate.Public, "GET /v1/devices": scopegate.Instance, "POST /v1/system/pick-folder": scopegate.Host,
		"GET /v1/events": scopegate.Profile, "GET /v1/session": scopegate.Profile,
	} {
		if got, ok := scopegate.ClassOf(pattern); !ok || got != want {
			t.Errorf("%s = %v %v, want %v", pattern, got, ok, want)
		}
	}

	ps := scopegate.Patterns()
	for i := 1; i < len(ps); i++ {
		if ps[i-1] >= ps[i] {
			t.Fatalf("patterns not sorted at %d: %q %q", i, ps[i-1], ps[i])
		}
	}
}
