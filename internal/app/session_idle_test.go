package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func idleScope(profile string) tenancy.Scope {
	return tenancy.Scope{User: tenancy.DefaultUser, Profile: profile}
}

// idleHub is a bridged app with profiles alpha and beta and a client token bound to each.
func idleHub(t *testing.T) (a *App, dir string, tokens map[string]string) {
	t.Helper()

	dir = t.TempDir()

	a, err := New(config.Config{DataDir: dir, RenderOff: true, SessionBridge: "on"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	tokens = map[string]string{}

	for _, p := range []string{"alpha", "beta"} {
		if _, err := a.accounts.Create(tenancy.DefaultUser, p, ""); err != nil {
			t.Fatal(err)
		}

		body, _ := json.Marshal(api.AddDeviceRequest{Name: p + "-ipad", Kind: "client", Scope: &api.DeviceScope{Profile: p}})
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/devices", strings.NewReader(string(body))))

		var res api.AddDeviceResponse
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
			t.Fatalf("add device: %d %s", rec.Code, rec.Body.String())
		}

		tokens[p] = res.Token
	}

	return a, dir, tokens
}

// openChannel dials the channel with the profile's token and completes the hello.
func openChannel(t *testing.T, srv *httptest.Server, token, profile string) *websocket.Conn {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	hdr := http.Header{"Authorization": {"Bearer " + token}}

	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v1/session", &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: []string{session.Subprotocol}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial %s: %v", profile, err)
	}

	t.Cleanup(func() { _ = c.CloseNow() })

	hello := `{"type":"hello","version":1,"profile":"` + profile + `","client":{"kind":"client","name":"iPad","device_id":"d-` + profile + `"}}`
	if err := c.Write(ctx, websocket.MessageText, []byte(hello)); err != nil {
		t.Fatal(err)
	}

	_, data, err := c.Read(ctx)
	if err != nil || !strings.Contains(string(data), `"welcome"`) {
		t.Fatalf("welcome for %s = %s, %v", profile, data, err)
	}

	return c
}

func feedOpen(a *App, profile string) bool {
	_, ok := a.feeds.Load(idleScope(profile))

	return ok
}

func logHas(t *testing.T, dir, profile, want string) bool {
	t.Helper()

	b, err := os.ReadFile(filepath.Join(dir, "users", "owner", "profiles", profile, "session", "events.jsonl")) //nolint:gosec // a temp dir of the test

	return err == nil && strings.Contains(string(b), want)
}

// The H3 invariant, for the channel: a profile with an open channel socket is never idle-closed,
// while a profile with none is; and the closed profile's feed goes on from its durable cursor when
// it opens again (INK-69 H7).
func TestSessionIdle_AProfileWithAnOpenChannelStaysAndAClosedOneCatchesUp(t *testing.T) {
	t.Parallel()

	a, dir, tokens := idleHub(t)
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	// Both profiles get a channel, then alpha's socket goes away.
	openChannel(t, srv, tokens["beta"], "beta")
	alpha := openChannel(t, srv, tokens["alpha"], "alpha")

	if !feedOpen(a, "alpha") || !feedOpen(a, "beta") {
		t.Fatal("a profile with a channel is not open")
	}

	if err := alpha.Close(websocket.StatusNormalClosure, "bye"); err != nil {
		t.Logf("close: %v", err)
	}

	// Let the hub notice that the socket is gone: sweep until alpha (no socket) is closed.
	deadline := time.Now().Add(20 * time.Second)

	for feedOpen(a, "alpha") && time.Now().Before(deadline) {
		_, _ = a.closeIdleSessions(0)
		_, _ = a.runtimes.CloseIdle(0)

		time.Sleep(20 * time.Millisecond)
	}

	if feedOpen(a, "alpha") {
		t.Fatal("alpha has no socket and nothing else uses it: it should be closed")
	}

	if !feedOpen(a, "beta") {
		t.Fatal("beta has an open channel socket and was closed")
	}

	// An idle sweep again, with the socket still open: beta stays.
	_, _ = a.closeIdleSessions(0)

	if n, _ := a.runtimes.CloseIdle(0); n != 0 || !feedOpen(a, "beta") {
		t.Fatalf("a second sweep closed %d profile(s); beta must stay while its socket is open", n)
	}

	announcesAfterReopen(t, a, dir)
}

// announcesAfterReopen asks a question in the closed profile alpha (which reopens it) and waits for
// the feed to announce it from the durable cursor, without any socket.
func announcesAfterReopen(t *testing.T, a *App, dir string) {
	t.Helper()

	q := json.RawMessage(`{"kind":"decision","title":"after reopen","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)
	proj := api.RegisterProjectRequest{Slug: "late", Name: "Late", Path: t.TempDir()}

	rec := httptest.NewRecorder()
	reg, _ := json.Marshal(proj)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1/v1/projects", strings.NewReader(string(reg)))
	req.Header.Set(tenancy.ProfileHeader, "alpha")
	req.Header.Set("Content-Type", "application/json")
	a.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("register after reopen: %d %s", rec.Code, rec.Body.String())
	}

	ask, _ := json.Marshal(api.AskRequest{Project: "late", Question: q})
	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1/v1/questions", strings.NewReader(string(ask)))
	req.Header.Set(tenancy.ProfileHeader, "alpha")
	req.Header.Set("Content-Type", "application/json")
	a.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("ask after reopen: %d %s", rec.Code, rec.Body.String())
	}

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) && !logHas(t, dir, "alpha", "question_asked") {
		time.Sleep(20 * time.Millisecond)
	}

	if !logHas(t, dir, "alpha", "question_asked") {
		t.Fatal("the reopened profile did not announce its question: the feed did not catch up")
	}
}

// A8: releasing a channel's background profile hold during closeIdleSessions must not refresh
// lastUsed, so a single sweep pass closes both the idle channel and the idle profile runtime.
func TestSessionIdle_ClosingIdleSessionReapsProfileInSameSweepPass(t *testing.T) {
	t.Parallel()

	const idle = 150 * time.Millisecond

	a, _, tokens := idleHub(t)
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	// Drain any startup session runtime for the default profile so closedSessions == 1
	// below unambiguously proves alpha's session closed.
	_, _ = a.closeIdleSessions(0)

	alpha := openChannel(t, srv, tokens["alpha"], "alpha")
	if !feedOpen(a, "alpha") {
		t.Fatal("alpha profile is not open")
	}

	if err := alpha.Close(websocket.StatusNormalClosure, "bye"); err != nil {
		t.Logf("close: %v", err)
	}

	// Wait until the session hub observes the closed socket and closes alpha's idle session runtime.
	deadline := time.Now().Add(10 * time.Second)
	closedSessions := 0

	for closedSessions == 0 && time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)

		var err error

		closedSessions, err = a.closeIdleSessions(idle)
		if err != nil {
			t.Fatalf("closeIdleSessions: %v", err)
		}
	}

	if closedSessions != 1 {
		t.Fatalf("closedSessions = %d, want 1", closedSessions)
	}

	// Immediately in the same sweep pass, CloseIdle(idle) must reap the profile runtime too.
	closedProfiles, err := a.runtimes.CloseIdle(idle)
	if err != nil {
		t.Fatalf("CloseIdle: %v", err)
	}

	if closedProfiles != 1 || feedOpen(a, "alpha") {
		t.Fatalf("CloseIdle(%v) closed %d profile(s), feedOpen=%v; want 1 closed in same pass", idle, closedProfiles, feedOpen(a, "alpha"))
	}
}
