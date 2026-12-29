package outbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The three event types of an intent's life. They belong to the hub, not to
// the browser: the panel never lists them.
const (
	EventIntent    = "OutboxIntentRecorded"
	EventAttempted = "OutboxAttempted"
	EventCompleted = "OutboxCompleted"

	// TypePrefix starts the name of every outbox event type.
	TypePrefix = "Outbox"
)

// Outcome is how an intent ended.
type Outcome string

// The outcomes of a completed intent.
const (
	Done    Outcome = "done"
	Failed  Outcome = "failed"
	Unknown Outcome = "unknown" // attempted, and the process ended before the result
)

// Publisher appends an event to the log and fans it out.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Intent is one effect that was decided: what it is, and how far it got.
type Intent struct {
	ID          string
	Kind        string
	Key         string // the ID of the event that caused it, or a unique retry key
	Target      string
	Project     string
	Payload     json.RawMessage
	CausationID string
	Attempted   bool
	Completed   bool
	Outcome     Outcome
	Reason      string
}

// Request asks for an intent to be recorded.
type Request struct {
	Key         string
	Project     string
	Target      string
	Payload     json.RawMessage
	CausationID string
}

// Effect performs the side effect of an intent and says how it went.
type Effect func(context.Context, Intent) (Outcome, string)

// Handlers tell Recover what to do with what the restart found.
type Handlers struct {
	// Redo starts an intent whose effect never began. It may run the effect
	// later and elsewhere (a queue); the executor refuses a second Begin.
	Redo func(context.Context, Intent)
	// Unknown settles an intent that was attempted and never completed.
	Unknown func(context.Context, Intent) (Outcome, string)
}

// Options configures an Executor.
type Options struct {
	Kind  string
	Bus   Publisher
	Now   func() time.Time
	NewID func(time.Time) string
}

// Executor keeps the state of one kind of intent and writes its events. It is
// safe for concurrent use. Apply rebuilds the state from the log on start.
type Executor struct {
	kind  string
	bus   Publisher
	now   func() time.Time
	newID func(time.Time) string

	mu      sync.Mutex
	byID    map[string]*Intent
	byKey   map[string]string
	redrove map[string]bool
}

// New returns an executor for one kind of intent.
func New(o Options) *Executor {
	x := &Executor{
		kind: o.Kind, bus: o.Bus, now: o.Now, newID: o.NewID,
		byID: map[string]*Intent{}, byKey: map[string]string{}, redrove: map[string]bool{},
	}
	if x.now == nil {
		x.now = time.Now
	}

	if x.newID == nil {
		x.newID = eventlog.NewID
	}

	return x
}

