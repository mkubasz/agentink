package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const devicesPath = "/v1/devices"

// remoteHub is a hub with one client device; token is its bearer token.
func remoteHub(t *testing.T, cfg config.Config) (a *app.App, token string) {
	t.Helper()

	cfg.DataDir = t.TempDir()
	cfg.RenderOff = true

	a, err := app.New(cfg, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	body, _ := json.Marshal(api.AddDeviceRequest{Name: "ipad", Kind: kindClient})
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/devices", bytes.NewReader(body)))

	var res api.AddDeviceResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.Token == "" {
		t.Fatalf("add client device: %d %s", rec.Code, rec.Body.String())
	}

	return a, res.Token
}

func remoteDo(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), method, "https://hub.example"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:44444" // a reverse proxy on the same host
	r.Header.Set("Content-Type", "application/json")

	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	return rec
}

func TestApp_RemoteHandlerNeedsAClientToken(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	h := a.RemoteHandler()

	// Every route, health included, refuses a request without a token, loopback peer or not.
	for _, path := range []string{"/v1/status", "/healthz/live", "/v1/events", devicesPath} {
		if rec := remoteDo(t, h, http.MethodGet, path, "", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without token = %d", path, rec.Code)
		}
	}

	if rec := remoteDo(t, h, http.MethodGet, "/v1/status", token, ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/status with token = %d: %s", rec.Code, rec.Body.String())
	}

	// A valid client token still gets only the restricted route set: no device management.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/devices"},
		{http.MethodPost, "/v1/devices"},
		{http.MethodDelete, "/v1/devices/ipad"},
	} {
		if rec := remoteDo(t, h, tc.method, tc.path, token, "{}"); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s with token = %d, want 404 or 405", tc.method, tc.path, rec.Code)
		}
	}
}

func TestApp_RemoteHandlerRefusesLaunchRoutesEvenUnderTrustProxy(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{HTTPTrustProxy: true, HTTPAllowAny: true, HTTPAllowedHosts: []string{"hub.example"}})

	rec := remoteDo(t, a.RemoteHandler(), http.MethodPost, "/v1/orders", token, `{"name":"x","prompt":"x"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /v1/orders over the remote listener = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestApp_RevokingAClientEndsItsStreamAndRefusesItsToken(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	h := a.RemoteHandler()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	r := httptest.NewRequestWithContext(ctx, http.MethodGet, "https://hub.example/v1/events", http.NoBody)
	r.Header.Set("Authorization", "Bearer "+token)

	done := make(chan struct{})
	rec := httptest.NewRecorder()

	go func() {
		defer close(done)

		h.ServeHTTP(rec, r)
	}()

	time.Sleep(200 * time.Millisecond) // the stream is open

	var seen []string

	stop := a.OnDeviceRevoked(func(name string) { seen = append(seen, name) })
	defer stop()

	del := httptest.NewRecorder()
	a.Handler().ServeHTTP(del, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "http://unix/v1/devices/ipad", http.NoBody))

	if del.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", del.Code)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the event stream outlived the revocation")
	}

	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("the stream never opened: %d %v", rec.Code, rec.Header())
	}

	if len(seen) != 1 || seen[0] != "ipad" {
		t.Fatalf("revocation hook saw %v", seen)
	}

	if rec := remoteDo(t, h, http.MethodGet, "/v1/status", token, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d", rec.Code)
	}
}

func TestApp_ActiveClientTokensCountsOnlyLiveClients(t *testing.T) {
	t.Parallel()

	a, _ := remoteHub(t, config.Config{})

	if n := a.ActiveClientTokens(); n != 1 {
		t.Fatalf("active = %d", n)
	}

	del := httptest.NewRecorder()
	a.Handler().ServeHTTP(del, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "http://unix/v1/devices/ipad", http.NoBody))

	if n := a.ActiveClientTokens(); n != 0 {
		t.Fatalf("active after revoke = %d", n)
	}
}
