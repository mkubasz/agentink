package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/activation"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

var (
	errTooLarge = errors.New("session: frame too large")
	errNotText  = errors.New("session: not a text frame")
)

// conn is one device's socket. After the hello it has one writer goroutine (writeLoop),
// the only one that writes; the handler goroutine reads. Both are joined before serve returns.
type conn struct {
	hub    *Hub
	ws     *websocket.Conn
	device string          // the bearer device's name, "" on the local socket
	kind   string          // the token kind that decides which channel events the device sees
	reqCtx context.Context //nolint:containedctx // cancelled by the bearer middleware when the device is revoked
	log    *slog.Logger

	out        chan []byte
	quit       chan struct{}
	quitOnce   sync.Once
	byeCode    string
	byeReason  string
	revoked    chan struct{}
	revokeOnce sync.Once
	lastSeen   atomic.Int64
	writerDone chan struct{}

	rctx    context.Context //nolint:containedctx // the read side's lifetime, cancelled when the session ends
	cancel  context.CancelFunc
	writing atomic.Bool // the writer goroutine owns the shutdown path from here on

	actor string // who the slice sees: the bearer device, or the hello device id on the local socket
	act   *activation.Activation
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	device, kind := "", KindClient // the channel is the client's transport; the local socket is the owner's own client

	if d, ok := httpapi.RemoteDevice(r); ok {
		device = d.Name

		if d.Kind != "" {
			kind = d.Kind
		}
	} else if !httpapi.IsLocalSocket(r) {
		h.unauthorized(w)

		return
	}

	scope, ok := tenancy.FromContext(r.Context())
	if !ok {
		scope = tenancy.DefaultScope()
	}

	if h.isClosed() {
		httpapi.WriteError(w, http.StatusServiceUnavailable, errors.New("session: the hub is stopping"))

		return
	}

	// The socket holds its profile for as long as it lives, and a profile that does not exist is a
	// 404 before the upgrade: no session directory is made for it (Q9 = A).
	release, code, err := h.holdProfile(r.Context(), scope)
	if err != nil {
		httpapi.WriteError(w, code, err)

		return
	}

	defer release()

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}, OriginPatterns: h.cfg.OriginPatterns})
	if err != nil { // Accept has answered 4xx itself (Origin, upgrade headers)
		h.cfg.Logger.Info("session upgrade refused", slog.String("device", device))

		return
	}

	c := &conn{
		hub: h, ws: ws, device: device, kind: kind, reqCtx: r.Context(),
		log: h.cfg.Logger.With(slog.String("device", device), slog.String("profile", scope.Profile)),
		out: make(chan []byte, h.cfg.OutboundQueue), quit: make(chan struct{}), revoked: make(chan struct{}), writerDone: make(chan struct{}),
	}
	c.rctx, c.cancel = context.WithCancel(context.WithoutCancel(r.Context()))

	defer c.cancel()

	c.lastSeen.Store(h.cfg.Now().UnixNano())

	if !h.add(c) {
		c.refuse(ByeShutdown, "the hub is stopping")

		return
	}
	defer h.remove(c)

	c.run(scope)
}

// holdProfile takes the profile of scope from the host, or says which status to answer.
func (h *Hub) holdProfile(ctx context.Context, scope tenancy.Scope) (func(), int, error) {
	if h.cfg.Hold == nil {
		return func() {}, 0, nil
	}

	release, err := h.cfg.Hold(ctx, scope)

	switch {
	case err == nil:
		return release, 0, nil
	case errors.Is(err, ErrNoProfile):
		return nil, http.StatusNotFound, err
	default:
		return nil, http.StatusServiceUnavailable, err
	}
}

func (c *conn) run(scope tenancy.Scope) {
	defer func() { _ = c.ws.CloseNow() }()

	if c.ws.Subprotocol() != Subprotocol {
		c.refuse(ByeProtocolError, "subprotocol "+Subprotocol+" is required")

		return
	}

	c.ws.SetReadLimit(int64(c.hub.cfg.MaxFrame) * hardLimitFactor)

	rctx := c.rctx

	hello, code, reason := c.readHello(rctx, scope)
	if code != "" {
		c.refuse(code, reason)

		return
	}

	rt, release, err := c.hub.registry.Acquire(rctx, scope)
	if err != nil {
		c.log.Error("session: open profile", slog.Any("error", err))
		_ = c.ws.Close(websocket.StatusInternalError, "internal error")

		return
	}
	defer release()

	c.act = rt.act
	c.actor = c.device

	if c.actor == "" {
		c.actor = hello.Client.DeviceID
	}

	sub, replay, err := rt.act.SubscribeAs(rctx, hello.Client.DeviceID, c.kind, hello.Cursor)
	if err != nil {
		c.log.Error("session: subscribe", slog.Any("error", err))
		_ = c.ws.Close(websocket.StatusInternalError, "internal error")

		return
	}
	defer sub.Close()

	c.lastSeen.Store(c.hub.cfg.Now().UnixNano())
	c.writing.Store(true)

	if !c.write(marshal(welcomeOut{Type: typeWelcome, Version: protocolVersion, SessionID: newSessionID(c.hub.cfg.Now()), Profile: scope.Profile, Replay: string(replay), Head: sub.Head()})) {
		return
	}

	c.log.Info("session opened", slog.String("replay", string(replay)))

	go c.writeLoop(sub)

	c.readLoop(rctx)
	c.finish("", "")
	<-c.writerDone

	c.log.Info("session closed")
}

