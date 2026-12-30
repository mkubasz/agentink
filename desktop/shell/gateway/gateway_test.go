package gateway_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
)

const (
	publicHost = "panel.example"
	goodToken  = "good-token-0123456789"
	loginPath  = "/login"
	logoutPath = "/logout"
	statusPath = "/v1/status"

	signInHeader = "X-AgentInk-Sign-In"
	formType     = "application/x-www-form-urlencoded"
	refusalSize  = 1 << 20
)

func newGateway(t *testing.T, hubURL string, tune func(*gateway.Options)) http.Handler {
	t.Helper()

	o := gateway.Options{HubURL: hubURL, PublicHost: publicHost, Fonts: fstest.MapFS{}}
	if tune != nil {
		tune(&o)
	}

	h, err := gateway.Handler(o)
	if err != nil {
		t.Fatal(err)
	}

	return h
}

// fakeHub accepts goodToken while revoked is false and records what it was sent. Its event stream
// says hello and stays open until the caller leaves; a revoked token does not end it, unlike the hub's.
func fakeHub(t *testing.T) (hubURL string, revoked *atomic.Bool, last *atomic.Pointer[http.Request]) {
	t.Helper()

	revoked, last = &atomic.Bool{}, &atomic.Pointer[http.Request]{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.Store(r)

		if revoked.Load() || r.Header.Get("Authorization") != "Bearer "+goodToken {
			// Too long to have arrived whole with its header.
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(make([]byte, refusalSize))

			return
		}

		if r.URL.Path == eventsPath {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(": hello\n\n"))
			_ = http.NewResponseController(w).Flush()

			<-r.Context().Done()

			return
		}

		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte(`{"version":"fake"}`))
	}))
	t.Cleanup(srv.Close)

	return srv.URL, revoked, last
}

func tokenForm(token string) string { return url.Values{"token": {token}}.Encode() }

type call struct {
	method, path, body, contentType, host, origin string
	cookie                                        *http.Cookie
}

func do(t *testing.T, h http.Handler, c call) *httptest.ResponseRecorder {
	t.Helper()

	if c.method == "" {
		c.method = http.MethodGet
	}

	if c.host == "" {
		c.host = publicHost
	}

	r := httptest.NewRequestWithContext(t.Context(), c.method, "https://"+c.host+c.path, strings.NewReader(c.body))
	if c.contentType != "" {
		r.Header.Set("Content-Type", c.contentType)
	}

	if c.origin != "" {
		r.Header.Set("Origin", c.origin)
	}

	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	return rec
}

func signIn(t *testing.T, h http.Handler, token string) *httptest.ResponseRecorder {
	t.Helper()

	return do(t, h, call{
		method: http.MethodPost, path: loginPath, origin: "https://" + publicHost,
		contentType: formType, body: tokenForm(token),
	})
}

func mustSignIn(t *testing.T, h http.Handler, token string) *http.Cookie {
	t.Helper()

	rec := signIn(t, h, token)
	if rec.Code != http.StatusSeeOther || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Body.String())
	}

	return rec.Result().Cookies()[0]
}

