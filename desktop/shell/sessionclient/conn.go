package sessionclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// profileHeader names the profile of the request (tenancy.ProfileHeader). It is not a secret.
const profileHeader = "X-AgentInk-Profile"

type outcome int

const (
	outReconnect outcome = iota
	outRevoked
	outFatal
)

// session is one welcomed connection: its writer queue and the time the hub was last heard.
type session struct {
	out      chan []byte
	lastSeen atomic.Int64
}

type result struct {
	ack Ack
	err error
}

// connect runs one connection from dial to end and says what to do next. It resets *attempt
// once the hub has welcomed the device.
func (c *Client) connect(ctx context.Context, attempt *int) (outcome, error) {
	ws, oc, err := c.dial(ctx)
	if ws == nil {
		return oc, err
	}

	defer func() { _ = ws.CloseNow() }()

	ws.SetReadLimit(int64(c.cfg.MaxFrame))

	if err := c.sendHello(ctx, ws); err != nil {
		return outReconnect, err
	}

	if oc, err = c.awaitWelcome(ctx, ws); err != nil || oc != outReconnect {
		return oc, err
	}

	*attempt = 0

	return c.run(ctx, ws)
}

// dial opens the socket. A nil conn comes with the outcome. The token is set here and nowhere
// else, only in the Authorization header.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, outcome, error) {
	dctx, cancel := context.WithTimeout(ctx, c.cfg.HelloTimeout)
	defer cancel()

	hdr := http.Header{profileHeader: {c.cfg.Profile}}
	if c.cfg.Token != "" {
		hdr.Set("Authorization", "Bearer "+c.cfg.Token)
	}

	ws, resp, err := websocket.Dial(dctx, c.cfg.URL, &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: []string{Subprotocol}, HTTPClient: c.cfg.HTTPClient})

	status := 0

	if resp != nil {
		status = resp.StatusCode

		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}

	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return nil, outRevoked, ErrRevoked
	case err != nil:
		return nil, outReconnect, fmt.Errorf("sessionclient: dial: %w", err)
	case ws.Subprotocol() != Subprotocol:
		_ = ws.CloseNow()

		return nil, outFatal, fmt.Errorf("%w: the hub did not accept subprotocol %s", ErrProtocol, Subprotocol)
	}

	return ws, outReconnect, nil
}

func (c *Client) sendHello(ctx context.Context, ws *websocket.Conn) error {
	h := helloFrame{
		Type: typeHello, Version: protocolVersion, Profile: c.cfg.Profile, Cursor: c.Cursor(),
		Client: helloClient{Kind: "client", Name: c.cfg.DeviceName, DeviceID: c.cfg.DeviceID},
	}

	b, err := marshal(h)
	if err != nil {
		return fmt.Errorf("sessionclient: hello: %w", err)
	}

	return c.write(ctx, ws, b)
}

func (c *Client) write(ctx context.Context, ws *websocket.Conn, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.WriteTimeout)
	defer cancel()

	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		return fmt.Errorf("sessionclient: write: %w", err)
	}

	return nil
}

func readFrame(ctx context.Context, ws *websocket.Conn) (inbound, error) {
	typ, data, err := ws.Read(ctx)
	if err != nil {
		return inbound{}, fmt.Errorf("sessionclient: read: %w", err)
	}

	if typ != websocket.MessageText {
		return inbound{}, fmt.Errorf("%w: a binary frame", ErrProtocol)
	}

	var f inbound
	if err := json.Unmarshal(data, &f); err != nil {
		return inbound{}, fmt.Errorf("%w: %w", ErrProtocol, err)
	}

	return f, nil
}

// awaitWelcome reads the answer to hello and applies its replay mode to the cursor.
func (c *Client) awaitWelcome(ctx context.Context, ws *websocket.Conn) (outcome, error) {
	hctx, cancel := context.WithTimeout(ctx, c.cfg.HelloTimeout)
	defer cancel()

	f, err := readFrame(hctx, ws)

	switch {
	case errors.Is(err, ErrProtocol):
		return outFatal, err
	case err != nil:
		return outReconnect, err
	case f.Type == typeBye:
		return byeOutcome(f), fmt.Errorf("sessionclient: the hub said bye %s: %s", f.Code, f.Reason)
	case f.Type != typeWelcome:
		return outFatal, fmt.Errorf("%w: expected welcome, got %q", ErrProtocol, f.Type)
	}

	switch f.Replay {
	case ReplayFromCursor:
	case ReplayNone, ReplayRefetch:
		// No usable history: the cursor is the hub's head when it names one, else empty, and the
		// UI refetches what the events would have said.
		c.setCursor(f.Head)

		if c.cfg.Refetch != nil {
			c.cfg.Refetch()
		}
	default:
		return outFatal, fmt.Errorf("%w: unknown replay %q", ErrProtocol, f.Replay)
	}

	return outReconnect, nil
}

