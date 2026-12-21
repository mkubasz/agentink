package hostlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

// reconnectGrace is how long a machine counts as coming back after its link broke.
const reconnectGrace = time.Minute

// keepOutcomes is how many ended commands a late Wait can still ask about.
const keepOutcomes = 1000

// Config wires the slice.
type Config struct {
	Hosts   *domain.Hosts
	Dir     string          // holds a directory for each machine
	Sinks   map[string]Sink // by the kind of item
	Settled Settled         // optional
	Listed  Listed          // optional
	// Connected is told that a machine's stream got its Hello; optional. It
	// must not block.
	Connected func(host string)
	Now       func() time.Time
	Logger    *slog.Logger
}

// Handler is the hub's end of every machine's link.
type Handler struct {
	hosts   *domain.Hosts
	store   store
	sinks   map[string]Sink
	settled Settled
	listed  Listed
	now     func() time.Time
	logger  *slog.Logger

	connected func(host string)

	mu    sync.Mutex
	links map[string]*link
	epoch string // of the hub's own numbers, made with the first command
	next  uint64

	waitMu  sync.Mutex
	waiters map[string][]chan Outcome
	ended   map[string]Outcome
	order   []string // of ended, oldest first
}

// link is one machine's. Its locks are taken in the order they stand here.
type link struct {
	settling sync.Mutex // one batch, or one ended command, at a time

	mu     sync.Mutex
	record record
	queue  domain.Queue
	stream *stream // the open one
}

func newLink() *link { return &link{record: record{Cursors: domain.Cursors{}}} }

// New reads what earlier starts left in cfg.Dir.
func New(cfg Config) (*Handler, error) {
	h := &Handler{
		hosts: cfg.Hosts, store: store{dir: cfg.Dir}, sinks: cfg.Sinks, settled: cfg.Settled, listed: cfg.Listed, now: cfg.Now, logger: cfg.Logger,
		connected: cfg.Connected, waiters: map[string][]chan Outcome{}, ended: map[string]Outcome{},
	}

	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	if h.settled == nil {
		h.settled = func(context.Context, string, *hostpb.Command, Outcome) error { return nil }
	}

	links, err := h.store.load()
	h.links = links

	return h, err
}

func (h *Handler) link(host string) *link {
	h.mu.Lock()
	defer h.mu.Unlock()

	l, ok := h.links[host]
	if !ok {
		l = newLink()
		h.links[host] = l
	}

	return l
}

// Enqueue stores a command and returns its id at once. It goes out now, or when
// the machine connects.
func (h *Handler) Enqueue(_ context.Context, host string, cmd *hostpb.Command) (string, error) {
	l := h.link(host)

	l.mu.Lock()
	defer l.mu.Unlock()

	// Looked at under the lock, so that a revoke finds every command it has to end.
	if r, ok := h.hosts.Get(host); !ok || r.Revoked {
		return "", fmt.Errorf("%w: %q", ErrNoHost, host)
	}

	now := h.now()
	cmd.Id, cmd.Seq = eventlog.NewIDAfter(l.queue.LastID(), now), h.number(now)
	queued := domain.Queued{At: now.Round(0), Command: cmd}

	if err := h.store.saveCommand(host, queued); err != nil {
		return "", err
	}

	l.queue.Add(queued)
	l.stream.signal()

	return cmd.GetId(), nil
}