func TestGateway_WithoutASessionOnlyTheSignInPageIsServed(t *testing.T) {
	t.Parallel()

	hub, _, last := fakeHub(t)
	h := newGateway(t, hub, nil)

	if rec := do(t, h, call{path: "/"}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != loginPath {
		t.Errorf("GET / = %d %q, want a redirect to /login", rec.Code, rec.Header().Get("Location"))
	}

	for _, path := range []string{statusPath, eventsPath, "/healthz/live", "/assets/app.js", "/nope"} {
		// The header is how the panel knows where to send the person.
		if rec := do(t, h, call{path: path}); rec.Code != http.StatusUnauthorized || rec.Header().Get(signInHeader) != loginPath {
			t.Errorf("GET %s = %d, %s %q, want 401 and /login", path, rec.Code, signInHeader, rec.Header().Get(signInHeader))
		}
	}

	forged := &http.Cookie{Name: "__Host-agentink", Value: "made-up"} //nolint:gosec // a request cookie has no attributes
	if rec := do(t, h, call{path: statusPath, cookie: forged}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a made-up session id = %d, want 401", rec.Code)
	}

	if last.Load() != nil {
		t.Error("a request without a session reached the hub")
	}

	if rec := do(t, h, call{path: loginPath}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="token"`) {
		t.Errorf("GET /login = %d", rec.Code)
	}
}

func TestGateway_SignInOpensThePanelAndHidesTheToken(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer

	hub, _, last := fakeHub(t)
	h := newGateway(t, hub, func(o *gateway.Options) { o.Logger = slog.New(slog.NewTextHandler(&logs, nil)) })

	rec := signIn(t, h, goodToken)
	c := mustSignIn(t, h, goodToken)

	if want := "; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax"; !strings.HasSuffix(rec.Header().Get("Set-Cookie"), want) {
		t.Errorf("cookie is not locked down: want %q", want)
	}

	if strings.Contains(c.Value, goodToken) || strings.Contains(rec.Body.String()+rec.Header().Get("Location"), goodToken) {
		t.Error("the token is in the sign-in answer")
	}

	page := do(t, h, call{path: "/", cookie: c})
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "/assets/app.js") {
		t.Errorf("GET / signed in = %d", page.Code)
	}

	status := do(t, h, call{path: statusPath, cookie: c})
	if status.Code != http.StatusOK || status.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("GET /v1/status = %d, Cache-Control %q", status.Code, status.Header().Get("Cache-Control"))
	}

	if last.Load().Header.Get("Cookie") != "" {
		t.Error("the session cookie was sent to the hub")
	}

	if strings.Contains(logs.String(), goodToken) {
		t.Error("the token is in the log")
	}
}

func TestGateway_RefusesABadToken(t *testing.T) {
	t.Parallel()

	hub, _, _ := fakeHub(t)
	h := newGateway(t, hub, nil)

	for token, want := range map[string]int{
		"wrong": http.StatusUnauthorized, "": http.StatusBadRequest, " ": http.StatusBadRequest,
		strings.Repeat("a", 4<<10): http.StatusBadRequest, // over the limit of the form, so it is not read whole
	} {
		rec := signIn(t, h, token)
		if rec.Code != want || len(rec.Result().Cookies()) != 0 {
			t.Errorf("token %.20q = %d with %d cookies, want %d with none", token, rec.Code, len(rec.Result().Cookies()), want)
		}
	}

	inURL := do(t, h, call{
		method: http.MethodPost, path: "/login?token=" + goodToken, origin: "https://" + publicHost,
		contentType: formType,
	})
	if inURL.Code != http.StatusBadRequest {
		t.Errorf("a token in the URL = %d, want 400", inURL.Code)
	}
}

func TestGateway_RefusesOtherHostsAndOrigins(t *testing.T) {
	t.Parallel()

	hub, _, _ := fakeHub(t)
	h := newGateway(t, hub, nil)
	c := mustSignIn(t, h, goodToken)

	for name, bad := range map[string]call{
		"page on another host":    {path: "/", host: "evil.example", cookie: c},
		"login on another host":   {path: loginPath, host: "evil.example"},
		"login from another site": {method: http.MethodPost, path: loginPath, origin: "https://evil.example", body: "token=" + goodToken, contentType: formType},
		"API from another site":   {method: http.MethodPost, path: "/v1/x", origin: "https://evil.example", body: "{}", contentType: "application/json", cookie: c},
	} {
		if rec := do(t, h, bad); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", name, rec.Code)
		}
	}
}

func TestGateway_ASessionEnds(t *testing.T) {
	t.Parallel()

	t.Run("sign-out", func(t *testing.T) {
		t.Parallel()

		hub, _, _ := fakeHub(t)
		h := newGateway(t, hub, nil)
		c := mustSignIn(t, h, goodToken)

		do(t, h, call{method: http.MethodPost, path: logoutPath, origin: "https://" + publicHost, cookie: c})
		wantSignedOut(t, h, c)
	})

	t.Run("revoked token", func(t *testing.T) {
		t.Parallel()

		hub, revoked, _ := fakeHub(t)
		h := newGateway(t, hub, nil)
		c := mustSignIn(t, h, goodToken)

		revoked.Store(true)

		if rec := do(t, h, call{path: statusPath, cookie: c}); rec.Code != http.StatusUnauthorized {
			t.Errorf("after revocation = %d, want 401", rec.Code)
		}

		wantSignedOut(t, h, c)
	})

	t.Run("lifetime", func(t *testing.T) {
		t.Parallel()

		var offset atomic.Int64

		hub, _, _ := fakeHub(t)
		start := time.Now()
		h := newGateway(t, hub, func(o *gateway.Options) {
			o.Now = func() time.Time { return start.Add(time.Duration(offset.Load())) }
		})
		c := mustSignIn(t, h, goodToken)

		offset.Store(int64(31 * 24 * time.Hour))
		wantSignedOut(t, h, c)
	})
}

func wantSignedOut(t *testing.T, h http.Handler, c *http.Cookie) {
	t.Helper()

	if rec := do(t, h, call{path: "/", cookie: c}); rec.Code != http.StatusSeeOther {
		t.Errorf("GET / with the ended session = %d, want 303", rec.Code)
	}
}

func TestGateway_SaysWhenTheHubIsAway(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	if err := gateway.CheckHub(t.Context(), srv.URL); !errors.Is(err, gateway.ErrHubAway) {
		t.Errorf("CheckHub = %v, want ErrHubAway", err)
	}

	rec := signIn(t, newGateway(t, srv.URL, nil), goodToken)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "--remote-listen") {
		t.Errorf("sign-in without a hub = %d", rec.Code)
	}
}
