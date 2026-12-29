package tenancy_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func serve(t *testing.T, ctxScope *tenancy.Scope, header string, set bool) (*httptest.ResponseRecorder, tenancy.Scope, bool) {
	t.Helper()

	var (
		got tenancy.Scope
		ok  bool
	)

	h := tenancy.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, ok = tenancy.FromContext(r.Context())
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/world", nil)
	if set {
		req.Header.Set(tenancy.ProfileHeader, header)
	}

	if ctxScope != nil {
		req = req.WithContext(tenancy.WithScope(req.Context(), *ctxScope))
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec, got, ok
}

func TestMiddleware_NoHeaderIsTheDefaultProfile(t *testing.T) {
	t.Parallel()

	rec, got, ok := serve(t, nil, "", false)
	if rec.Code != http.StatusOK || !ok || got != tenancy.DefaultScope() {
		t.Fatalf("code %d scope %+v ok %v, want default scope", rec.Code, got, ok)
	}
}

func TestMiddleware_HeaderPicksTheProfile(t *testing.T) {
	t.Parallel()

	_, got, ok := serve(t, nil, romeCampaign, true)
	want := tenancy.Scope{User: tenancy.DefaultUser, Profile: romeCampaign}

	if !ok || got != want {
		t.Fatalf("scope %+v ok %v, want %+v", got, ok, want)
	}
}

func TestMiddleware_KeepsTheUserTheCredentialNamed(t *testing.T) {
	t.Parallel()

	_, got, _ := serve(t, &tenancy.Scope{User: annaName, Profile: "default"}, "work", true)
	want := tenancy.Scope{User: annaName, Profile: "work"}

	if got != want {
		t.Fatalf("scope %+v, want %+v", got, want)
	}
}

func TestMiddleware_EmptyHeaderIsTheDefaultProfile(t *testing.T) {
	t.Parallel()

	_, got, _ := serve(t, &tenancy.Scope{User: annaName, Profile: "default"}, "", true)
	if got.Profile != tenancy.DefaultProfile || got.User != annaName {
		t.Fatalf("scope %+v", got)
	}
}

func TestMiddleware_RejectsABadProfileName(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"..", "a/b", "Upper", "x y", "-lead"} {
		rec, _, ok := serve(t, nil, bad, true)
		if rec.Code != http.StatusBadRequest || ok {
			t.Errorf("header %q: code %d, handler reached %v; want 400 and no call", bad, rec.Code, ok)
		}
	}
}

func serveBound(t *testing.T, bound tenancy.Scope, header string) (*httptest.ResponseRecorder, tenancy.Scope, bool) {
	t.Helper()

	var (
		got tenancy.Scope
		ran bool
	)

	h := tenancy.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = tenancy.FromContext(r.Context())
		ran = true
	}))

	req := httptest.NewRequestWithContext(tenancy.WithBoundScope(t.Context(), bound), http.MethodGet, "/v1/world", nil)
	if header != "" {
		req.Header.Set(tenancy.ProfileHeader, header)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec, got, ran
}

// INK-69 H6: a header can repeat the profile a credential is bound to and never choose another.
func TestMiddleware_ABoundScopeCannotBeWidened(t *testing.T) {
	t.Parallel()

	bound := tenancy.Scope{User: "anna", Profile: "work"}

	for _, tc := range []struct {
		name, header string
		code         int
		want         tenancy.Scope
	}{
		{"no header is the bound profile", "", http.StatusOK, bound},
		{"the same profile", "work", http.StatusOK, bound},
		{"another profile", "private", http.StatusForbidden, tenancy.Scope{}},
		{"the default profile", tenancy.DefaultProfile, http.StatusForbidden, tenancy.Scope{}},
		{"not a slug", "../work", http.StatusBadRequest, tenancy.Scope{}},
	} {
		rec, got, ran := serveBound(t, bound, tc.header)
		if rec.Code != tc.code || got != tc.want || ran != (tc.code == http.StatusOK) {
			t.Errorf("%s: code %d scope %+v ran %v, want %d %+v", tc.name, rec.Code, got, ran, tc.code, tc.want)
		}
	}

	if !tenancy.IsBound(tenancy.WithBoundScope(t.Context(), bound)) || tenancy.IsBound(tenancy.WithScope(t.Context(), bound)) {
		t.Fatal("only WithBoundScope marks a scope as bound")
	}
}
