package session_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
)

// fakeAuth is the device registry: tokens of client devices, and the revocation hooks.
type fakeAuth struct {
	mu     sync.Mutex
	tokens map[string]string // token -> device name
	hooks  map[int]func(string)
	next   int
}

func newFakeAuth() *fakeAuth {
	return &fakeAuth{tokens: map[string]string{}, hooks: map[int]func(string){}}
}

func (f *fakeAuth) add(token, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.tokens[token] = name
}

func (f *fakeAuth) AuthenticateBearer(token string) (api.Device, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	name, ok := f.tokens[token]
	if !ok {
		return api.Device{}, false
	}

	return api.Device{Name: name, Kind: kindClient}, true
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

// revoke removes the device's tokens and fires the hooks, as Devices does.
func (f *fakeAuth) revoke(name string) {
	f.mu.Lock()

	for tok, n := range f.tokens {
		if n == name {
			delete(f.tokens, tok)
		}
	}

	fns := make([]func(string), 0, len(f.hooks))
	for _, fn := range f.hooks {
		fns = append(fns, fn)
	}
	f.mu.Unlock()

	for _, fn := range fns {
		fn(name)
	}
}

const (
	kindClient  = "client"
	keyName     = "name"
	keyQuestion = "question_id"
	keyRev      = "question_rev"
	keyWords    = "words"
	rejected    = "rejected"
	tokIpad     = "tok-ipad"
	tokPC       = "tok-pc"
	typeBye     = "bye"
	typeAck     = "ack"
	typeKey     = "type"
	accepted    = "accepted"
)

type rig struct {
	t    *testing.T
	hub  *session.Hub
	ans  *fakeAnswerer
	auth *fakeAuth
	srv  *httptest.Server
	logs *syncBuffer
	url  string
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.b.String()
}

// newRig starts a hub behind the bearer middleware, as the remote listener does.
func newRig(t *testing.T, mutate func(*session.Config), listen func(net.Listener) net.Listener) *rig {
	t.Helper()

	r := &rig{t: t, auth: newFakeAuth(), logs: &syncBuffer{}, ans: &fakeAnswerer{unknown: map[string]bool{qid("ghost"): true}}}
	r.auth.add(tokIpad, "ipad")
	r.auth.add(tokPC, "pc")

	logger := slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	cfg := session.Config{DataDir: t.TempDir(), Logger: logger, OnRevoked: r.auth.OnRevoked, Answerer: r.ans, PingInterval: time.Hour}
	if mutate != nil {
		mutate(&cfg)
	}

	r.hub = session.New(cfg)

	t.Cleanup(func() { _ = r.hub.Close(context.Background()) })

	bearer := httpapi.NewBearer(r.auth)
	t.Cleanup(bearer.Close)

	mux := http.NewServeMux()
	mux.Handle("GET /v1/session", r.hub.Handler())

	r.srv = httptest.NewUnstartedServer(httpapi.RecoverPanic(logger, httpapi.LogAccess(logger, bearer.Wrap(mux))))
	if listen != nil {
		r.srv.Listener = listen(r.srv.Listener)
	}

	r.srv.Start()
	t.Cleanup(r.srv.Close)

	r.url = "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/v1/session"

	return r
}

type dialOpts struct {
	token, origin, subprotocol, query string
	client                            *http.Client
}

// dial returns the connection, the HTTP status of the upgrade answer (0 if none) and the error.
func (r *rig) dial(o dialOpts) (*websocket.Conn, int, error) {
	r.t.Helper()

	hdr := http.Header{}
	if o.token != "" {
		hdr.Set("Authorization", "Bearer "+o.token)
	}

	if o.origin != "" {
		hdr.Set("Origin", o.origin)
	}

	protos := []string{session.Subprotocol}
	if o.subprotocol != "" {
		protos = []string{o.subprotocol}
	}

	ctx, cancel := context.WithTimeout(r.t.Context(), 5*time.Second)
	defer cancel()

	c, resp, err := websocket.Dial(ctx, r.url+o.query, &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: protos, HTTPClient: o.client})

	status := 0

	if resp != nil {
		status = resp.StatusCode

		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}

	if c != nil {
		c.SetReadLimit(1 << 20)
		r.t.Cleanup(func() { _ = c.CloseNow() })
	}

	return c, status, err
}

// frame is a decoded server frame.
type frame map[string]any

func (f frame) str(k string) string { s, _ := f[k].(string); return s }

// dataText is data.<k> as a string, errCode is error.code.
func (f frame) dataText(k string) string {
	d, _ := f["data"].(map[string]any)
	s, _ := d[k].(string)

	return s
}

func (f frame) dataSeq() uint64 {
	d, _ := f["data"].(map[string]any)
	n, _ := d["seq"].(float64)

	return uint64(n)
}

func (f frame) errCode() string {
	e, _ := f["error"].(map[string]any)
	s, _ := e["code"].(string)

	return s
}

func (f frame) num(k string) uint64 { n, _ := f[k].(float64); return uint64(n) }

// readFrame reads one frame, checks it against the contract and decodes it.
func readFrame(t *testing.T, c *websocket.Conn) frame {
	t.Helper()

	f, err := tryRead(t, c, 5*time.Second)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}

	return f
}

