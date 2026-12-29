// Package sessionclient is the client core's end of the hub's WebSocket session channel
// (`/v1/session`, INK-68, ADR 0067): it dials with the device token in the Authorization header,
// says hello with the stored cursor, delivers the profile's events in order, sends commands and
// returns their acks, and reconnects with backoff and resume. It has no UI and no platform code;
// the shell feeds the web UI from it over the existing SSE path (ADR 0067).
//
// The client is a small state machine (see [State]) run by one owned goroutine. Close ends it.
package sessionclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

// State is where the connection is, for the shell to show and to react to.
type State int

// The connection states. Revoked and Closed are final: the client does not leave them.
const (
	StateIdle       State = iota // built, not started
	StateConnecting              // dialling, or waiting for the welcome
	StateReady                   // welcomed: commands and events flow
	StateBackoff                 // waiting to reconnect
	StateRevoked                 // the hub refused the token: the owner must pair the device again
	StateClosed                  // Close was called, or a protocol error ended the client
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateConnecting:
		return "connecting"
	case StateReady:
		return "ready"
	case StateBackoff:
		return "backoff"
	case StateRevoked:
		return "revoked"
	case StateClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// Errors of the client.
var (
	ErrNotReady     = errors.New("sessionclient: not connected")
	ErrQueueFull    = errors.New("sessionclient: the outbound queue is full")
	ErrTimeout      = errors.New("sessionclient: the command timed out")
	ErrDisconnected = errors.New("sessionclient: the connection ended before the ack; the command may or may not have run")
	ErrClosed       = errors.New("sessionclient: closed")
	ErrLagged       = errors.New("sessionclient: the subscriber fell behind; refetch and subscribe again")
	ErrRevoked      = errors.New("sessionclient: the hub revoked or refused this device token")
	ErrProtocol     = errors.New("sessionclient: protocol error")
	ErrStarted      = errors.New("sessionclient: already started")
)

// Config tunes a [Client]. Zero durations and sizes take the defaults.
type Config struct {
	// URL is the channel endpoint, e.g. wss://hub.example/v1/session. It must carry no user info
	// and no query: the token goes only in the Authorization header. `ws` is allowed for a
	// loopback host only (the shell's own socket).
	URL string
	// Token is the device token. Empty is allowed only on a loopback URL (the private socket).
	Token string
	// Profile is the profile slug (default "default"); DeviceID and DeviceName say who the device is.
	Profile    string
	DeviceID   string
	DeviceName string

	// Store persists the cursor; nil keeps it in memory for the process.
	Store CursorStore
	// Refetch is called after a welcome that says the device has no usable history (`none`,
	// `refetch`): the UI refetches REST (inbox, missions) now. It runs on the session goroutine
	// and must return quickly.
	Refetch func()
	// OnState is called on every state change, on a client goroutine; it must not block.
	OnState func(State)

	Logger     *slog.Logger
	HTTPClient *http.Client // e.g. one that dials the private Unix socket

	// Sleep waits d or until ctx ends; tests replace it with a fake clock. Jitter returns [0,1).
	Sleep  func(ctx context.Context, d time.Duration) error
	Jitter func() float64

	BackoffBase    time.Duration // default 500 ms; doubles per failed attempt
	BackoffMax     time.Duration // default 30 s
	PingInterval   time.Duration // default 15 s; a hub silent for three intervals is dropped
	CommandTimeout time.Duration // default 10 s
	HelloTimeout   time.Duration // default 10 s (dial and welcome)
	WriteTimeout   time.Duration // default 10 s

	OutboundQueue    int // frames waiting to be written, default 64
	SubscriberBuffer int // events a subscriber may lag, default 256
	MaxFrame         int // largest accepted frame, default 256 KiB
}

const (
	defaultBackoffBase = 500 * time.Millisecond
	defaultBackoffMax  = 30 * time.Second
	defaultTimeout     = 10 * time.Second
	defaultPing        = 15 * time.Second
	heartbeatMisses    = 3
	defaultQueue       = 64
	defaultSubBuffer   = 256
	defaultMaxFrame    = 256 << 10
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	deviceRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	ulidRe   = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
)

func (c *Config) validate() error {
	u, err := url.Parse(c.URL)
	if err != nil {
		return fmt.Errorf("sessionclient: bad URL: %w", err)
	}

	loopback := isLoopback(u.Hostname())

	switch {
	case u.Scheme != "ws" && u.Scheme != "wss":
		return errors.New("sessionclient: the URL scheme must be ws or wss")
	case u.Scheme == "ws" && !loopback:
		return errors.New("sessionclient: ws is for loopback only; use wss off loopback")
	case u.User != nil, u.RawQuery != "", u.Fragment != "":
		return errors.New("sessionclient: the URL must hold no user info, query or fragment (the token goes in a header)")
	case c.Token == "" && !loopback:
		return errors.New("sessionclient: a device token is required off loopback")
	case !deviceRe.MatchString(c.DeviceID):
		return errors.New("sessionclient: DeviceID is 1 to 64 characters of A-Z a-z 0-9 . _ -")
	}

	if c.Profile == "" {
		c.Profile = "default"
	}

	if !slugRe.MatchString(c.Profile) {
		return errors.New("sessionclient: bad profile name")
	}

	if c.DeviceName == "" {
		c.DeviceName = c.DeviceID
	}

	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

func (c *Config) withDefaults() {
	d := func(v *time.Duration, def time.Duration) {
		if *v <= 0 {
			*v = def
		}
	}

	d(&c.BackoffBase, defaultBackoffBase)
	d(&c.BackoffMax, defaultBackoffMax)
	d(&c.PingInterval, defaultPing)
	d(&c.CommandTimeout, defaultTimeout)
	d(&c.HelloTimeout, defaultTimeout)
	d(&c.WriteTimeout, defaultTimeout)

	if c.OutboundQueue <= 0 {
		c.OutboundQueue = defaultQueue
	}

	if c.SubscriberBuffer <= 0 {
		c.SubscriberBuffer = defaultSubBuffer
	}

	if c.MaxFrame <= 0 {
		c.MaxFrame = defaultMaxFrame
	}

	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}

	if c.Store == nil {
		c.Store = &memStore{}
	}

	if c.Sleep == nil {
		c.Sleep = realSleep
	}

	if c.Jitter == nil {
		c.Jitter = randFloat
	}
}

func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller only checks that it ended
	}
}

