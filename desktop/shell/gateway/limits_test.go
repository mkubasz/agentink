package gateway_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
)

// connection remembers whether reads from the browser are limited in time.
type connection struct {
	*httptest.ResponseRecorder

	limited atomic.Bool
}

func (c *connection) SetReadDeadline(at time.Time) error {
	c.limited.Store(!at.IsZero())

	return nil
}

// TestGateway_AStrangerCannotHoldAConnection: until a request belongs to a session, or its sign-in
// form has arrived, reading it is limited in time. net/http reads what is left of a body before it
// answers, so the refusals need the limit as well. Afterwards nothing cuts a stream or a slow hub.
func TestGateway_AStrangerCannotHoldAConnection(t *testing.T) {
	t.Parallel()

	var now atomic.Pointer[connection]

	hub := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if now.Load().limited.Load() {
			t.Errorf("%s reached the hub with the limit still on", r.URL.Path)
		}
	}))
	t.Cleanup(hub.Close)

	h := newGateway(t, hub.URL, nil)
	ask := func(method, path, origin, body string, cookies ...*http.Cookie) *connection {
		c := &connection{ResponseRecorder: httptest.NewRecorder()}
		now.Store(c)

		r := httptest.NewRequestWithContext(t.Context(), method, "https://"+publicHost+path, strings.NewReader(body))
		r.Header.Set("Content-Type", formType)
		r.Header.Set("Origin", origin)

		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}

		h.ServeHTTP(c, r)

		return c
	}

	const own = "https://" + publicHost

	for name, c := range map[string]*connection{
		"no session":           ask(http.MethodGet, statusPath, own, "x"),
		"another site":         ask(http.MethodPost, loginPath, "https://evil.example", "x"),
		"a form over the size": ask(http.MethodPost, loginPath, own, tokenForm(strings.Repeat("a", 4<<10))),
		"the sign-in page":     ask(http.MethodGet, loginPath, own, "x"),
		"sign-out":             ask(http.MethodPost, logoutPath, own, "x"),
	} {
		if !c.limited.Load() {
			t.Errorf("%s: %d without a limit on the rest of the request", name, c.Code)
		}
	}

	in := ask(http.MethodPost, loginPath, own, tokenForm(goodToken))
	if in.Code != http.StatusSeeOther {
		t.Fatalf("sign-in = %d", in.Code)
	}

	if c := ask(http.MethodGet, statusPath, own, "", in.Result().Cookies()...); c.Code != http.StatusOK {
		t.Errorf("GET %s signed in = %d", statusPath, c.Code)
	}
}

// TestGateway_TheLifetimeCountsSleep: the monotonic clock stands still while a Mac sleeps, so 30
// days have to be days of the wall clock.
func TestGateway_TheLifetimeCountsSleep(t *testing.T) {
	t.Parallel()

	if end := gateway.SessionEnd(time.Now); strings.Contains(end.String(), " m=") {
		t.Errorf("a session ends at %s, a reading of the monotonic clock", end)
	}
}
