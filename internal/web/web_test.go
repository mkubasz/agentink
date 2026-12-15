package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mkubasz/agentink/internal/web"
)

func TestWebHandler_ServesPanelAssetsAndInjectedFonts(t *testing.T) {
	t.Parallel()

	fakeFonts := fstest.MapFS{
		"Vollkorn-Variable.ttf": {Data: []byte("fake-vollkorn-bytes")},
		"Nunito-Variable.ttf":   {Data: []byte("fake-nunito-bytes")},
	}
	h := web.New(fakeFonts)

	// Index HTML
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}

	body := rec.Body.String()
	for _, want := range []string{`name="color-scheme" content="light"`, `/assets/theme-init.js`, `/assets/styles.css`, `/assets/app.js`, `id="theme-toggle"`, `id="question-dialog"`, `id="spec-dialog"`} {
		if !strings.Contains(body, want) {
			t.Errorf("index.html missing %q", want)
		}
	}

	if strings.Index(body, `/assets/theme-init.js`) > strings.Index(body, `/assets/styles.css`) {
		t.Errorf("theme-init.js must load before styles.css to prevent FOUC")
	}

	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("missing strict CSP header: %q", csp)
	}

	// CSS and JS assets
	for _, tc := range []struct {
		path string
		mime string
	}{
		{"/assets/styles.css", "text/css"},
		{"/assets/theme-init.js", "javascript"},
		{"/assets/app.js", "javascript"},
		{"/fonts/Vollkorn-Variable.ttf", "font/ttf"},
		{"/fonts/Nunito-Variable.ttf", "font/ttf"},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequestWithContext(context.Background(), http.MethodGet, tc.path, nil))

		if r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Type"), tc.mime) {
			t.Errorf("GET %s = %d CT=%q, want 200 with %q", tc.path, r.Code, r.Header().Get("Content-Type"), tc.mime)
		}
	}

	// Unknown path -> 404
	r404 := httptest.NewRecorder()
	h.ServeHTTP(r404, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/nope.js", nil))

	if r404.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/nope.js = %d, want 404", r404.Code)
	}
}
