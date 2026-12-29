package app_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func scopedGet(t *testing.T, h http.Handler, path, profile string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1"+path, http.NoBody)
	if profile != "" {
		req.Header.Set(tenancy.ProfileHeader, profile)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// H4, Q9 = A: a request that names a profile that does not exist is a 404 and creates nothing, on
// every listener; instance, host and public routes do not care about the profile; a malformed
// name is a 400; no header is the default profile.
func TestScope_AProfileRouteNeedsAnExistingProfileAndCreatesNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dir}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	ghostDir := filepath.Join(dir, "users", "owner", "profiles", "ghost")

	for name, h := range map[string]http.Handler{"socket": a.Handler(), "web": a.WebHandler(), "shell": a.ShellHandler()} {
		if rec := scopedGet(t, h, "/v1/projects", "ghost"); rec.Code != http.StatusNotFound {
			t.Errorf("%s: GET /v1/projects as ghost = %d, want 404: %s", name, rec.Code, rec.Body.String())
		}

		if rec := scopedGet(t, h, "/v1/projects", "../x"); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: a malformed profile = %d, want 400", name, rec.Code)
		}
	}

	if _, err := os.Stat(ghostDir); err == nil {
		t.Fatalf("a request for a missing profile created %s", ghostDir)
	}

	h := a.Handler()

	for _, ok := range []struct{ path, profile string }{
		{"/v1/projects", ""},
		{"/v1/projects", "default"},
		{"/v1/status", ""},
		{devicesPath, profGhost},
		{"/healthz/live", "ghost"},
		{"/v1/village-styles", "ghost"},
	} {
		if rec := scopedGet(t, h, ok.path, ok.profile); rec.Code != http.StatusOK {
			t.Errorf("GET %s as %q = %d, want 200: %s", ok.path, ok.profile, rec.Code, rec.Body.String())
		}
	}
}
