package session

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Config tunes a [Hub]. Zero values take the defaults.
type Config struct {
	// DataDir is the instance's data directory; a profile's session log lives under it
	// (tenancy.Scope.Dir).
	DataDir string
	// OriginPatterns lists the browser origins (host patterns) that may open the channel
	// besides the hub's own host. A client without an Origin header (a native one) is
	// always let through; one with an unlisted Origin is refused.
	OriginPatterns []string
	Logger         *slog.Logger
	// Answerer records `inbox.answer` through the inbox slice.
	Answerer Answerer
	// OnRevoked registers fn to be called with a device name when that device is revoked,
	// and returns the function that removes it (App.OnDeviceRevoked).
	OnRevoked func(fn func(name string)) (cancel func())
	Now       func() time.Time
	// Hold asks the host for the profile of scope and keeps it open until release is called: it is
	// how the hub never opens a profile that does not exist (the error wraps ErrNoProfile) and never
	// lets a profile with an open channel go idle (INK-69 H7). Nil holds nothing (tests, a bare hub).
	Hold func(ctx context.Context, scope tenancy.Scope) (release func(), err error)
	// Feed returns the domain event source of a profile scope, or nil when that profile has none
	// (no feed runs for it). When nil, the hub bridges no domain event at all (the zero value).
	Feed func(scope tenancy.Scope) FeedSource
	// Mailbox is how many commands may wait in a profile's activation; zero takes the default.
	Mailbox int
	// RetryAfter is the pause before a failed feed pass is tried again; default 2 s.
	RetryAfter time.Duration

	MaxFrame         int           // largest accepted frame, default 64 KiB
	PingInterval     time.Duration // default 15 s; a peer silent for three intervals is closed
	HelloTimeout     time.Duration // default 10 s
	WriteTimeout     time.Duration // default 10 s
	OutboundQueue    int           // frames waiting for a slow reader, default 64
	SubscriberBuffer int           // live events a device may lag, default 64
	ReplayWindow     int           // events behind the head a cursor may be, default 10000
}

func (c Config) withDefaults() Config {
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}

	if c.Now == nil {
		c.Now = time.Now
	}

	c.MaxFrame = orDefault(c.MaxFrame, defaultMaxFrame)
	c.OutboundQueue = orDefault(c.OutboundQueue, defaultOutboundQueue)
	c.ReplayWindow = orDefault(c.ReplayWindow, defaultReplayWindow)
	c.PingInterval = orDefault(c.PingInterval, defaultPingInterval)
	c.HelloTimeout = orDefault(c.HelloTimeout, defaultHelloTimeout)
	c.WriteTimeout = orDefault(c.WriteTimeout, defaultWriteTimeout)

	return c
}

func orDefault[T int | time.Duration](v, def T) T {
	if v <= 0 {
		return def
	}

	return v
}

// runtime is the open state of one profile: its activation and the log behind it.
type runtime struct {
	act  *activation.Activation
	dec  *decider
	log  *fileLog
	pump *pump  // nil when the profile has no feed
	hold func() // gives the profile back to the host once the runtime is closed; nil without Config.Hold
}

// Close saves the feed's last checkpoint, stops the activation and closes the log.
func (r *runtime) Close() error {
	var errs []error

	if r.pump != nil {
		errs = append(errs, r.pump.close())
	}

	errs = append(errs, r.act.Close(), r.log.Close())

	if r.hold != nil { // the profile may go idle only now: nothing reads its store any more
		r.hold()
	}

	return errors.Join(errs...)
}

// ErrNoProfile says the host has no such profile: the channel is not opened and nothing is created.
var ErrNoProfile = errors.New("session: no such profile")

// Hub serves the session channel. One activation per profile scope is opened on first use
// through a [tenancy.Registry]. It is a managed lifecycle unit: [Hub.Wait] returns once
// [Hub.Close] began, and Close ends every socket with `bye shutdown`.
type Hub struct {
	cfg      Config
	registry *tenancy.Registry[*runtime]
	unhook   func()

	mu      sync.Mutex
	conns   map[*conn]struct{}
	closed  bool
	drained chan struct{}

	stopped   chan struct{}
	closeOnce sync.Once
	closeErr  error

	ctx      context.Context //nolint:containedctx // the hub's own lifetime, cancelled by Close; feed passes run under it
	cancel   context.CancelFunc
	bell     chan struct{} // capacity one: a ring while one is pending is the same ring
	pending  map[tenancy.Scope]struct{}
	loopDone chan struct{}
}