func tryRead(t *testing.T, c *websocket.Conn, d time.Duration) (frame, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()

	_, data, err := c.Read(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller inspects the close status
	}

	if err := contracts.Validate(session.Contract, data); err != nil {
		t.Fatalf("hub sent a frame that breaks the contract: %v\n%s", err, data)
	}

	var f frame
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}

	return f, nil
}

func send(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()

	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	sendRaw(t, c, b)
}

func sendRaw(t *testing.T, c *websocket.Conn, b []byte) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func hello(device, profile, cursor string) map[string]any {
	h := map[string]any{
		typeKey: "hello", "version": 1, "profile": profile,
		"client": map[string]any{"kind": "client", "name": device, "device_id": device},
	}
	if cursor != "" {
		h["cursor"] = cursor
	}

	return h
}

// open dials, says hello and returns the connection with the welcome.
func (r *rig) open(token, device, cursor string) (*peer, frame) {
	r.t.Helper()

	return r.openWith(dialOpts{token: token}, device, cursor)
}

func (r *rig) openWith(o dialOpts, device, cursor string) (*peer, frame) {
	r.t.Helper()

	c, status, err := r.dial(o)
	if err != nil {
		r.t.Fatalf("dial %s: %v (status %d)", device, err, status)
	}

	send(r.t, c, hello(device, "default", cursor))

	w := readFrame(r.t, c)
	if w.str("type") != "welcome" {
		r.t.Fatalf("want welcome, got %v", w)
	}

	return &peer{t: r.t, c: c}, w
}

// peer is a connected device. Acks and events interleave on the wire in no fixed order, so it
// keeps what it read and hands out frames by type.
type peer struct {
	t       *testing.T
	c       *websocket.Conn
	pending []frame
}

func (p *peer) next(typ string) frame {
	p.t.Helper()

	for range 200 {
		for i, f := range p.pending {
			if f.str("type") == typ {
				p.pending = append(p.pending[:i], p.pending[i+1:]...)

				return f
			}
		}

		p.pending = append(p.pending, readFrame(p.t, p.c))
	}

	p.t.Fatalf("no %s frame arrived", typ)

	return nil
}

func (p *peer) send(v any) { p.t.Helper(); send(p.t, p.c, v) }

// qid is a question id (a ULID-shaped string) made from a label, the same each time.
func qid(label string) string {
	sum := sha256.Sum256([]byte(label))

	return base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding).EncodeToString(sum[:])[:26]
}

// answer is an inbox.answer command about the question named by label.
func answer(id, label string, expected *uint64) map[string]any {
	m := map[string]any{typeKey: "command", "id": id, keyName: "inbox.answer", "payload": map[string]any{
		keyQuestion: qid(label), keyRev: 1, keyWords: "words for " + label,
	}}
	if expected != nil {
		m["expected_version"] = *expected
	}

	return m
}

// fakeAnswerer stands in for the inbox slice: a question can be answered once, and the
// ones in unknown do not exist. It records every call.
type fakeAnswerer struct {
	mu      sync.Mutex
	calls   []session.Answer
	done    map[string]bool
	unknown map[string]bool
	// gate, when set, holds every Answer until it is closed: a stalled inbox slice.
	gate chan struct{}
	// entered, when set, receives a value each time an Answer starts (before it waits on the gate).
	entered chan struct{}
}

func (f *fakeAnswerer) Answer(_ context.Context, a session.Answer) error {
	if f.entered != nil {
		select {
		case f.entered <- struct{}{}:
		default:
		}
	}

	if f.gate != nil {
		<-f.gate
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, a)

	switch {
	case f.unknown[a.QuestionID]:
		return &session.RefusalError{Code: "unknown_question", Message: "no such question"}
	case f.done[a.QuestionID]:
		return &session.RefusalError{Code: "already_answered", Message: "the question is answered"}
	}

	if f.done == nil {
		f.done = map[string]bool{}
	}

	f.done[a.QuestionID] = true

	return nil
}

func (f *fakeAnswerer) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.calls)
}

func ver(n uint64) *uint64 { return &n }

// writeStaller wraps the first accepted connection so a test can pause its
// server-side writes deterministically without depending on OS TCP buffer sizes.
type writeStaller struct {
	armed   atomic.Bool
	first   atomic.Bool
	blocked chan struct{}
	onceBlk sync.Once
	release chan struct{}
	onceRel sync.Once
}

func newWriteStaller() *writeStaller {
	return &writeStaller{blocked: make(chan struct{}), release: make(chan struct{})}
}

func (w *writeStaller) arm() { w.armed.Store(true) }

func (w *writeStaller) unlock() { w.onceRel.Do(func() { close(w.release) }) }

func (w *writeStaller) wrap(ln net.Listener) net.Listener {
	return &stallingListener{Listener: ln, stall: w}
}

type stallingListener struct {
	net.Listener
	stall *writeStaller
}

func (l *stallingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}

	if l.stall.first.CompareAndSwap(false, true) {
		return &stallingConn{Conn: c, stall: l.stall}, nil
	}

	return c, nil
}

type stallingConn struct {
	net.Conn
	stall *writeStaller
}

func (c *stallingConn) Write(p []byte) (int, error) {
	if c.stall.armed.Load() {
		c.stall.onceBlk.Do(func() { close(c.stall.blocked) })
		<-c.stall.release
	}

	return c.Conn.Write(p)
}

type sessionConfig = session.Config

func itoa(n int) string { return strconv.Itoa(n) }