func byeOutcome(f inbound) outcome {
	switch f.Code {
	case ByeRevoked, ByeUnauthorized:
		return outRevoked
	case ByeProtocolError, ByeTooLarge:
		return outFatal
	default: // slow_consumer, shutdown, unknown: try again
		return outReconnect
	}
}

// run is the ready phase: a writer and a heartbeat goroutine beside the reading loop, all joined
// before it returns.
func (c *Client) run(ctx context.Context, ws *websocket.Conn) (outcome, error) {
	s := &session{out: make(chan []byte, c.cfg.OutboundQueue)}
	s.lastSeen.Store(time.Now().UnixNano())

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()

	c.mu.Lock()
	c.sess = s
	c.mu.Unlock()

	c.setState(StateReady)

	var wg sync.WaitGroup

	wg.Go(func() { c.writer(sctx, ws, s) })
	wg.Go(func() { c.heartbeat(sctx, ws, s) })

	oc, err := c.readLoop(sctx, ws, s)

	cancel()

	_ = ws.CloseNow()

	wg.Wait()

	c.mu.Lock()
	c.sess = nil
	c.mu.Unlock()

	c.failPending(ErrDisconnected)

	return oc, err
}

func (c *Client) writer(ctx context.Context, ws *websocket.Conn, s *session) {
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-s.out:
			if err := c.write(ctx, ws, b); err != nil {
				_ = ws.CloseNow() // wakes the reader

				return
			}
		}
	}
}

// heartbeat pings the hub every interval and drops a hub that has been silent for three.
func (c *Client) heartbeat(ctx context.Context, ws *websocket.Conn, s *session) {
	t := time.NewTicker(c.cfg.PingInterval)
	defer t.Stop()

	var seq uint64

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if time.Since(time.Unix(0, s.lastSeen.Load())) > heartbeatMisses*c.cfg.PingInterval {
				c.log.Warn("the hub is silent; dropping the connection")

				_ = ws.CloseNow()

				return
			}

			seq++

			if b, err := marshal(seqFrame{Type: typePing, Seq: seq}); err == nil {
				s.offer(b)
			}
		}
	}
}

// offer queues a frame without blocking; false means the queue is full.
func (s *session) offer(b []byte) bool {
	select {
	case s.out <- b:
		return true
	default:
		return false
	}
}

func (c *Client) readLoop(ctx context.Context, ws *websocket.Conn, s *session) (outcome, error) {
	for {
		f, err := readFrame(ctx, ws)

		switch {
		case errors.Is(err, ErrProtocol):
			return outFatal, err
		case err != nil:
			return outReconnect, err
		}

		s.lastSeen.Store(time.Now().UnixNano())

		switch f.Type {
		case typeEvent:
			c.handleEvent(Event{ID: f.ID, Name: f.Name, Data: f.Data})
		case typeAck:
			c.resolve(f)
		case typePing:
			if b, err := marshal(seqFrame{Type: typePong, Seq: f.Seq}); err == nil {
				s.offer(b)
			}
		case typePong:
		case typeBye:
			return byeOutcome(f), fmt.Errorf("sessionclient: the hub said bye %s: %s", f.Code, f.Reason)
		default:
			return outFatal, fmt.Errorf("%w: unexpected %q", ErrProtocol, f.Type)
		}
	}
}

func (c *Client) setCursor(id string) {
	c.mu.Lock()
	c.cursor = id
	c.mu.Unlock()

	if err := c.cfg.Store.Save(id); err != nil {
		c.log.Warn("cursor not saved", slog.Any("error", err))
		c.recordErr(err)
	}
}

