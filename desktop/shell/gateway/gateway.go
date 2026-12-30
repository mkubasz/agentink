// Package gateway is the browser gateway for tablets (INK-75, ADR 0079): it serves the shared UI
// behind a sign-in page and proxies the hub API to the hub's remote listener, adding the client
// token there. The browser holds a random session id only; the token never reaches JavaScript.
package gateway

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mkubasz/agentink/desktop/ui"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	cookieName      = "__Host-agentink"
	loginPath       = "/login"
	loginCSP        = "default-src 'none'; style-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	maxLoginBody    = 4 << 10
	maxTokenChecks  = 4
	maxVisitor      = 64
	uncheckedText   = "This address opens only after the check in front of it. The reason is in the terminal of agentink-web."
	headerCacheCtrl = "Cache-Control"
	headerSignIn    = "X-AgentInk-Sign-In" // on a 401: where the panel sends the person (ADR 0079, point 3)
)

// hubCheckTimeout bounds the one request that checks a token at sign-in, and the wait for its turn.
var hubCheckTimeout = 10 * time.Second

// arrivalTimeout bounds how long a request may take to arrive while nobody has signed in with it.
var arrivalTimeout = 10 * time.Second

// Errors of CheckHub.
var (
	ErrHubAway     = errors.New("gateway: nothing answers at the hub's remote listener; start agentinkd with --remote-listen")
	ErrHubNotGated = errors.New("gateway: this address answers without a token, so it is not the hub's remote listener")
)

var (
	errSignIn         = errors.New("sign in first")
	errHubUnreachable = errors.New("the hub is not reachable")
	errTokenRefused   = errors.New("gateway: the hub refused the token")
	errNotCarried     = errors.New("the browser gateway does not carry this route")
)

//go:embed login.html
var loginHTML string

//go:embed login.css
var loginCSS []byte

// Options configures the gateway.
type Options struct {
	// HubURL is the base URL of the hub's remote listener (agentinkd --remote-listen).
	HubURL string
	// PublicHost is the host name the tunnel publishes; loopback names are always accepted.
	PublicHost string
	// RequireHeader is the header that the vendor's own check of the visitor adds. A request without it
	// is refused; empty means no check, which only this package's tests use.
	RequireHeader string
	// UI overrides the embedded UI assets; Fonts is served under /fonts/.
	UI, Fonts fs.FS
	// Logger gets access, sign-ins, panics and failures to reach the hub; never a token.
	Logger *slog.Logger
	// Now is the clock of the session lifetime (default time.Now).
	Now func() time.Time

	// after starts the expiry timer of a session; tests only, nil is time.AfterFunc.
	after func(time.Duration, func()) (stop func() bool)
}

// CheckHub makes sure hubURL is the remote listener, which refuses a request without a token. The
// hub's local web API would treat every tablet as the owner at the keyboard and let it start agents.
func CheckHub(ctx context.Context, hubURL string) error {
	ctx, cancel := context.WithTimeout(ctx, hubCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(hubURL, "/")+"/v1/status", nil)
	if err != nil {
		return fmt.Errorf("gateway: check hub: %w", err)
	}

	res, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHubAway, err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("WWW-Authenticate") != "Bearer" {
		return fmt.Errorf("%w: %s answered %d", ErrHubNotGated, hubURL, res.StatusCode)
	}

	return nil
}

type gateway struct {
	hub       *url.URL
	transport *http.Transport
	sessions  *sessions
	checks    chan struct{} // bounds the token checks that run at once
	page      *template.Template
	logger    *slog.Logger
}

type sessionKey struct{}

// signedIn is the session of a request; leave takes the request off the session's list, and ended
// says that the session ended first and cancelled the request.
type signedIn struct {
	id, token string
	leave     func()
	ended     *atomic.Bool
}