type intentData struct {
	Kind    string          `json:"kind"`
	Key     string          `json:"key"`
	Target  string          `json:"target"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type attemptData struct {
	IntentID string `json:"intent_id"`
}

type completedData struct {
	IntentID string  `json:"intent_id"`
	Outcome  Outcome `json:"outcome"`
	Reason   string  `json:"reason,omitempty"`
}

// Apply is the replay-safe projection: subscribe it to the three event types.
func (x *Executor) Apply(e eventlog.Envelope) error {
	switch e.Type {
	case EventIntent:
		var d intentData
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return fmt.Errorf("outbox: intent %s: %w", e.ID, err)
		}

		if d.Kind != x.kind {
			return nil
		}

		x.mu.Lock()
		defer x.mu.Unlock()

		if _, known := x.byKey[d.Key]; known {
			return nil
		}

		x.byID[e.ID] = &Intent{ID: e.ID, Kind: d.Kind, Key: d.Key, Target: d.Target, Project: e.Project, Payload: d.Payload, CausationID: e.CausationID}
		x.byKey[d.Key] = e.ID
	case EventAttempted:
		var d attemptData
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return fmt.Errorf("outbox: attempt %s: %w", e.ID, err)
		}

		x.mu.Lock()
		defer x.mu.Unlock()

		if in := x.byID[d.IntentID]; in != nil {
			in.Attempted = true
		}
	case EventCompleted:
		var d completedData
		if err := json.Unmarshal(e.Data, &d); err != nil {
			return fmt.Errorf("outbox: completion %s: %w", e.ID, err)
		}

		x.mu.Lock()
		defer x.mu.Unlock()

		if in := x.byID[d.IntentID]; in != nil {
			in.Attempted, in.Completed, in.Outcome, in.Reason = true, true, d.Outcome, d.Reason
		}
	}

	return nil
}

// Record writes the intent for r.Key before its effect runs. A key that is
// known already returns the first intent and false: a duplicate delivery of
// the same event does nothing.
func (x *Executor) Record(ctx context.Context, r Request) (Intent, bool, error) {
	x.mu.Lock()

	if id, known := x.byKey[r.Key]; known {
		in := *x.byID[id]
		x.mu.Unlock()

		return in, false, nil
	}

	now := x.now().UTC()
	id := x.newID(now)
	in := &Intent{ID: id, Kind: x.kind, Key: r.Key, Target: r.Target, Project: r.Project, Payload: r.Payload, CausationID: r.CausationID}
	// Reserved before the append, so a racing duplicate sees the key.
	x.byID[id], x.byKey[r.Key] = in, id
	x.mu.Unlock()

	data, err := json.Marshal(intentData{Kind: x.kind, Key: r.Key, Target: r.Target, Payload: r.Payload})
	if err != nil {
		x.forget(id, r.Key)

		return Intent{}, false, fmt.Errorf("outbox: marshal intent: %w", err)
	}

	env := x.envelope(id, EventIntent, now, r.Project, r.Key, r.CausationID, data)
	if err := x.bus.Publish(ctx, env); err != nil {
		x.forget(id, r.Key)

		return Intent{}, false, fmt.Errorf("outbox: record intent %s: %w", r.Key, err)
	}

	return *in, true, nil
}

func (x *Executor) forget(id, key string) {
	x.mu.Lock()
	defer x.mu.Unlock()

	delete(x.byID, id)
	delete(x.byKey, key)
}

func (x *Executor) envelope(id, typ string, at time.Time, project, key, causation string, data []byte) eventlog.Envelope {
	return eventlog.Envelope{
		ID: id, Type: typ, At: at, Project: project, Subject: "outbox/" + x.kind, Rev: 1,
		CausationID: causation, CorrelationID: key, Data: data,
	}
}

// Begin claims the intent for one attempt and writes the attempt before the
// effect runs. It returns false when the intent is unknown, already attempted
// or completed: only one caller ever runs an effect.
func (x *Executor) Begin(ctx context.Context, id string) (bool, error) {
	x.mu.Lock()

	in := x.byID[id]
	if in == nil || in.Attempted || in.Completed {
		x.mu.Unlock()

		return false, nil
	}

	in.Attempted = true
	project, key := in.Project, in.Key
	x.mu.Unlock()

	data, _ := json.Marshal(attemptData{IntentID: id})
	now := x.now().UTC()

	if err := x.bus.Publish(ctx, x.envelope(x.newID(now), EventAttempted, now, project, key, id, data)); err != nil {
		x.mu.Lock()
		in.Attempted = false
		x.mu.Unlock()

		return false, fmt.Errorf("outbox: record attempt %s: %w", id, err)
	}

	return true, nil
}

// Complete writes the result of an attempted intent. A second call does nothing.
func (x *Executor) Complete(ctx context.Context, id string, out Outcome, reason string) error {
	x.mu.Lock()

	in := x.byID[id]
	if in == nil || in.Completed {
		x.mu.Unlock()

		return nil
	}

	prevAttempted, prevOutcome, prevReason := in.Attempted, in.Outcome, in.Reason
	in.Attempted, in.Completed, in.Outcome, in.Reason = true, true, out, reason
	project, key := in.Project, in.Key
	x.mu.Unlock()

	data, _ := json.Marshal(completedData{IntentID: id, Outcome: out, Reason: reason})
	now := x.now().UTC()

	if err := x.bus.Publish(ctx, x.envelope(x.newID(now), EventCompleted, now, project, key, id, data)); err != nil {
		x.mu.Lock()
		in.Attempted, in.Completed, in.Outcome, in.Reason = prevAttempted, false, prevOutcome, prevReason
		x.mu.Unlock()

		return fmt.Errorf("outbox: record completion %s: %w", id, err)
	}

	return nil
}

// Do runs effect for the intent once: it writes the attempt, runs the effect,
// and writes the result. An intent that was begun or completed is left alone.
func (x *Executor) Do(ctx context.Context, id string, effect Effect) error {
	ok, err := x.Begin(ctx, id)
	if err != nil || !ok {
		return err
	}

	in, _ := x.Get(id)
	out, reason := effect(ctx, in)

	return x.Complete(ctx, id, out, reason)
}

// Get returns a copy of the intent.
func (x *Executor) Get(id string) (Intent, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()

	in := x.byID[id]
	if in == nil {
		return Intent{}, false
	}

	return *in, true
}

// Pending lists the intents that have no completion, oldest first.
func (x *Executor) Pending() []Intent {
	x.mu.Lock()
	defer x.mu.Unlock()

	var out []Intent

	for _, in := range x.byID {
		if !in.Completed {
			out = append(out, *in)
		}
	}

	slices.SortFunc(out, func(a, b Intent) int { return cmp.Compare(a.ID, b.ID) })

	return out
}

// Recover acts on what a restart found, after the log was replayed. An intent
// that never started goes to Redo, once for each process; one that was
// attempted goes to Unknown and is completed with what it returns, and its
// effect is never repeated. It returns how many intents it acted on.
func (x *Executor) Recover(ctx context.Context, h Handlers) (int, error) {
	var errs []error

	n := 0

	for _, in := range x.Pending() {
		if in.Attempted {
			out, reason := Unknown, "outcome unknown after restart"
			if h.Unknown != nil {
				out, reason = h.Unknown(ctx, in)
			}

			if err := x.Complete(ctx, in.ID, out, reason); err != nil {
				errs = append(errs, err)
			}

			n++

			continue
		}

		if !x.claimRedo(in.ID) {
			continue
		}

		if h.Redo != nil {
			h.Redo(ctx, in)
		}

		n++
	}

	return n, errors.Join(errs...)
}

func (x *Executor) claimRedo(id string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()

	if x.redrove[id] {
		return false
	}

	x.redrove[id] = true

	return true
}
