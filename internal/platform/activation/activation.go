// Package activation gives one identity (a profile, a mission) one mailbox: the
// commands that reach it run one at a time, in order, against the version the
// sender expected, and the events they make fan out to every attached device
// with a replay of what a reconnecting device missed (INK-68, ADR 0067).
//
// It is the actor idea without a framework. The durable truth stays in the
// [Log] (the project's events.jsonl in the hub); an activation owns the order.
package activation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
)

// Errors of the package.
var (
	// ErrClosed says that the activation is stopped.
	ErrClosed = errors.New("activation: closed")
	// ErrMailboxFull says that the mailbox has no room; the sender may retry later.
	ErrMailboxFull = errors.New("activation: mailbox full")
	// ErrSlowConsumer is the error of a subscription dropped because its device
	// did not read fast enough. The device reconnects and resumes from its cursor.
	ErrSlowConsumer = errors.New("activation: slow consumer")
	// ErrCursorUnknown is what a [Log] returns when it does not know the id the
	// reader asked to continue after.
	ErrCursorUnknown = errors.New("activation: cursor unknown")
)

// Default sizes; see [WithMailbox] and [WithSubscriberBuffer].
const (
	defaultMailbox    = 256
	defaultSubscriber = 64
	defaultDedupe     = 1024
)

// Event is one event of the identity's log. ID is a ULID and the replay cursor.
type Event struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
	// Audience lists the token kinds that may see the event; the log keeps it, fan-out and replay
	// filter by the subscriber's kind. Empty means every kind (no restriction). It is never part of
	// what a device receives.
	Audience []string `json:"-"`
}

// visibleTo says whether a subscriber of the given kind may see the event.
func (e Event) visibleTo(kind string) bool {
	return len(e.Audience) == 0 || slices.Contains(e.Audience, kind)
}

// Command is what a device sends. ExpectedVersion, when set, must equal the
// number of events the identity holds, or the command is a conflict.
type Command struct {
	// Device names the device that sent the command (the bearer device's name).
	Device          string
	ID              string
	Name            string
	ExpectedVersion *uint64
	Payload         json.RawMessage
}

// Status is the outcome of a command; the values are the ack statuses of the
// session contract (contracts/session/v1/message.schema.json).
type Status string

// Statuses of an [Ack].
const (
	StatusAccepted Status = "accepted"
	StatusRejected Status = "rejected"
	StatusConflict Status = "conflict"
)

// ErrorInfo is the error of a rejected or conflicting command.
type ErrorInfo struct {
	Code    string
	Message string
}

// Ack answers one command. Version is the version of the identity after it.
type Ack struct {
	ID      string
	Status  Status
	Version uint64
	Error   *ErrorInfo
}

// RejectionError is the error a [Decide] function returns to refuse a command; the
// activation turns it into a rejected [Ack]. Any other error fails the command.
type RejectionError struct {
	Code    string
	Message string
}

func (r *RejectionError) Error() string { return "activation: rejected: " + r.Code + ": " + r.Message }

// Decide turns a command into events, given the version it is applied at. It is
// the pure decision of the context (ADR 0001); it runs on the mailbox goroutine,
// never twice at once.
type Decide func(ctx context.Context, version uint64, cmd Command) ([]Event, error)

// Effect is the side effect of an accepted command: it runs on the mailbox goroutine after
// [Decide] accepted the command and before the events are appended, so a refusal
// ([RejectionError]) leaves the log and the version untouched. It is how a command reaches
// a slice of a context (ADR 0001) while the decision itself stays pure. Another error fails
// the command. If the append fails after the effect ran, the effect has happened: an effect
// must be safe to see again (the slices refuse a second answer to one question).
type Effect func(ctx context.Context, cmd Command, events []Event) error

// Log is the durable source of truth of one identity.
type Log interface {
	// Append adds events at the end. The activation calls it from one goroutine.
	Append(ctx context.Context, events []Event) error
	// ReadAfter returns the events after the one with the given id, or all of
	// them when afterID is empty. It returns ErrCursorUnknown for an unknown id.
	ReadAfter(ctx context.Context, afterID string) ([]Event, error)
}

// Replay says how a subscription catches up.
type Replay string

// Replay modes; the values are those of the session contract's welcome message.
const (
	// ReplayNone: the device has no cursor, it starts live.
	ReplayNone Replay = "none"
	// ReplayFromCursor: the events after the cursor are sent first.
	ReplayFromCursor Replay = "from_cursor"
	// ReplayRefetch: the cursor is unknown (too old); the device refetches its
	// projections and continues live.
	ReplayRefetch Replay = "refetch"
)