// New builds a hub. Nothing is opened until a device connects.
func New(cfg Config) *Hub {
	cfg = cfg.withDefaults()

	h := &Hub{
		cfg: cfg, conns: map[*conn]struct{}{}, drained: make(chan struct{}), stopped: make(chan struct{}), unhook: func() {},
		bell: make(chan struct{}, 1), pending: map[tenancy.Scope]struct{}{}, loopDone: make(chan struct{}),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	h.registry = tenancy.NewRegistry(h.open)

	if cfg.Feed != nil {
		go h.ringLoop()
	} else {
		close(h.loopDone)
	}

	if cfg.OnRevoked != nil {
		h.unhook = cfg.OnRevoked(h.revoke)
	}

	return h
}

// open builds the runtime of one profile.
func (h *Hub) open(ctx context.Context, scope tenancy.Scope) (*runtime, error) {
	dir, err := scope.Dir(h.cfg.DataDir)
	if err != nil {
		return nil, err //nolint:wrapcheck // names the scope
	}

	hold := func() {}

	if h.cfg.Hold != nil {
		if hold, err = h.cfg.Hold(ctx, scope); err != nil {
			return nil, err //nolint:wrapcheck // names the scope
		}
	}

	log, err := openFileLog(filepath.Join(dir, "session", "events.jsonl"), scope.Profile, h.cfg.ReplayWindow)
	if err != nil {
		hold()

		return nil, err
	}

	d := &decider{now: h.cfg.Now, last: log.lastID()}

	opts := []activation.Option{activation.WithSubscriberBuffer(orDefault(h.cfg.SubscriberBuffer, 64)), activation.WithEffect(h.effectFor(scope))}
	if h.cfg.Mailbox > 0 {
		opts = append(opts, activation.WithMailbox(h.cfg.Mailbox))
	}

	act, err := activation.New(ctx, scope.User+"/"+scope.Profile, log, d.decide, opts...)
	if err != nil {
		_ = log.Close()

		hold()

		return nil, err //nolint:wrapcheck // names the scope
	}

	rt := &runtime{act: act, dec: d, log: log, hold: hold}

	if err := h.openFeed(scope, dir, rt); err != nil {
		_ = rt.Close()

		return nil, err
	}

	return rt, nil
}

// openFeed gives the runtime its pump when the profile has a feed, and catches up before the
// first device can subscribe. A catch-up that fails is logged, not fatal: the cursor stays where
// it was and the next wake tries again.
func (h *Hub) openFeed(scope tenancy.Scope, dir string, rt *runtime) error {
	if h.cfg.Feed == nil {
		return nil
	}

	src := h.cfg.Feed(scope)
	if src == nil {
		return nil
	}

	p, err := newPump(src, filepath.Join(dir, "session", "cursor.json"), rt.act, rt.dec, rt.log, h.cfg.Logger)
	if err != nil {
		return err
	}

	rt.pump = p

	if err := p.pass(h.ctx); err != nil {
		h.cfg.Logger.Warn("session feed: catch-up on open failed, it will be retried", "profile", scope.Profile, "err", err)
	}

	return nil
}

// CloseIdle closes the profile runtimes (activation, log, feed) that no socket and no feed pass has
// used for maxIdle, saving their last checkpoint and giving the profile back to the host. A runtime
// with an open socket is never closed. It returns how many it closed.
func (h *Hub) CloseIdle(maxIdle time.Duration) (int, error) {
	return h.registry.CloseIdle(maxIdle) //nolint:wrapcheck // the registry names the runtime
}

// Handler serves `GET /v1/session`. It must be mounted behind the bearer middleware of the
// remote listener or on the private Unix socket; anything else is answered 401.
func (h *Hub) Handler() http.Handler {
	return tenancy.Middleware(http.HandlerFunc(h.serve))
}

// Wait blocks until the hub is asked to close.
func (h *Hub) Wait() { <-h.stopped }

func (h *Hub) isClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.closed
}

func (h *Hub) add(c *conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return false
	}

	h.conns[c] = struct{}{}

	return true
}

func (h *Hub) remove(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.conns, c)

	if h.closed && len(h.conns) == 0 {
		select {
		case <-h.drained:
		default:
			close(h.drained)
		}
	}
}

// revoke closes the sockets of a revoked device. It must not block: it only signals.
func (h *Hub) revoke(name string) {
	h.mu.Lock()
	victims := make([]*conn, 0, 2)

	for c := range h.conns {
		if c.device == name {
			victims = append(victims, c)
		}
	}
	h.mu.Unlock()

	for _, c := range victims {
		c.markRevoked()
	}
}

// Close ends every socket with `bye shutdown`, waits for them until ctx ends, and closes
// the activations and their logs. It is idempotent: later calls return the first result.
func (h *Hub) Close(ctx context.Context) error {
	h.closeOnce.Do(func() {
		h.unhook()

		h.mu.Lock()
		h.closed = true
		victims := make([]*conn, 0, len(h.conns))

		for c := range h.conns {
			victims = append(victims, c)
		}

		if len(victims) == 0 {
			close(h.drained)
		}
		h.mu.Unlock()

		close(h.stopped)

		// Stop the feed before the sockets and the activations go: a pass in flight ends at its
		// next step, and what it announced is saved by the runtime's last checkpoint.
		h.cancel()
		<-h.loopDone

		for _, c := range victims {
			c.finish(ByeShutdown, "the hub is stopping")
		}

		var errs []error

		select {
		case <-h.drained:
		case <-ctx.Done():
			errs = append(errs, ctx.Err())
		}

		errs = append(errs, h.registry.Close())
		h.closeErr = errors.Join(errs...)
	})

	return h.closeErr
}

func newSessionID(now time.Time) string { return eventlog.NewID(now) }

func (h *Hub) unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	httpapi.WriteError(w, http.StatusUnauthorized, errors.New("session: a bearer token of a client device is required"))
}

func itoa(n int) string { return strconv.Itoa(n) }

// WithRoute serves GET /v1/session from the hub and everything else from next. The route is not in
// the shared mux, so no listener gets it by accident.
func WithRoute(hub *Hub, next http.Handler) http.Handler {
	sessionHandler := hub.Handler()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/session" {
			sessionHandler.ServeHTTP(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}
