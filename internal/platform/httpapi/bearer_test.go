package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	goodToken  = "GOODTOKENGOODTOKENGOODTOKENGOODTOKEN"
	clientName = "ipad"
)

// fakeAuth accepts one token for one device and lets a test revoke it.
type fakeAuth struct {
	mu    sync.Mutex
	valid bool
	hooks map[int]func(string)
	next  int
}

func newFakeAuth() *fakeAuth { return &fakeAuth{valid: true, hooks: map[int]func(string){}} }

func (f *fakeAuth) AuthenticateBearer(token string) (api.Device, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if token == goodToken && f.valid {
		return api.Device{Name: clientName, Kind: "client"}, true
	}

	return api.Device{}, false
}

func (f *fakeAuth) OnRevoked(fn func(string)) func() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.next++
	id := f.next
	f.hooks[id] = fn

	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()

		delete(f.hooks, id)
	}
}

func (f *fakeAuth) revoke() {
	f.mu.Lock()
	f.valid = false

	var fns []func(string)
	for _, fn := range f.hooks {
		fns = append(fns, fn)
	}

	f.mu.Unlock()

	for _, fn := range fns {
		fn(clientName)
	}
}

func bearerRequest(t *testing.T, target, header string) *http.Request {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if header != "" {
		r.Header.Set("Authorization", header)
	}

	return r
}

func TestBearer_RefusesEveryBadCredentialTheSameWay(t *testing.T) {
	t.Parallel()

	b := httpapi.NewBearer(newFakeAuth())
	t.Cleanup(b.Close)

	called := false
	h := b.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))

	cases := map[string]*http.Request{
		"no header":     bearerRequest(t, "/v1/status", ""),
		"basic scheme":  bearerRequest(t, "/v1/status", "Basic "+goodToken),
		"empty bearer":  bearerRequest(t, "/v1/status", "Bearer "),
		"unknown token": bearerRequest(t, "/v1/status", "Bearer nope"),
		"token in url":  bearerRequest(t, "/v1/status?token="+goodToken+"&access_token="+goodToken, ""),
	}

	var first string

	for name, r := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)

		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("%s: %d %v", name, rec.Code, rec.Header())
		}

		if strings.Contains(rec.Body.String(), goodToken) || strings.Contains(rec.Body.String(), "nope") {
			t.Fatalf("%s: the body echoes a token: %s", name, rec.Body.String())
		}

		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Fatalf("%s: a different body gives an oracle: %q vs %q", name, rec.Body.String(), first)
		}
	}

	if called {
		t.Fatal("an unauthenticated request reached the handler")
	}
}

func TestBearer_ValidTokenPassesMarkedRemoteAndIgnoresOrigin(t *testing.T) {
	t.Parallel()

	b := httpapi.NewBearer(newFakeAuth())
	t.Cleanup(b.Close)

	var (
		remote bool
		who    api.Device
	)

	h := b.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote = httpapi.IsRemote(r)
		who, _ = httpapi.RemoteDevice(r)

		w.WriteHeader(http.StatusNoContent)
	}))

	r := bearerRequest(t, "/v1/status", "bearer "+goodToken)
	r.Header.Set("Origin", "https://evil.example")
	r.Host = "hub.tailnet.ts.net"

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	if rec.Code != http.StatusNoContent || !remote || who.Name != clientName {
		t.Fatalf("code %d remote %v device %+v", rec.Code, remote, who)
	}
}

func TestBearer_RevocationCancelsAnInFlightRequest(t *testing.T) {
	t.Parallel()

	auth := newFakeAuth()
	b := httpapi.NewBearer(auth)
	t.Cleanup(b.Close)

	started := make(chan struct{})
	ended := make(chan error, 1)

	h := b.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()

		ended <- r.Context().Err()
	}))

	go h.ServeHTTP(httptest.NewRecorder(), bearerRequest(t, "/v1/events", "Bearer "+goodToken))

	<-started
	auth.revoke()

	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived the revocation")
	}

	// A new request with the revoked token is refused.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, bearerRequest(t, "/v1/events", "Bearer "+goodToken))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", rec.Code)
	}
}

func TestBearer_CloseDropsTheRevocationHook(t *testing.T) {
	t.Parallel()

	auth := newFakeAuth()
	b := httpapi.NewBearer(auth)
	b.Close()
	b.Close() // idempotent

	auth.mu.Lock()
	defer auth.mu.Unlock()

	if len(auth.hooks) != 0 {
		t.Fatalf("hooks left: %d", len(auth.hooks))
	}
}

func TestBearer_TheTokenNeverReachesTheAccessLog(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	b := httpapi.NewBearer(newFakeAuth())
	t.Cleanup(b.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(http.ResponseWriter, *http.Request) {})

	h := httpapi.RecoverPanic(logger, httpapi.LogAccess(logger, b.Wrap(mux)))

	for _, header := range []string{"Bearer " + goodToken, "Bearer wrong-" + goodToken} {
		h.ServeHTTP(httptest.NewRecorder(), bearerRequest(t, "/v1/status?x="+goodToken, header))
	}

	if strings.Contains(buf.String(), goodToken) {
		t.Fatalf("the token is in the log:\n%s", buf.String())
	}

	if buf.Len() == 0 {
		t.Fatal("nothing was logged")
	}
}

func TestLocalLaunchGuard_RefusesRemoteRequestsEvenFromALoopbackPeer(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	b := httpapi.NewBearer(newFakeAuth())
	t.Cleanup(b.Close)

	for name, guard := range map[string]func(http.Handler) http.Handler{
		"launch guard": func(next http.Handler) http.Handler { return httpapi.LocalLaunchGuard(false, next) },
		"trust proxy":  httpapi.RefuseRemote,
	} {
		h := b.Wrap(guard(ok))

		r := bearerRequest(t, "/v1/missions", "Bearer "+goodToken)
		r.RemoteAddr = "127.0.0.1:5555" // tailscale serve or an ingress sidecar on the same host

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: code %d", name, rec.Code)
		}
	}

	// A plain loopback request without the remote mark still passes the launch guard.
	plain := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions", http.NoBody)
	plain.RemoteAddr = "127.0.0.1:5555"

	rec := httptest.NewRecorder()
	httpapi.LocalLaunchGuard(false, ok).ServeHTTP(rec, plain)

	if rec.Code != http.StatusOK {
		t.Fatalf("local request: %d", rec.Code)
	}
}