// Option tunes an Activation.
type Option func(*Activation)

// WithMailbox sets how many commands may wait. The default is 256.
func WithMailbox(n int) Option {
	return func(a *Activation) { a.mailboxSize = max(n, 1) }
}

// WithSubscriberBuffer sets how many live events a device may lag behind before
// it is dropped as a slow consumer. The default is 64.
func WithSubscriberBuffer(n int) Option {
	return func(a *Activation) { a.subBuffer = max(n, 1) }
}

// WithDedupWindow sets how many accepted commands the activation remembers, for all its devices
// together (the oldest is forgotten first). A command whose device and id were accepted inside the
// window is not run again: its first ack is returned. The default is 1024. The memory is kept in
// process; after a restart the window is empty.
func WithDedupWindow(n int) Option {
	return func(a *Activation) { a.dedupeSize = max(n, 1) }
}

// WithEffect sets the [Effect] of accepted commands.
func WithEffect(fn Effect) Option {
	return func(a *Activation) { a.effect = fn }
}

// Activation is the mailbox of one identity.
type Activation struct {
	id     string
	log    Log
	decide Decide
	effect Effect

	mailboxSize int
	subBuffer   int
	dedupeSize  int
	mailbox     chan request

	ctx       context.Context //nolint:containedctx // the activation's own lifetime, cancelled by Close
	cancel    context.CancelFunc
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once

	// version, last and the dedupe memory belong to the run goroutine. last is the id of the
	// newest event of the log.
	version uint64
	last    string
	seen    map[dedupeKey]seenCommand
	seenQ   []dedupeKey // oldest first, a ring of dedupeSize entries
	seenAt  int

	mu   sync.Mutex
	subs map[*Subscription]struct{}
}

// request is one item of the mailbox: a command or a subscription.
type request struct {
	emit  func(version uint64) []Event
	cmd   *Command
	reply chan outcome
	sub   *subscribeRequest
}

// dedupeKey names a command by the device that sent it and its id.
type dedupeKey struct{ device, id string }

type seenCommand struct {
	name string
	ack  Ack
}

type outcome struct {
	ack    Ack
	sub    *Subscription
	replay Replay
	err    error
}

type subscribeRequest struct {
	device string
	kind   string
	cursor string

	mu        sync.Mutex
	abandoned bool
	sub       *Subscription
}

// New loads the identity's log and starts its mailbox goroutine. ctx bounds the
// activation's lifetime together with [Activation.Close].
func New(ctx context.Context, id string, log Log, decide Decide, opts ...Option) (*Activation, error) {
	a := &Activation{
		id:          id,
		log:         log,
		decide:      decide,
		mailboxSize: defaultMailbox,
		subBuffer:   defaultSubscriber,
		dedupeSize:  defaultDedupe,
		seen:        map[dedupeKey]seenCommand{},
		stop:        make(chan struct{}),
		done:        make(chan struct{}),
		subs:        map[*Subscription]struct{}{},
	}

	for _, opt := range opts {
		opt(a)
	}

	existing, err := log.ReadAfter(ctx, "")
	if err != nil {
		return nil, err
	}

	a.version = uint64(len(existing))

	if len(existing) > 0 {
		a.last = existing[len(existing)-1].ID
	}

	a.mailbox = make(chan request, a.mailboxSize)
	a.ctx, a.cancel = context.WithCancel(context.WithoutCancel(ctx))

	go a.run()

	return a, nil
}

// ID is the identity the activation serves.
func (a *Activation) ID() string { return a.id }

// Send puts a command in the mailbox and waits for its ack. It returns
// ErrMailboxFull at once when there is no room, and ErrClosed once the
// activation stopped. If ctx ends first the command may still run.
func (a *Activation) Send(ctx context.Context, cmd Command) (Ack, error) {
	out, err := a.enqueue(ctx, request{cmd: &cmd})
	if err != nil {
		return Ack{}, err
	}

	return out.ack, out.err
}

// Subscribe attaches a device. With a cursor it first receives the events after
// it; without one it starts live. The call is ordered with the commands, so no
// event falls between the replay and the live stream.
func (a *Activation) Subscribe(ctx context.Context, device, cursor string) (*Subscription, Replay, error) {
	return a.SubscribeAs(ctx, device, "", cursor)
}