// readHello reads and checks the first frame. A non-empty code is the bye to send.
func (c *conn) readHello(ctx context.Context, scope tenancy.Scope) (helloFrame, string, string) {
	ctx, cancel := context.WithTimeout(ctx, c.hub.cfg.HelloTimeout)
	defer cancel()

	data, err := c.readFrame(ctx)
	if err != nil {
		code, reason := c.readFailure(err)

		return helloFrame{}, code, reason
	}

	if err := contracts.Validate(Contract, data); err != nil {
		return helloFrame{}, ByeProtocolError, "the first frame is not a valid message"
	}

	var env envelope
	if json.Unmarshal(data, &env) != nil || env.Type != typeHello {
		return helloFrame{}, ByeProtocolError, "the first frame must be hello"
	}

	var h helloFrame
	if err := json.Unmarshal(data, &h); err != nil || h.Version != protocolVersion {
		return helloFrame{}, ByeProtocolError, "unsupported protocol version"
	}

	if h.Profile != scope.Profile {
		if tenancy.IsBound(c.reqCtx) { // a token bound to a profile asked for another one
			return helloFrame{}, ByeUnauthorized, "the token is not bound to the profile in the hello"
		}

		return helloFrame{}, ByeProtocolError, "the hello profile differs from the profile of the request"
	}

	return h, "", ""
}

// readFailure maps a read error to the bye to try (the socket may be gone already).
func (c *conn) readFailure(err error) (string, string) {
	switch {
	case errors.Is(err, errTooLarge), websocket.CloseStatus(err) == websocket.StatusMessageTooBig:
		return ByeTooLarge, "a frame holds at most " + itoa(c.hub.cfg.MaxFrame) + " bytes"
	case errors.Is(err, errNotText):
		return ByeProtocolError, "frames are JSON text"
	default:
		return "", ""
	}
}

func (c *conn) readFrame(ctx context.Context) ([]byte, error) {
	typ, data, err := c.ws.Read(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // mapped by readFailure
	}

	if typ != websocket.MessageText {
		return nil, errNotText
	}

	if len(data) > c.hub.cfg.MaxFrame {
		return nil, errTooLarge
	}

	c.lastSeen.Store(c.hub.cfg.Now().UnixNano())

	return data, nil
}

func (c *conn) readLoop(ctx context.Context) {
	for {
		data, err := c.readFrame(ctx)
		if err != nil {
			if code, reason := c.readFailure(err); code != "" {
				c.finish(code, reason)
			}

			return
		}

		if !c.handle(ctx, data) {
			return
		}
	}
}

// handle answers one frame; false ends the loop.
func (c *conn) handle(ctx context.Context, data []byte) bool {
	if err := contracts.Validate(Contract, data); err != nil {
		c.finish(ByeProtocolError, "the frame is not a valid message")

		return false
	}

	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		c.finish(ByeProtocolError, "the frame is not JSON")

		return false
	}

	switch env.Type {
	case typeCommand:
		return c.handleCommand(ctx, data)
	case typePing:
		var p pingFrame
		if json.Unmarshal(data, &p) == nil {
			c.enqueue(marshal(pingOut{Type: typePong, Seq: p.Seq}))
		}

		return true
	case typePong:
		return true
	case typeBye:
		return false
	default:
		c.finish(ByeProtocolError, "unexpected "+env.Type)

		return false
	}
}

