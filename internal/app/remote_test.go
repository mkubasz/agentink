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

// Q5 A (ADR 0076): RemoteHandler (Bearer client token) refuses all host-FS,
// transform, agent check/review POST, owner-only pass, judge-order write, and
// Orders improvement routes with 403 Forbidden, even under HTTPTrustProxy,
// while ShellHandler (web.sock) lets them past the launch guard and read-only
// check/review routes remain readable remotely.
func TestRemoteHandler_BlocksHostFSRoutes(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{HTTPTrustProxy: true, HTTPAllowAny: true, HTTPAllowedHosts: []string{"hub.example"}})
	remote := a.RemoteHandler()
	shell := a.ShellHandler()

	const improveSettings = "/v1/improve/settings"

	blocked := []struct{ method, path, body string }{
		// Existing host-FS and transform routes (A2).
		{http.MethodPost, pathProjects, `{"slug":"x","path":"/tmp/x"}`},
		{http.MethodPost, "/v1/workflows/transform-prompt", `{}`},
		{http.MethodPost, "/v1/projects/x/specs", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/move", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/log", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/level", `{}`},
		{http.MethodPost, "/v1/workspace/refresh", `{}`},
		// Agent-facing check & review POST routes (INK-2).
		{http.MethodPost, "/v1/projects/x/specs/INK-1/checks/G1/results", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/checks/G1/waiver", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/checks/plan", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/checks/ready", `{}`},
		{http.MethodPost, "/v1/projects/x/specs/INK-1/review-rounds", `{}`},
		// Owner-only pass & Orders improvement routes.
		{http.MethodPost, "/v1/projects/x/specs/INK-1/checks/G1/pass", `{}`},
		{http.MethodGet, improveSettings, ""},
		{http.MethodPut, improveSettings, `{}`},
		{http.MethodGet, "/v1/improve/preview", ""},
		{http.MethodGet, "/v1/improve/runs", ""},
		{http.MethodPost, "/v1/improve/runs", `{}`},
		{http.MethodGet, "/v1/improve/runs/r1", ""},
		{http.MethodPost, "/v1/improve/runs/r1/stop", `{}`},
		{http.MethodPost, "/v1/improve/runs/r1/proposals/1/accept", `{}`},
		{http.MethodPost, "/v1/improve/runs/r1/proposals/1/reject", `{}`},
		// Judge order writes.
		{http.MethodPut, "/v1/orders/ord-improve-judge", `{}`},
		{http.MethodDelete, "/v1/orders/ord-improve-judge", ""},
	}

	for _, tc := range blocked {
		if rec := remoteDo(t, remote, tc.method, tc.path, token, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("RemoteHandler %s %s = %d, want 403 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}

		req := httptest.NewRequestWithContext(t.Context(), tc.method, "http://unix"+tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}

		rec := httptest.NewRecorder()
		shell.ServeHTTP(rec, req)

		if rec.Code == http.StatusForbidden {
			t.Errorf("ShellHandler %s %s = 403, want allowed past launchGuard (%s)", tc.method, tc.path, rec.Body.String())
		}
	}

	// Read-only check and review-report routes remain reachable remotely (not 403).
	for _, path := range []string{"/v1/projects/x/specs/INK-1/checks", "/v1/projects/x/specs/INK-1/review-report"} {
		if rec := remoteDo(t, remote, http.MethodGet, path, token, ""); rec.Code == http.StatusForbidden {
			t.Errorf("RemoteHandler GET %s = 403, read route must remain allowed", path)
		}
	}
}

// TestApp_RemoteStatusSaysLaunchIsOff: the remote listener refuses a launch, so a remote panel must
// not offer one.
func TestApp_RemoteStatusSaysLaunchIsOff(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{EnableAgentLaunch: true})

	local := httptest.NewRecorder()
	a.Handler().ServeHTTP(local, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://unix/v1/status", http.NoBody))

	for name, tc := range map[string]struct {
		rec  *httptest.ResponseRecorder
		want bool
	}{
		"local":  {local, true},
		"remote": {remoteDo(t, a.RemoteHandler(), http.MethodGet, "/v1/status", token, ""), false},
	} {
		var status api.Status
		if err := json.Unmarshal(tc.rec.Body.Bytes(), &status); err != nil || status.AgentLaunchEnabled != tc.want {
			t.Errorf("%s status: agent_launch_enabled = %t (%v), want %t", name, status.AgentLaunchEnabled, err, tc.want)
		}
	}
}