// SubscribeAs is Subscribe for a device of the given token kind: it sees only the events whose
// [Event.Audience] is empty or names the kind, live and in the replay. A subscriber without a kind
// sees only the events that have no audience restriction.
func (a *Activation) SubscribeAs(ctx context.Context, device, kind, cursor string) (*Subscription, Replay, error) {
	sr := &subscribeRequest{device: device, kind: kind, cursor: cursor}

	out, err := a.enqueue(ctx, request{sub: sr})
	if err != nil {
		sr.mu.Lock()
		sr.abandoned = true
		sub := sr.sub
		sr.mu.Unlock()

		if sub != nil {
			sub.Close()
		}

		return nil, "", err
	}

	return out.sub, out.replay, out.err
}

// Emit appends events the hub itself makes (a domain event bridged onto the channel), in order
// with the commands: build runs on the mailbox goroutine with the current version and returns
// the events, which are appended and fanned out like a command's. It returns ErrMailboxFull at
// once when there is no room, and ErrClosed once the activation stopped.
func (a *Activation) Emit(ctx context.Context, build func(version uint64) []Event) error {
	out, err := a.enqueue(ctx, request{emit: build})
	if err != nil {
		return err
	}

	return out.err
}

func (a *Activation) enqueue(ctx context.Context, req request) (outcome, error) {
	select {
	case <-a.stop:
		return outcome{}, ErrClosed
	default:
	}

	req.reply = make(chan outcome, 1)

	select {
	case a.mailbox <- req:
	default:
		return outcome{}, ErrMailboxFull
	}

	select {
	case out := <-req.reply:
		return out, nil
	case <-ctx.Done():
		return outcome{}, ctx.Err()
	case <-a.done:
		return outcome{}, ErrClosed
	}
}

// Close stops the mailbox, ends every subscription and waits for the goroutine.
// It is safe to call more than once.
func (a *Activation) Close() error {
	a.closeOnce.Do(func() {
		close(a.stop)
		a.cancel()
	})

	<-a.done

	return nil
}

func (a *Activation) run() {
	defer close(a.done)
	defer a.closeSubscribers()

	for {
		select {
		case <-a.stop:
			return
		case req := <-a.mailbox:
			a.handle(req)
		}
	}
}

func (a *Activation) handle(req request) {
	switch {
	case req.emit != nil:
		req.reply <- outcome{err: a.appendEmitted(req.emit(a.version))}
	case req.cmd != nil:
		ack, err := a.apply(*req.cmd)
		req.reply <- outcome{ack: ack, err: err}
	case req.sub != nil:
		sub, replay, err := a.attach(req.sub)
		req.reply <- outcome{sub: sub, replay: replay, err: err}
	}
}

func (a *Activation) appendEmitted(events []Event) error {
	if len(events) == 0 {
		return nil
	}

	if err := a.log.Append(a.ctx, events); err != nil {
		return err
	}

	a.version += uint64(len(events))
	a.last = events[len(events)-1].ID
	a.fanOut(events)

	return nil
}

func (a *Activation) apply(cmd Command) (Ack, error) {
	if first, ok := a.replayed(cmd); ok {
		return first, nil
	}

	ack := Ack{ID: cmd.ID, Version: a.version}

	if cmd.ExpectedVersion != nil && *cmd.ExpectedVersion != a.version {
		ack.Status = StatusConflict
		ack.Error = &ErrorInfo{Code: "version_conflict", Message: "the identity moved on; reload and retry"}

		return ack, nil
	}

	events, err := a.decide(a.ctx, a.version, cmd)

	var rejection *RejectionError
	if errors.As(err, &rejection) {
		ack.Status = StatusRejected
		ack.Error = &ErrorInfo{Code: rejection.Code, Message: rejection.Message}

		return ack, nil
	}

	if err != nil {
		return Ack{}, err
	}

	if a.effect != nil {
		err := a.effect(a.ctx, cmd, events)

		if errors.As(err, &rejection) {
			ack.Status = StatusRejected
			ack.Error = &ErrorInfo{Code: rejection.Code, Message: rejection.Message}

			return ack, nil
		}

		if err != nil {
			return Ack{}, err
		}
	}

	if len(events) > 0 {
		if err := a.log.Append(a.ctx, events); err != nil {
			return Ack{}, err
		}

		a.version += uint64(len(events))
		a.last = events[len(events)-1].ID
		a.fanOut(events)
	}

	ack.Status = StatusAccepted
	ack.Version = a.version
	a.remember(cmd, ack)

	return ack, nil
}