func (c *conn) handleCommand(ctx context.Context, data []byte) bool {
	var f commandFrame
	if err := json.Unmarshal(data, &f); err != nil {
		c.finish(ByeProtocolError, "the command is not valid")

		return false
	}

	ack, err := c.act.Send(ctx, activation.Command{Device: c.actor, ID: f.ID, Name: f.Name, ExpectedVersion: f.ExpectedVersion, Payload: f.Payload})

	switch {
	case errors.Is(err, activation.ErrClosed):
		c.finish(ByeShutdown, "the hub is stopping")

		return false
	case errors.Is(err, activation.ErrMailboxFull):
		c.enqueue(rejectedAck(f.ID, "busy", "the profile is busy; retry"))
	case err != nil:
		c.log.Error("session: command failed", slog.String("name", f.Name), slog.Any("error", err))
		c.enqueue(rejectedAck(f.ID, "internal_error", "the command failed"))
	default:
		c.enqueue(ackFrame(ack))
	}

	return true
}

// enqueue queues a frame for the writer; a full queue means a slow device and ends the session.
func (c *conn) enqueue(b []byte) {
	select {
	case c.out <- b:
	default:
		c.finish(ByeSlowConsumer, "the device does not read fast enough")
	}
}

// finish asks the writer to say bye (when code is set) and close. The first call wins.
func (c *conn) finish(code, reason string) {
	c.quitOnce.Do(func() {
		c.byeCode, c.byeReason = code, reason

		close(c.quit)

		if !c.writing.Load() {
			c.cancel() // still reading the hello: there is no writer to say bye, drop the socket
		}
	})
}

func (c *conn) markRevoked() {
	c.revokeOnce.Do(func() { close(c.revoked) })
	c.finish(ByeRevoked, "the device was revoked")
}

func (c *conn) writeLoop(sub *activation.Subscription) {
	defer close(c.writerDone)

	ticker := time.NewTicker(c.hub.cfg.PingInterval)
	defer ticker.Stop()

	var (
		events  = sub.Events()
		reqDone = c.reqCtx.Done()
		seq     uint64
	)

	for {
		select {
		case <-c.quit:
			c.sayBye()

			return
		case b := <-c.out:
			if !c.write(b) {
				return
			}
		case ev, ok := <-events:
			if !ok {
				events = nil

				c.eventsEnded(sub)

				continue
			}

			if !c.write(eventFrame(ev)) {
				return
			}
		case <-ticker.C:
			if time.Since(time.Unix(0, c.lastSeen.Load())) > heartbeatMisses*c.hub.cfg.PingInterval {
				c.finish("", "")

				continue
			}

			seq++

			if !c.write(marshal(pingOut{Type: typePing, Seq: seq})) {
				return
			}
		case <-reqDone:
			reqDone = nil

			c.finish(c.whyRequestEnded())
		}
	}
}

// whyRequestEnded names the reason the bearer middleware cancelled the request: the device
// was revoked, or the hub's own context ended as it shuts down. The revocation hook and the
// cancellation are not ordered, so it waits a moment for the hook before it decides.
func (c *conn) whyRequestEnded() (string, string) {
	timer := time.NewTimer(revokeGrace)
	defer timer.Stop()

	select {
	case <-c.revoked:
		return ByeRevoked, "the device was revoked"
	case <-c.hub.stopped:
		return ByeShutdown, "the hub is stopping"
	case <-timer.C:
		return ByeRevoked, "the device was revoked"
	}
}

func (c *conn) eventsEnded(sub *activation.Subscription) {
	switch err := sub.Err(); {
	case errors.Is(err, activation.ErrSlowConsumer):
		c.finish(ByeSlowConsumer, "the device does not read fast enough")
	case errors.Is(err, activation.ErrClosed):
		c.finish(ByeShutdown, "the hub is stopping")
	default:
		c.finish("", "")
	}
}

// write sends one text frame; false means the socket is gone.
func (c *conn) write(b []byte) bool {
	ctx, cancel := context.WithTimeout(context.Background(), c.hub.cfg.WriteTimeout)
	defer cancel()

	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		_ = c.ws.CloseNow()

		return false
	}

	return true
}

// sayBye writes the closing frame and closes the socket with the matching status.
func (c *conn) sayBye() {
	if c.byeCode != "" {
		c.write(byeFrame(c.byeCode, c.byeReason))
	}

	_ = c.ws.Close(closeStatus(c.byeCode), c.byeCode)
}

// refuse is sayBye before the writer goroutine exists.
func (c *conn) refuse(code, reason string) {
	c.finish(code, reason)
	c.sayBye()
}

func closeStatus(code string) websocket.StatusCode {
	switch code {
	case ByeProtocolError:
		return websocket.StatusProtocolError
	case ByeTooLarge:
		return websocket.StatusMessageTooBig
	case ByeSlowConsumer:
		return websocket.StatusTryAgainLater
	case ByeShutdown:
		return websocket.StatusGoingAway
	case ByeRevoked, ByeUnauthorized:
		return websocket.StatusPolicyViolation
	default:
		return websocket.StatusNormalClosure
	}
}
