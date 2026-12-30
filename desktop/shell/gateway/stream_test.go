package gateway_test

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
)

const eventsPath = "/v1/events"

// soon waits for the state a test expects.
func soon(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(gateway.Patience):
		t.Fatalf("still waiting for: %s", what)
	}
}

// safeLog is a log that a test reads while the gateway may still write to it.
type safeLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *safeLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.Write(p)
}

func (l *safeLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.String()
}

// openStream opens the event stream as a browser does and returns once its first line arrived; the
// channel closes when the stream ends.
func openStream(t *testing.T, base string, c *http.Cookie) (ended <-chan struct{}) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+eventsPath, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	req.Host = publicHost
	req.AddCookie(c)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = res.Body.Close() })

	in := bufio.NewReader(res.Body)
	if first, err := in.ReadString('\n'); res.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("GET %s = %d %q %v", eventsPath, res.StatusCode, first, err)
	}

	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = io.Copy(io.Discard, in)
	}()

	return done
}

// TestGateway_ASessionEndCutsItsStreams: however a session ends, a stream that is already open ends too.
func TestGateway_ASessionEndCutsItsStreams(t *testing.T) {
	t.Parallel()

	type fixture struct {
		h       http.Handler
		cookie  *http.Cookie
		expire  func()
		revoked interface{ Store(v bool) }
	}

	for name, end := range map[string]func(t *testing.T, f fixture){
		"sign-out": func(t *testing.T, f fixture) {
			t.Helper()
			do(t, f.h, call{method: http.MethodPost, path: logoutPath, origin: "https://" + publicHost, cookie: f.cookie})
		},
		"a second sign-in in the same browser": func(t *testing.T, f fixture) {
			t.Helper()

			rec := do(t, f.h, call{
				method: http.MethodPost, path: loginPath, origin: "https://" + publicHost, cookie: f.cookie,
				contentType: formType, body: tokenForm(goodToken),
			})
			if rec.Code != http.StatusSeeOther {
				t.Errorf("second sign-in = %d", rec.Code)
			}
		},
		"expiry": func(_ *testing.T, f fixture) { f.expire() },
		"eviction": func(t *testing.T, f fixture) {
			t.Helper()

			for range gateway.MaxSessions {
				mustSignIn(t, f.h, goodToken)
			}
		},
		"a revoked token": func(t *testing.T, f fixture) {
			t.Helper()
			f.revoked.Store(true)

			// The answer that tells of it still arrives whole.
			if rec := do(t, f.h, call{path: statusPath, cookie: f.cookie}); rec.Code != http.StatusUnauthorized || rec.Header().Get(signInHeader) != loginPath {
				t.Errorf("after revocation = %d, %s %q", rec.Code, signInHeader, rec.Header().Get(signInHeader))
			} else if rec.Body.Len() != refusalSize {
				t.Errorf("the refusal was cut after %d bytes", rec.Body.Len())
			} else if cs := rec.Result().Cookies(); len(cs) != 1 || cs[0].Name != f.cookie.Name || cs[0].MaxAge >= 0 {
				t.Errorf("after revocation the browser keeps its cookie: %v", cs)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var logs safeLog

			timers := make(chan func(), 1)
			hub, revoked, _ := fakeHub(t)
			h := newGateway(t, hub, func(o *gateway.Options) {
				o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
				gateway.StartTimers(o, func(expire func()) {
					select {
					case timers <- expire: // the first session's; the others are of no interest
					default:
					}
				})
			})

			srv := httptest.NewServer(h)
			t.Cleanup(srv.Close)

			c := mustSignIn(t, h, goodToken)
			ended := openStream(t, srv.URL, c)

			end(t, fixture{h: h, cookie: c, expire: func() { (<-timers)() }, revoked: revoked})
			soon(t, "the open event stream to end", ended)
			wantSignedOut(t, h, c)

			if got := logs.String(); strings.Contains(got, "level=WARN") {
				t.Errorf("an ordinary end of a session is a warning in the log:\n%s", got)
			}
		})
	}
}

// TestGateway_ASessionEndAnswersWhatTheHubHasNot: a request the hub is still working on is refused
// the way a request without a session is, so the panel offers the sign-in page.
func TestGateway_ASessionEndAnswersWhatTheHubHasNot(t *testing.T) {
	t.Parallel()

	arrived := make(chan struct{})
	hub := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/slow" {
			close(arrived)
			<-r.Context().Done()
		}
	}))
	t.Cleanup(hub.Close)

	h := newGateway(t, hub.URL, nil)
	c := mustSignIn(t, h, goodToken)
	answered := make(chan struct{})

	var rec *httptest.ResponseRecorder

	go func() {
		defer close(answered)

		rec = do(t, h, call{path: "/v1/slow", cookie: c})
	}()

	soon(t, "the request to reach the hub", arrived)
	do(t, h, call{method: http.MethodPost, path: logoutPath, origin: "https://" + publicHost, cookie: c})
	soon(t, "an answer after the sign-out", answered)

	if rec.Code != http.StatusUnauthorized || rec.Header().Get(signInHeader) != loginPath {
		t.Errorf("after the sign-out = %d, %s %q, want 401 and %s", rec.Code, signInHeader, rec.Header().Get(signInHeader), loginPath)
	}
}

// readToEnd tells when a request body was read, which is the last thing before the token check.
type readToEnd struct {
	io.Reader

	done chan struct{}
}

func (r *readToEnd) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil {
		select {
		case <-r.done:
		default:
			close(r.done)
		}
	}

	return n, err //nolint:wrapcheck // a reader hands io.EOF on as it is
}

// TestGateway_SignInWaitsForAFreeCheck: junk sign-ins on a slow hub delay the owner, they do not refuse him.
func TestGateway_SignInWaitsForAFreeCheck(t *testing.T) {
	t.Parallel()

	const junk = "junk"

	arrived, answer := make(chan struct{}, gateway.MaxTokenChecks), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+junk {
			arrived <- struct{}{}

			<-answer
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(slow.Close)

	h := newGateway(t, slow.URL, nil)
	refused := make(chan int, gateway.MaxTokenChecks)

	for range gateway.MaxTokenChecks {
		go func() { refused <- signIn(t, h, junk).Code }()
	}

	for range gateway.MaxTokenChecks {
		<-arrived
	}

	body := &readToEnd{Reader: strings.NewReader(tokenForm(goodToken)), done: make(chan struct{})}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+publicHost+loginPath, body)
	r.Header.Set("Content-Type", formType)
	r.Header.Set("Origin", "https://"+publicHost)

	rec, finished := httptest.NewRecorder(), make(chan struct{})

	go func() {
		defer close(finished)

		h.ServeHTTP(rec, r)
	}()

	soon(t, "the owner's form to be read", body.done)
	close(answer)
	soon(t, "the owner's sign-in", finished)

	if rec.Code != http.StatusSeeOther {
		t.Errorf("the owner's sign-in behind %d junk ones = %d, want 303", gateway.MaxTokenChecks, rec.Code)
	}

	for range gateway.MaxTokenChecks {
		if code := <-refused; code != http.StatusUnauthorized {
			t.Errorf("a junk sign-in = %d, want 401", code)
		}
	}
}

func TestGateway_RefusesTheDeviceChannel(t *testing.T) {
	t.Parallel()

	hub, _, last := fakeHub(t)
	h := newGateway(t, hub, nil)
	c := mustSignIn(t, h, goodToken)

	if rec := do(t, h, call{path: "/v1/session", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("GET /v1/session = %d, want 404", rec.Code)
	}

	if last.Load().URL.Path == "/v1/session" {
		t.Error("the device channel reached the hub")
	}
}
