package mcpdev

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const hubCSP = "default-src 'self'; connect-src 'self'; frame-ancestors 'none'"

func TestWithMCPConnectAddsOnlyTheMCPOrigin(t *testing.T) {
	t.Parallel()

	got := withMCPConnect(hubCSP, "http://127.0.0.1:9099")

	want := "default-src 'self'; connect-src 'self' http://127.0.0.1:9099; frame-ancestors 'none'"
	if got != want {
		t.Fatalf("csp = %q, want %q", got, want)
	}

	if got := withMCPConnect("default-src 'none'", "http://127.0.0.1:9099"); got != "default-src 'none'" {
		t.Fatalf("a policy without connect-src changed: %q", got)
	}

	if got := withMCPConnect("connect-src 'self'", "http://127.0.0.1:9099"); got != "connect-src 'self' http://127.0.0.1:9099" {
		t.Fatalf("single directive: %q", got)
	}

	if got := withMCPConnect("connect-src https://x", "http://127.0.0.1:9099"); got != "connect-src https://x" {
		t.Fatalf("only 'self' policies are widened: %q", got)
	}
}

func TestPanelProxyForwardsAndWidensTheCSP(t *testing.T) {
	t.Parallel()

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", hubCSP)
		_, _ = w.Write([]byte("panel:" + r.URL.Path)) //nolint:gosec // test server echoing a path, not HTML
	}))
	defer hub.Close()

	p, err := NewPanelProxy(hub.URL+"/", "http://127.0.0.1:9099")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = p.Close() })

	if !strings.HasPrefix(p.URL(), "http://127.0.0.1:") || p.URL() == hub.URL+"/" {
		t.Fatalf("proxy url = %q", p.URL())
	}

	header, body, err := fetch(t, p.URL()+"assets/app.js")
	if err != nil {
		t.Fatal(err)
	}

	if body != "panel:/assets/app.js" {
		t.Fatalf("body = %q", body)
	}

	if csp := header.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' http://127.0.0.1:9099") {
		t.Fatalf("csp = %q", csp)
	}
}

func TestPanelProxyKeepsTheHubUntouched(t *testing.T) {
	t.Parallel()

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", hubCSP)
	}))
	defer hub.Close()

	header, _, err := fetch(t, hub.URL)
	if err != nil {
		t.Fatal(err)
	}

	if got := header.Get("Content-Security-Policy"); got != hubCSP {
		t.Fatalf("the hub's own policy must not change: %q", got)
	}
}

func TestPanelProxyRejectsABadHubURL(t *testing.T) {
	t.Parallel()

	if _, err := NewPanelProxy("://nope", "http://127.0.0.1:9099"); err == nil {
		t.Fatal("expected an error")
	}
}

// fetch GETs url and returns the response headers and body.
func fetch(t *testing.T, url string) (http.Header, string, error) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}

	defer func() { _ = resp.Body.Close() }()

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}

	return resp.Header, string(b), nil
}