// Handler returns the gateway's HTTP handler.
func Handler(o Options) (http.Handler, error) {
	hub, err := url.Parse(o.HubURL)
	if err != nil || (hub.Scheme != "http" && hub.Scheme != "https") || hub.Host == "" {
		return nil, fmt.Errorf("gateway: invalid hub URL %q", o.HubURL)
	}

	page, err := template.New("login").Parse(loginHTML)
	if err != nil {
		return nil, fmt.Errorf("gateway: sign-in page: %w", err)
	}

	if o.Now == nil {
		o.Now = time.Now
	}

	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}

	g := &gateway{
		hub: &url.URL{Scheme: hub.Scheme, Host: hub.Host},
		transport: &http.Transport{
			DialContext:     (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			MaxIdleConns:    16,
			IdleConnTimeout: 30 * time.Second,
		},
		sessions: newSessions(o.Now),
		checks:   make(chan struct{}, maxTokenChecks),
		page:     page,
		logger:   o.Logger,
	}

	if o.after != nil {
		g.sessions.after = o.after
	}

	hosts := []string{o.PublicHost}
	proxy := g.proxy()

	inside := http.NewServeMux()
	inside.Handle("/v1/", proxy)
	// The device channel would upgrade without an Origin, and the panel does not use it.
	inside.HandleFunc("/v1/session", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteError(w, http.StatusNotFound, errNotCarried)
	})
	inside.Handle("/healthz/", proxy)
	inside.Handle("/", ui.NewWithAssets(o.UI, o.Fonts))

	form := func(h http.HandlerFunc) http.Handler { return httpapi.SameOriginGuard(hosts, h) }

	mux := http.NewServeMux()
	mux.Handle("GET "+loginPath, form(g.showLogin))
	mux.Handle("POST "+loginPath, form(g.login))
	mux.Handle("POST /logout", form(g.logout))
	mux.Handle("GET /login.css", form(serveCSS))
	mux.Handle("/", httpapi.HostGuard(hosts, g.requireSession(inside)))

	return httpapi.RecoverPanic(o.Logger, httpapi.LogAccess(o.Logger, limitArrival(g.requireHeader(o.RequireHeader, mux)))), nil
}

// requireHeader refuses what the vendor did not check, the sign-in page included. It looks for the
// header, not at its value: this catches a check that was forgotten or removed (ADR 0079, point 9).
func (g *gateway) requireHeader(name string, next http.Handler) http.Handler {
	if name == "" {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(name) != "" {
			next.ServeHTTP(w, r)

			return
		}

		// A stranger reads the answer, so only the log names the header.
		g.logger.Warn("gateway: refused a request without the header of the visitor's check", "header", name, "visitor", visitor(r))
		w.Header().Set(headerCacheCtrl, "no-store")
		http.Error(w, uncheckedText, http.StatusForbidden)
	})
}

// limitArrival keeps a stranger from holding a connection with a request that never arrives whole:
// net/http reads what is left of a body even before a refusal goes out. A session and a sign-in
// form that has arrived lift the limit with arrived.
func limitArrival(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(arrivalTimeout)) // fails only on a closed connection
		next.ServeHTTP(w, r)
	})
}

// arrived lifts the limit of limitArrival, which would otherwise cancel a request that takes long.
func arrived(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
}

func (g *gateway) proxy() http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(g.hub)
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Authorization")

			if s, ok := pr.In.Context().Value(sessionKey{}).(signedIn); ok {
				pr.Out.Header.Set("Authorization", "Bearer "+s.token)
			}
		},
		Transport:     g.transport,
		FlushInterval: -1, // server-sent events must reach the page as they happen
		ModifyResponse: func(res *http.Response) error {
			// No route served remotely today ends in an extension a CDN keeps by default (attachments
			// and host files are 403), so this guards against a later one (ADR 0079, point 6).
			if !strings.Contains(res.Header.Get(headerCacheCtrl), "no-store") {
				res.Header.Set(headerCacheCtrl, "private, no-store")
			}

			if res.StatusCode != http.StatusUnauthorized {
				return nil
			}

			if s, ok := res.Request.Context().Value(sessionKey{}).(signedIn); ok {
				s.leave() // this answer still has to reach the browser
				g.sessions.drop(s.id)
				g.logger.Info("gateway: the hub ended a session")
				res.Header.Set(headerSignIn, loginPath)
				res.Header.Add("Set-Cookie", expiredCookie().String())
			}

			return nil
		},
		ErrorLog: slog.NewLogLogger(g.logger.Handler(), slog.LevelWarn),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if s, ok := r.Context().Value(sessionKey{}).(signedIn); ok && s.ended.Load() { // before the hub answered
				refuse(w)

				return
			}

			if r.Context().Err() == nil {
				g.logger.Warn("gateway: hub unreachable", "err", err)
			}

			httpapi.WriteError(w, http.StatusBadGateway, errHubUnreachable)
		},
	}
}

// sessionID returns the id the browser sent, or "".
func sessionID(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}

	return c.Value
}