// handleEvent hands an event to the subscribers in arrival order, then moves the cursor. An event
// at or before the cursor is a duplicate (a replay overlapping live delivery) and is dropped:
// ULIDs sort in the order the hub made them.
func (c *Client) handleEvent(ev Event) {
	c.mu.Lock()
	dup := c.cursor != "" && ev.ID <= c.cursor
	c.mu.Unlock()

	if dup {
		return
	}

	c.deliver(ev)
	c.setCursor(ev.ID)
}

// resolve completes the pending command the ack answers.
func (c *Client) resolve(f inbound) {
	c.mu.Lock()
	ch, ok := c.pending[f.ID]
	delete(c.pending, f.ID)
	c.mu.Unlock()

	if ok {
		ch <- result{ack: f.ack()}
	}
}

func (c *Client) failPending(err error) {
	c.mu.Lock()
	pend := c.pending
	c.pending = map[string]chan result{}
	c.mu.Unlock()

	for _, ch := range pend {
		ch <- result{err: err}
	}
}

// Send asks the hub to run a command and returns its ack. A rejected or conflicting command is
// an Ack with that Status and a nil error; an error means no ack came: not connected, queue
// full, timeout, or the connection ended first (then the command may have run: ask again with
// the same ID to learn, or refetch). It never blocks on a full queue.
func (c *Client) Send(ctx context.Context, cmd Command) (Ack, error) {
	payload := json.RawMessage("{}")

	if cmd.Payload != nil {
		b, err := json.Marshal(cmd.Payload)
		if err != nil {
			return Ack{}, fmt.Errorf("sessionclient: command payload: %w", err)
		}

		payload = b
	}

	if cmd.ID == "" {
		cmd.ID = newID()
	}

	frame, err := marshal(commandFrame{Type: typeCommand, ID: cmd.ID, Name: cmd.Name, ExpectedVersion: cmd.ExpectedVersion, Payload: payload})
	if err != nil {
		return Ack{}, fmt.Errorf("sessionclient: command: %w", err)
	}

	ch := make(chan result, 1)

	if err := c.register(cmd.ID, ch, frame); err != nil {
		return Ack{}, err
	}

	tctx, cancel := context.WithTimeout(ctx, c.cfg.CommandTimeout)
	defer cancel()

	select {
	case r := <-ch:
		return r.ack, r.err
	case <-tctx.Done():
		c.mu.Lock()
		delete(c.pending, cmd.ID)
		c.mu.Unlock()

		if ctx.Err() == nil {
			return Ack{}, ErrTimeout
		}

		return Ack{}, fmt.Errorf("sessionclient: %w", ctx.Err())
	}
}

func (c *Client) register(id string, ch chan result, frame []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.sess == nil {
		return ErrNotReady
	}

	if _, dup := c.pending[id]; dup {
		return fmt.Errorf("sessionclient: command %q is already in flight", id)
	}

	if !c.sess.offer(frame) {
		return ErrQueueFull
	}

	c.pending[id] = ch

	return nil
}

// Subscription delivers the events of the channel in order. Read C until it closes, then Err.
type Subscription struct {
	// C carries the events. It is closed on Cancel, Close of the client, or when the reader
	// falls more than the buffer behind (Err is then ErrLagged: refetch, then subscribe again).
	C <-chan Event

	c    *Client
	ch   chan Event
	once sync.Once
	err  error
}

// Err is why C closed (nil after Cancel).
func (s *Subscription) Err() error {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()

	return s.err
}

// Cancel ends the subscription.
func (s *Subscription) Cancel() { s.c.endSub(s, nil) }

// Subscribe registers a subscriber for the events that arrive from now on.
func (c *Client) Subscribe() *Subscription {
	ch := make(chan Event, c.cfg.SubscriberBuffer)
	s := &Subscription{C: ch, c: c, ch: ch}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state == StateClosed || c.state == StateRevoked {
		s.err = ErrClosed
		s.once.Do(func() { close(ch) })

		return s
	}

	c.subs[s] = struct{}{}

	return s
}

func (c *Client) endSub(s *Subscription, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.endSubLocked(s, err)
}

func (c *Client) endSubLocked(s *Subscription, err error) {
	delete(c.subs, s)

	s.once.Do(func() {
		s.err = err

		close(s.ch)
	})
}

// deliver never blocks: a subscriber whose buffer is full is ended with ErrLagged.
func (c *Client) deliver(ev Event) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for s := range c.subs {
		select {
		case s.ch <- ev:
		default:
			c.endSubLocked(s, ErrLagged)
		}
	}
}