// Waiting is the commands to a machine that have not ended yet, oldest first.
func (h *Handler) Waiting(host string) []*hostpb.Command {
	h.mu.Lock()
	l, ok := h.links[host]
	h.mu.Unlock()

	if !ok {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	queued, _ := l.queue.After(0)
	out := make([]*hostpb.Command, 0, len(queued))

	for _, c := range queued {
		out = append(out, c.Command)
	}

	return out
}

// number gives the next number. Numbers of all machines come from one row; each
// machine sees it with holes.
func (h *Handler) number(now time.Time) *hostpb.Seq {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.epoch == "" {
		h.epoch = eventlog.NewID(now)
	}

	h.next++

	return &hostpb.Seq{Epoch: h.epoch, N: h.next}
}

// Wait returns how a command ended. It returns ctx's error when ctx ends first:
// the command then still waits.
func (h *Handler) Wait(ctx context.Context, host, id string) (Outcome, error) {
	ch := make(chan Outcome, 1)

	h.waitMu.Lock()

	if out, ok := h.ended[id]; ok {
		h.waitMu.Unlock()

		return out, nil
	}

	h.waiters[id] = append(h.waiters[id], ch)
	h.waitMu.Unlock()

	defer h.stopWaiting(id, ch)

	l := h.link(host)

	l.mu.Lock()
	_, waits := l.queue.Find(id)
	l.mu.Unlock()

	if !waits {
		// It may have ended between the two looks.
		select {
		case out := <-ch:
			return out, nil
		default:
			return Outcome{}, fmt.Errorf("%w: %s", ErrNoCommand, id)
		}
	}

	select {
	case out := <-ch:
		return out, nil
	case <-ctx.Done():
		return Outcome{}, fmt.Errorf("hostlink: command %s: %w", id, ctx.Err())
	}
}

func (h *Handler) stopWaiting(id string, ch chan Outcome) {
	h.waitMu.Lock()
	defer h.waitMu.Unlock()

	rest := slices.DeleteFunc(h.waiters[id], func(c chan Outcome) bool { return c == ch })
	if len(rest) == 0 {
		delete(h.waiters, id)

		return
	}

	h.waiters[id] = rest
}

// end settles a command: whoever asked for it hears first, then it is forgotten.
// The caller holds l.settling, so a command ends once.
func (h *Handler) end(ctx context.Context, host string, l *link, id string, out Outcome) (known bool, err error) {
	l.mu.Lock()
	c, ok := l.queue.Find(id)
	l.mu.Unlock()

	if !ok {
		return false, nil
	}

	if err := h.settled(ctx, host, c.Command, out); err != nil {
		return true, fmt.Errorf("hostlink: the end of command %s: %w", id, err)
	}

	if err := h.store.removeCommand(host, id); err != nil {
		return true, err
	}

	// Waiters first: one that does not find the command any more must find this.
	h.waitMu.Lock()
	defer h.waitMu.Unlock()

	h.ended[id] = out
	h.order = append(h.order, id)

	if len(h.order) > keepOutcomes {
		delete(h.ended, h.order[0])
		h.order = h.order[1:]
	}

	for _, ch := range h.waiters[id] {
		select {
		case ch <- out:
		default:
		}
	}

	l.mu.Lock()
	l.queue.Remove(id)
	l.mu.Unlock()

	return true, nil
}

// HandleEvent keeps open streams in step with the registrations. A machine that
// lost its place loses the stream and the commands that waited for it.
func (h *Handler) HandleEvent(ctx context.Context, e eventlog.Envelope) error {
	var about struct {
		Name string `json:"name"`
	}

	if err := json.Unmarshal(e.Data, &about); err != nil {
		return fmt.Errorf("hostlink: %s: %w", e.Type, err)
	}

	l := h.link(about.Name)

	switch e.Type {
	case domain.EventHostProjectsSet:
		l.mu.Lock()
		l.stream.signal()
		l.mu.Unlock()
	case domain.EventHostJoined:
		l.endStream(errReplaced) // it was opened with the token before this one

		return h.forgetState(about.Name, l)
	case domain.EventHostRevoked:
		l.endStream(errRevoked)

		return h.dropCommands(ctx, about.Name, l)
	}

	return nil
}

// forgetState drops what the machine said of itself before it joined: the name may
// belong to another machine now. What was settled stays, as does its spool.
func (h *Handler) forgetState(host string, l *link) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.record = record{Cursors: l.record.Cursors, Refusals: l.record.Refusals, Dismissed: l.record.Dismissed, Left: l.record.Left}

	return h.save(host, l)
}