func (g *gateway) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		id, ended := sessionID(r), &atomic.Bool{}

		// A cancel with a cause of its own would make ReverseProxy log every cut stream as a failure.
		if token, leave, ok := g.sessions.enter(id, func() { ended.Store(true); cancel() }); ok {
			defer leave()

			arrived(w)

			inner := r.WithContext(context.WithValue(ctx, sessionKey{}, signedIn{id: id, token: token, leave: leave, ended: ended}))
			defer func() { r.Pattern = inner.Pattern }() // LogAccess reads the route from r

			next.ServeHTTP(w, inner)

			return
		}

		if r.Method == http.MethodGet && r.URL.Path == "/" {
			w.Header().Set(headerCacheCtrl, "no-store")
			http.Redirect(w, r, loginPath, http.StatusSeeOther)

			return
		}

		refuse(w)
	})
}

// refuse answers 401 and names the sign-in page, which the panel then offers.
func refuse(w http.ResponseWriter) {
	w.Header().Set(headerCacheCtrl, "no-store")
	w.Header().Set(headerSignIn, loginPath)
	httpapi.WriteError(w, http.StatusUnauthorized, errSignIn)
}

// logSignIn records an attempt to sign in, or a sign-out, without the token.
func (g *gateway) logSignIn(r *http.Request, outcome string) {
	g.logger.Info("gateway: sign-in", "outcome", outcome, "visitor", visitor(r))
}

// visitor is the address the tunnel's program reports. The peer itself is always loopback. Only the
// last entry of the header is the program's own; the ones before it come from the visitor.
func visitor(r *http.Request) string {
	all := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last := strings.TrimSpace(all[len(all)-1])

	return last[:min(len(last), maxVisitor)]
}

func (g *gateway) showLogin(w http.ResponseWriter, r *http.Request) {
	g.render(w, http.StatusOK, g.sessions.live(sessionID(r)), "")
}

func (g *gateway) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)

	if err := r.ParseForm(); err != nil {
		g.render(w, http.StatusBadRequest, false, "The form could not be read.")

		return
	}

	arrived(w)

	token := strings.TrimSpace(r.PostForm.Get("token")) // the body alone, never the URL
	if token == "" {
		g.render(w, http.StatusBadRequest, false, "Enter the device token.")

		return
	}

	if !g.waitForCheck(r.Context()) {
		g.logSignIn(r, "busy")
		g.render(w, http.StatusTooManyRequests, false, "Too many sign-ins at once. Try again.")

		return
	}

	defer func() { <-g.checks }()

	switch err := g.checkToken(r.Context(), token); {
	case errors.Is(err, errTokenRefused):
		g.logSignIn(r, "refused")
		g.render(w, http.StatusUnauthorized, false, "The hub does not accept this token.")
	case err != nil:
		g.logSignIn(r, "not checked")
		g.logger.Warn("gateway: token check failed", "err", err)
		g.render(w, http.StatusBadGateway, false, "The hub is not reachable. Is agentinkd running with --remote-listen?")
	default:
		g.logSignIn(r, "accepted")
		g.sessions.drop(sessionID(r))
		http.SetCookie(w, sessionCookie(g.sessions.add(token), int(sessionLifetime/time.Second)))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// waitForCheck takes a place among the token checks that run at once. A few junk sign-ins on a slow
// hub would otherwise refuse the owner.
func (g *gateway) waitForCheck(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, hubCheckTimeout)
	defer cancel()

	select {
	case g.checks <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// checkToken asks the hub's remote listener whether it accepts token.
func (g *gateway) checkToken(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, hubCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.hub.JoinPath("/v1/status").String(), nil)
	if err != nil {
		return fmt.Errorf("gateway: check token: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)

	res, err := g.transport.RoundTrip(req)
	if err != nil {
		// A token with a control character fails here too; the error names the header, not its value.
		return fmt.Errorf("gateway: check token: %w", err)
	}

	defer func() { _ = res.Body.Close() }()

	switch res.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return errTokenRefused
	default:
		return fmt.Errorf("gateway: check token: the hub answered %d", res.StatusCode)
	}
}

func (g *gateway) logout(w http.ResponseWriter, r *http.Request) {
	if id := sessionID(r); g.sessions.live(id) {
		g.sessions.drop(id)
		g.logSignIn(r, "signed out")
	}

	http.SetCookie(w, expiredCookie())
	http.Redirect(w, r, loginPath, http.StatusSeeOther)
}

func (g *gateway) render(w http.ResponseWriter, status int, signedIn bool, message string) {
	var buf bytes.Buffer
	if err := g.page.Execute(&buf, struct {
		SignedIn bool
		Error    string
	}{signedIn, message}); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, errors.New("the sign-in page failed"))

		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", loginCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set(headerCacheCtrl, "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func serveCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set(headerCacheCtrl, "no-cache")
	_, _ = w.Write(loginCSS)
}

func sessionCookie(id string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: cookieName, Value: id, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

func expiredCookie() *http.Cookie { return sessionCookie("", -1) }
