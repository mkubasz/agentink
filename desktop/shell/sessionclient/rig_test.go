package sessionclient_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/sessionclient"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
)

const (
	tokIpad = "tok-ipad-SECRET"
	tokPC   = "tok-pc-SECRET"
	wait    = 20 * time.Second
)

// fakeAuth is the device registry behind the bearer middleware.
type fakeAuth struct {
	mu     sync.Mutex
	tokens map[string]string
	hooks  []func(string)
}

func (f *fakeAuth) AuthenticateBearer(token string) (api.Device, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	name, ok := f.tokens[token]

	return api.Device{Name: name, Kind: "client"}, ok
}

func (f *fakeAuth) OnRevoked(fn func(string)) func() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.hooks = append(f.hooks, fn)

	return func() {}
}

func (f *fakeAuth) revoke(name string) {
	f.mu.Lock()

	for tok, n := range f.tokens {
		if n == name {
			delete(f.tokens, tok)
		}
	}

	hooks := append([]func(string){}, f.hooks...)
	f.mu.Unlock()

	for _, fn := range hooks {
		fn(name)
	}
}

type okAnswerer struct{}

func (okAnswerer) Answer(context.Context, session.Answer) error { return nil }

// rig is the real hub session handler behind the bearer middleware on a fixed address, so it
// can be stopped and started again on the same data and the same URL.
type rig struct {
	t       *testing.T
	auth    *fakeAuth
	dataDir string
	addr    string
	window  int

	mu   sync.Mutex
	hub  *session.Hub
	srv  *httptest.Server
	urls []string // every request URL the hub saw
	logs testLog
}

func newRig(t *testing.T, window int) *rig {
	t.Helper()

	r := &rig{t: t, dataDir: t.TempDir(), window: window, auth: &fakeAuth{tokens: map[string]string{tokIpad: "ipad", tokPC: "pc"}}}

	r.start()
	t.Cleanup(r.stop)

	return r
}

func (r *rig) start() {
	r.t.Helper()

	r.mu.Lock()
	defer r.mu.Unlock()

	logger := slog.New(slog.NewJSONHandler(&r.logs, nil))
	r.hub = session.New(session.Config{DataDir: r.dataDir, Logger: logger, OnRevoked: r.auth.OnRevoked, Answerer: okAnswerer{}, PingInterval: time.Hour, ReplayWindow: r.window})

	bearer := httpapi.NewBearer(r.auth)
	r.t.Cleanup(bearer.Close)

	mux := http.NewServeMux()
	mux.Handle("GET /v1/session", r.hub.Handler())

	spy := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.urls = append(r.urls, req.URL.String())
		r.mu.Unlock()

		bearer.Wrap(mux).ServeHTTP(w, req)
	})

	r.srv = httptest.NewUnstartedServer(httpapi.RecoverPanic(logger, httpapi.LogAccess(logger, spy)))

	addr := "127.0.0.1:0"
	if r.addr != "" {
		addr = r.addr
	}

	var ln net.Listener

	var err error

	for range 50 { // the port may take a moment to come back
		if ln, err = (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		r.t.Fatalf("listen %s: %v", addr, err)
	}

	r.srv.Listener = ln
	r.addr = ln.Addr().String()
	r.srv.Start()
}

// stop ends every socket (bye shutdown) and the listener.
func (r *rig) stop() {
	r.mu.Lock()
	hub, srv := r.hub, r.srv
	r.hub, r.srv = nil, nil
	r.mu.Unlock()

	if hub == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	_ = hub.Close(ctx)

	srv.Close()
}

func (r *rig) url() string { return "ws://" + r.addr + "/v1/session" }

func (r *rig) seenURLs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]string{}, r.urls...)
}

func (r *rig) hubLogs() string { return r.logs.String() }

// fakeClock stands in for the backoff sleep: it records the delay and waits for the test.
type fakeClock struct {
	mu     sync.Mutex
	delays []time.Duration
	asked  chan time.Duration
	free   chan struct{}
	auto   bool
}

func newClock(auto bool) *fakeClock {
	return &fakeClock{asked: make(chan time.Duration, 64), free: make(chan struct{}), auto: auto}
}

func (f *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.delays = append(f.delays, d)
	f.mu.Unlock()

	select {
	case f.asked <- d:
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // test double
	}

	if f.auto {
		return ctx.Err() //nolint:wrapcheck // test double
	}

	select {
	case <-f.free:
		return nil
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // test double
	}
}

func (f *fakeClock) waitSleep(t *testing.T) time.Duration {
	t.Helper()

	select {
	case d := <-f.asked:
		return d
	case <-time.After(wait):
		t.Fatal("the client never went to backoff")

		return 0
	}
}

func (f *fakeClock) release(t *testing.T) {
	t.Helper()

	select {
	case f.free <- struct{}{}:
	case <-time.After(wait):
		t.Fatal("the client was not waiting in backoff")
	}
}

func (f *fakeClock) all() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]time.Duration{}, f.delays...)
}

type testLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.Write(p)
}

func (l *testLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.b.String()
}

type harness struct {
	c         *sessionclient.Client
	clock     *fakeClock
	log       *testLog
	store     sessionclient.FileStore
	refetches chan struct{}
}

func (r *rig) client(t *testing.T, token, device string, clock *fakeClock, mutate func(*sessionclient.Config)) *harness {
	t.Helper()

	h := &harness{clock: clock, log: &testLog{}, refetches: make(chan struct{}, 16)}
	h.store = sessionclient.FileStore{Path: t.TempDir() + "/" + device + "/cursor"}

	cfg := sessionclient.Config{
		URL: r.url(), Token: token, DeviceID: device, Store: h.store, Sleep: clock.Sleep, Jitter: func() float64 { return 0 },
		Logger:  slog.New(slog.NewTextHandler(h.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Refetch: func() { h.refetches <- struct{}{} }, PingInterval: time.Hour, CommandTimeout: wait,
	}
	if mutate != nil {
		mutate(&cfg)
	}

	c, err := sessionclient.New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	h.c = c

	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.Close() })

	return h
}

func waitState(t *testing.T, c *sessionclient.Client, want sessionclient.State) {
	t.Helper()

	deadline := time.Now().Add(wait)
	for c.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("state is %s, want %s", c.State(), want)
		}

		time.Sleep(2 * time.Millisecond)
	}
}

func qid(n int) string { return fmt.Sprintf("%026d", n) }

func answerCmd(n int) sessionclient.Command {
	return sessionclient.Command{Name: "inbox.answer", Payload: map[string]any{"question_id": qid(n), "question_rev": 1, "words": "w"}}
}

func nextEvent(t *testing.T, s *sessionclient.Subscription) sessionclient.Event {
	t.Helper()

	select {
	case ev, ok := <-s.C:
		if !ok {
			t.Fatalf("subscription closed: %v", s.Err())
		}

		return ev
	case <-time.After(wait):
		t.Fatal("no event arrived")

		return sessionclient.Event{}
	}
}