// Recover ends the commands of machines that are not registered any more: the hub
// may have stopped halfway through a revoke. Call it after the replay and before
// machines can call, or the next registration of the name would get them.
func (h *Handler) Recover(ctx context.Context) error {
	h.mu.Lock()
	links := maps.Clone(h.links)
	h.mu.Unlock()

	for host, l := range links {
		if r, ok := h.hosts.Get(host); ok && !r.Revoked {
			continue
		}

		if err := h.dropCommands(ctx, host, l); err != nil {
			return err
		}
	}

	return nil
}

func (h *Handler) dropCommands(ctx context.Context, host string, l *link) error {
	l.settling.Lock()
	defer l.settling.Unlock()

	l.mu.Lock()

	waiting, _ := l.queue.After(0)
	l.record.Left = idsOf(waiting)

	var err error
	if len(waiting) > 0 {
		err = h.save(host, l)
	}

	l.mu.Unlock()

	// They end now also when the disk did not take the list.
	return errors.Join(err, h.endLeft(ctx, host, l))
}

func idsOf(cmds []domain.Queued) []string {
	ids := make([]string, 0, len(cmds))
	for _, c := range cmds {
		ids = append(ids, c.Command.GetId())
	}

	return ids
}

// endLeft ends the commands of a revoked registration. When that failed it is done
// again before a machine gets a stream, since that may be another machine with the
// same name, also after a restart of the hub. The caller holds l.settling.
func (h *Handler) endLeft(ctx context.Context, host string, l *link) error {
	l.mu.Lock()
	left := l.record.Left
	l.mu.Unlock()

	if len(left) == 0 {
		return nil
	}

	if err := h.endAll(ctx, host, l, left, "host revoked"); err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.record.Left = nil

	return h.save(host, l)
}

func (h *Handler) endAll(ctx context.Context, host string, l *link, ids []string, reason string) error {
	for _, id := range ids {
		if _, err := h.end(ctx, host, l, id, Outcome{State: Refused, Reason: reason}); err != nil {
			return err
		}
	}

	return nil
}

// Fill adds to a machine's view what the link knows of it.
func (h *Handler) Fill(v *api.Host) {
	l := h.link(v.Name)

	l.mu.Lock()
	defer l.mu.Unlock()

	r, open := l.record, l.stream != nil
	if open {
		r.LastSeen = h.now()
	}

	if !r.LastSeen.IsZero() {
		v.LastSeen = r.LastSeen.UTC().Format(api.HostTime)
	}

	v.Limit, v.WaitingItems = r.Limit, r.Waiting
	v.Warnings = append(v.Warnings, r.Warnings...)
	v.Attention = append(v.Attention, r.attention()...)

	if r.Version != "" {
		v.Version = r.Version
	}

	if v.Reach != api.HostUnknown {
		return // what the registration says goes first
	}

	switch {
	case open:
		v.Reach = api.HostConnected
	case h.now().Sub(r.LastSeen) < reconnectGrace:
		v.Reach = api.HostReconnecting
	}
}

// see takes what the machine says about itself. The caller holds l.mu.
func (h *Handler) see(l *link, st *hostpb.HostState) {
	l.record.LastSeen = h.now().UTC().Round(0)

	if st == nil {
		return
	}

	r := &l.record
	r.Version, r.Limit = oneLine(st.GetVersion(), maxWord), int(st.GetLimit())
	r.Waiting = int(min(st.GetWaitingItems(), maxCount))
	r.Warnings = nil

	for _, w := range st.GetWarnings()[:min(len(st.GetWarnings()), maxWarnings)] {
		r.Warnings = append(r.Warnings, oneLine(w, maxWord))
	}

	r.sawRefused(st.GetRefused())
}

// save writes the record. The caller holds l.mu.
func (h *Handler) save(host string, l *link) error { return h.store.saveRecord(host, l.record) }

// A machine's own words are data: they end in the panel and in a terminal.
const (
	maxWord     = 64
	maxReason   = 300
	maxWarnings = 20
	maxCount    = 1 << 40
)

// OneLine makes a machine's words fit to be shown: one line of limit runes, without
// control characters.
func OneLine(s string, limit int) string { return oneLine(s, limit) }

func oneLine(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		// Cf holds the characters that turn the direction of the text around.
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, "?"))

	return textclip.Head(s, limit)
}