// Client is one device's connection to one profile's channel.
type Client struct {
	cfg Config
	log *slog.Logger

	done chan struct{}

	mu      sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	state   State
	err     error // why the client ended
	errs    []error
	cursor  string
	sess    *session
	pending map[string]chan result
	subs    map[*Subscription]struct{}
}

// New checks cfg and builds a client. Nothing is dialled until [Client.Start].
func New(cfg Config) (*Client, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	cfg.withDefaults()

	return &Client{
		cfg: cfg, log: cfg.Logger.With(slog.String("component", "sessionclient"), slog.String("profile", cfg.Profile)),
		done: make(chan struct{}), pending: map[string]chan result{}, subs: map[*Subscription]struct{}{},
	}, nil
}

// Start loads the cursor and runs the connection loop until ctx ends, [Client.Close] is called
// or the hub revokes the device. It returns at once.
func (c *Client) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()

		return ErrStarted
	}

	if c.closed {
		c.mu.Unlock()

		return nil
	}

	c.started = true
	c.mu.Unlock()

	cur, lerr := c.cfg.Store.Load()
	if lerr != nil {
		c.log.Warn("cursor not loaded; starting without one", slog.Any("error", lerr))
		c.recordErr(lerr)
	}

	if !ulidRe.MatchString(cur) {
		cur = ""
	}

	lctx, cancel := context.WithCancel(ctx)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		c.stop(StateClosed, nil)
		close(c.done)

		return nil
	}

	c.cursor = cur
	c.cancel = cancel
	c.mu.Unlock()

	go c.loop(lctx)

	return nil
}

// State is the current connection state.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.state
}

// Cursor is the id of the last event taken in ("" if none).
func (c *Client) Cursor() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.cursor
}

// Done is closed when the client has stopped for good (revoked, closed or protocol error).
func (c *Client) Done() <-chan struct{} { return c.done }

// Err says why the client stopped; nil while it runs or after a plain Close.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.err
}

// Close stops the client, waits for its goroutines and returns the errors it met on the way
// (a cursor that could not be saved). It is idempotent.
func (c *Client) Close() error {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		started := c.started
		cancel := c.cancel
		c.mu.Unlock()

		if !started {
			c.stop(StateClosed, nil)
			close(c.done)
		} else if cancel != nil {
			cancel()
		}
	} else {
		c.mu.Unlock()
	}

	<-c.done

	c.mu.Lock()
	defer c.mu.Unlock()

	return errors.Join(c.errs...)
}

func (c *Client) recordErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.errs) < 8 {
		c.errs = append(c.errs, err)
	}
}

func (c *Client) setState(s State) {
	c.mu.Lock()

	if c.state == s || c.state == StateRevoked || c.state == StateClosed {
		c.mu.Unlock()

		return
	}

	c.state = s
	c.mu.Unlock()

	c.log.Info("session state", slog.String("state", s.String()))

	if c.cfg.OnState != nil {
		c.cfg.OnState(s)
	}
}

func (c *Client) stop(s State, err error) {
	c.mu.Lock()
	c.err = err
	c.mu.Unlock()

	c.setState(s)

	c.mu.Lock()
	defer c.mu.Unlock()

	for sub := range c.subs {
		c.endSubLocked(sub, ErrClosed)
	}
}

// loop is the owned goroutine: connect, run the session, back off, repeat.
func (c *Client) loop(ctx context.Context) {
	defer close(c.done)

	attempt := 0

	for {
		c.setState(StateConnecting)

		oc, err := c.connect(ctx, &attempt)

		switch {
		case ctx.Err() != nil:
			c.stop(StateClosed, nil)

			return
		case oc == outRevoked:
			c.stop(StateRevoked, ErrRevoked)

			return
		case oc == outFatal:
			c.stop(StateClosed, err)

			return
		}

		if err != nil {
			c.log.Warn("session ended", slog.Any("error", err))
		}

		d := c.delay(attempt)
		attempt++

		c.setState(StateBackoff)

		if c.cfg.Sleep(ctx, d) != nil {
			c.stop(StateClosed, nil)

			return
		}
	}
}

// delay is the wait before reconnect number attempt (0-based): base * 2^attempt capped at the
// maximum, then "equal jitter" (half fixed, half random) so devices that lost the hub together
// do not come back together.
func (c *Client) delay(attempt int) time.Duration {
	d := c.cfg.BackoffBase

	for range attempt {
		if d >= c.cfg.BackoffMax/2 {
			d = c.cfg.BackoffMax

			break
		}

		d *= 2
	}

	d = min(d, c.cfg.BackoffMax)

	return d/2 + time.Duration(c.cfg.Jitter()*float64(d/2))
}

func newID() string {
	var b [8]byte

	_, _ = rand.Read(b[:]) // never fails on supported platforms

	return "c-" + hex.EncodeToString(b[:])
}