// replayed returns the first ack of a command the activation already accepted (same device, same
// id): a resend after a lost ack runs nothing a second time. An id reused for a different command
// name is refused rather than answered with the other command's ack.
func (a *Activation) replayed(cmd Command) (Ack, bool) {
	if cmd.ID == "" || cmd.Device == "" {
		return Ack{}, false
	}

	s, ok := a.seen[dedupeKey{cmd.Device, cmd.ID}]
	if !ok {
		return Ack{}, false
	}

	if s.name != cmd.Name {
		reused := &ErrorInfo{Code: "command_id_reused", Message: "this command id was used for another command; use a new id"}

		return Ack{ID: cmd.ID, Status: StatusRejected, Version: a.version, Error: reused}, true
	}

	return s.ack, true
}

// remember keeps an accepted command's ack for [Activation.replayed]; the oldest entry goes when
// the window is full. Rejections and conflicts are not kept: they changed nothing, so running the
// command again is harmless and may now succeed.
func (a *Activation) remember(cmd Command, ack Ack) {
	if cmd.ID == "" || cmd.Device == "" {
		return
	}

	k := dedupeKey{cmd.Device, cmd.ID}

	if len(a.seenQ) < a.dedupeSize {
		a.seenQ = append(a.seenQ, k)
	} else {
		delete(a.seen, a.seenQ[a.seenAt])
		a.seenQ[a.seenAt] = k
		a.seenAt = (a.seenAt + 1) % a.dedupeSize
	}

	a.seen[k] = seenCommand{name: cmd.Name, ack: ack}
}

func (a *Activation) attach(req *subscribeRequest) (*Subscription, Replay, error) {
	req.mu.Lock()
	if req.abandoned {
		req.mu.Unlock()

		return nil, "", context.Canceled
	}
	req.mu.Unlock()

	replay := ReplayNone

	var missed []Event

	if req.cursor != "" {
		events, err := a.log.ReadAfter(a.ctx, req.cursor)

		switch {
		case errors.Is(err, ErrCursorUnknown):
			replay = ReplayRefetch
		case err != nil:
			return nil, "", err
		default:
			replay = ReplayFromCursor
			missed = slices.DeleteFunc(events, func(ev Event) bool { return !ev.visibleTo(req.kind) })
		}
	}

	sub := &Subscription{
		device: req.device,
		kind:   req.kind,
		owner:  a,
		head:   a.last,
		ch:     make(chan Event, len(missed)+a.subBuffer),
	}

	for _, ev := range missed {
		sub.ch <- ev
	}

	req.mu.Lock()
	if req.abandoned {
		req.mu.Unlock()

		return nil, "", context.Canceled
	}

	a.mu.Lock()
	a.subs[sub] = struct{}{}
	a.mu.Unlock()

	req.sub = sub
	req.mu.Unlock()

	return sub, replay, nil
}

func (a *Activation) fanOut(events []Event) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for sub := range a.subs {
		for _, ev := range events {
			if !ev.visibleTo(sub.kind) {
				continue
			}

			select {
			case sub.ch <- ev:
			default:
				a.dropLocked(sub, ErrSlowConsumer)
			}

			if sub.closed {
				break
			}
		}
	}
}

func (a *Activation) closeSubscribers() {
	a.mu.Lock()
	defer a.mu.Unlock()

	for sub := range a.subs {
		a.dropLocked(sub, ErrClosed)
	}
}

// dropLocked ends a subscription; a.mu must be held.
func (a *Activation) dropLocked(sub *Subscription, err error) {
	if sub.closed {
		return
	}

	sub.closed = true
	sub.err = err

	delete(a.subs, sub)
	close(sub.ch)
}

// Subscription is one device's stream of events.
type Subscription struct {
	device string
	kind   string
	owner  *Activation
	head   string
	ch     chan Event

	// closed and err are guarded by owner.mu.
	closed bool
	err    error
}

// Head is the id of the newest event of the log at the moment the device attached, or "" for an
// empty log. Every event after it reaches the device live, so a device that starts from nothing or
// refetches can adopt it as its cursor.
func (s *Subscription) Head() string { return s.head }

// Device is the id the device gave when it subscribed.
func (s *Subscription) Device() string { return s.device }

// Events is the stream: replayed events first, then live ones. It is closed when
// the subscription ends; [Subscription.Err] says why.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Err says why the stream ended: nil after [Subscription.Close], ErrSlowConsumer
// or ErrClosed otherwise. It is meaningful once Events is closed.
func (s *Subscription) Err() error {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()

	return s.err
}

// Close detaches the device. It is safe to call more than once.
func (s *Subscription) Close() {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()

	s.owner.dropLocked(s, nil)
}
