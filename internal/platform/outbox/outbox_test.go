package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/outbox"
)

// journal is an in-memory event log: Publish appends, and a restart is a new
// executor that replays what was appended.
type journal struct {
	mu      sync.Mutex
	events  []eventlog.Envelope
	failing bool
	sinks   []func(eventlog.Envelope) error
}

func (j *journal) Publish(_ context.Context, e eventlog.Envelope) error {
	j.mu.Lock()

	if j.failing {
		j.mu.Unlock()

		return errors.New("disk full")
	}

	j.events = append(j.events, e)
	sinks := j.sinks
	j.mu.Unlock()

	for _, s := range sinks {
		_ = s(e)
	}

	return nil
}

func (j *journal) types() []string {
	j.mu.Lock()
	defer j.mu.Unlock()

	out := make([]string, 0, len(j.events))
	for _, e := range j.events {
		out = append(out, e.Type)
	}

	return out
}

func (j *journal) snapshot() []eventlog.Envelope {
	j.mu.Lock()
	defer j.mu.Unlock()

	return append([]eventlog.Envelope(nil), j.events...)
}

type ids struct{ n atomic.Int64 }

func (i *ids) next(time.Time) string { return fmt.Sprintf("01ID%023d", i.n.Add(1)) }

func newExecutor(j *journal, kind string, g *ids) *outbox.Executor {
	x := outbox.New(outbox.Options{
		Kind:  kind,
		Bus:   j,
		Now:   func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) },
		NewID: g.next,
	})
	j.sinks = append(j.sinks, x.Apply)

	return x
}

// restart builds a fresh executor from the events already written, as the hub
// does when it replays the log after a crash.
func restart(t *testing.T, j *journal, kind string, g *ids) *outbox.Executor {
	t.Helper()

	x := outbox.New(outbox.Options{Kind: kind, Bus: j, NewID: g.next})
	for _, e := range j.snapshot() {
		if err := x.Apply(e); err != nil {
			t.Fatal(err)
		}
	}

	return x
}

func request(key string) outbox.Request {
	return outbox.Request{Key: key, Project: "shop", Target: "rex", Payload: json.RawMessage(`{"q":"Q1"}`), CausationID: key}
}

func TestRecord_WritesIntentOnce(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)

	in, fresh, err := x.Record(t.Context(), request("EV1"))
	if err != nil || !fresh {
		t.Fatalf("first Record = %v, fresh %v", err, fresh)
	}

	if in.ID == "" || in.Key != "EV1" || in.Target != "rex" {
		t.Fatalf("intent = %+v", in)
	}

	again, fresh, err := x.Record(t.Context(), request("EV1"))
	if err != nil || fresh {
		t.Fatalf("second Record = %v, fresh %v, want a no-op", err, fresh)
	}

	if again.ID != in.ID {
		t.Fatalf("second Record returned intent %s, want the first %s", again.ID, in.ID)
	}

	if got := j.types(); len(got) != 1 || got[0] != outbox.EventIntent {
		t.Fatalf("events = %v, want one intent", got)
	}
}

func TestRecord_PublishFailureLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	j, g := &journal{failing: true}, &ids{}
	x := newExecutor(j, "answer", g)

	if _, _, err := x.Record(t.Context(), request("EV1")); err == nil {
		t.Fatal("Record succeeded on a failing log")
	}

	j.failing = false

	if _, fresh, err := x.Record(t.Context(), request("EV1")); err != nil || !fresh {
		t.Fatalf("retry after the log recovered = %v, fresh %v", err, fresh)
	}
}

func TestDo_RunsTheEffectOnceAndRecordsTheResult(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)
	in, _, _ := x.Record(t.Context(), request("EV1"))

	runs := 0
	effect := func(context.Context, outbox.Intent) (outbox.Outcome, string) { runs++; return outbox.Done, "" }

	for range 3 {
		if err := x.Do(t.Context(), in.ID, effect); err != nil {
			t.Fatal(err)
		}
	}

	if runs != 1 {
		t.Fatalf("effect ran %d times, want 1", runs)
	}

	want := []string{outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted}
	if got := j.types(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}

	got, _ := x.Get(in.ID)
	if !got.Completed || got.Outcome != outbox.Done {
		t.Fatalf("intent after Do = %+v", got)
	}
}

func TestDo_FailureIsARecordedResult(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)
	in, _, _ := x.Record(t.Context(), request("EV1"))

	_ = x.Do(t.Context(), in.ID, func(context.Context, outbox.Intent) (outbox.Outcome, string) {
		return outbox.Failed, "no pane"
	})

	got, _ := x.Get(in.ID)
	if got.Outcome != outbox.Failed || got.Reason != "no pane" {
		t.Fatalf("intent = %+v", got)
	}
}

// A crash between the intent and the effect: the intent is in the log, the
// effect never started. After the restart it runs once, and a second run of
// recovery does nothing.
func TestRecover_CrashBetweenIntentAndEffect(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	before := newExecutor(j, "answer", g)

	if _, _, err := before.Record(t.Context(), request("EV1")); err != nil {
		t.Fatal(err)
	}
	// The process dies here: no Begin, no effect.

	after := restart(t, j, "answer", g)

	runs := 0
	h := outbox.Handlers{
		Redo: func(ctx context.Context, in outbox.Intent) {
			_ = after.Do(ctx, in.ID, func(context.Context, outbox.Intent) (outbox.Outcome, string) {
				runs++

				return outbox.Done, ""
			})
		},
		Unknown: func(context.Context, outbox.Intent) (outbox.Outcome, string) {
			t.Error("Unknown called for an intent whose effect never started")

			return outbox.Unknown, ""
		},
	}

	if n, err := after.Recover(t.Context(), h); err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v, want 1 intent", n, err)
	}

	if runs != 1 {
		t.Fatalf("effect ran %d times after the restart, want 1", runs)
	}

	if n, err := after.Recover(t.Context(), h); err != nil || n != 0 {
		t.Fatalf("second Recover = %d, %v, want nothing to do", n, err)
	}

	if runs != 1 {
		t.Fatalf("effect ran %d times after a repeat, want 1", runs)
	}

	// And a third start, from the whole log, finds nothing pending either.
	third := restart(t, j, "answer", g)
	if n, _ := third.Recover(t.Context(), h); n != 0 || runs != 1 {
		t.Fatalf("third start re-drove %d intents, effect runs %d", n, runs)
	}
}

// A crash while the effect ran: the attempt is written, the result is not.
// Nothing can tell whether the effect happened, so it is not repeated; the
// intent ends as unknown and the owner decides (ADR 0053, decision 6).
func TestRecover_CrashDuringEffectIsNotRepeated(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	before := newExecutor(j, "answer", g)
	in, _, _ := before.Record(t.Context(), request("EV1"))

	if ok, err := before.Begin(t.Context(), in.ID); err != nil || !ok {
		t.Fatalf("Begin = %v, %v", ok, err)
	}
	// The process dies here: the effect may or may not have happened.

	after := restart(t, j, "answer", g)

	var unknown []string

	n, err := after.Recover(t.Context(), outbox.Handlers{
		Redo: func(context.Context, outbox.Intent) { t.Error("effect re-driven after an attempt") },
		Unknown: func(_ context.Context, in outbox.Intent) (outbox.Outcome, string) {
			unknown = append(unknown, in.Key)

			return outbox.Unknown, "outcome unknown after restart"
		},
	})
	if err != nil || n != 1 || len(unknown) != 1 {
		t.Fatalf("Recover = %d, %v, unknown %v", n, err, unknown)
	}

	got, _ := after.Get(in.ID)
	if !got.Completed || got.Outcome != outbox.Unknown {
		t.Fatalf("intent = %+v, want completed as unknown", got)
	}
}

// Two deliveries of one event (a bus retry, a duplicate line) record one
// intent and run one effect, even when they race.
func TestDuplicateDelivery_SecondIsIgnoredByTheKey(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)

	var runs atomic.Int32

	var wg sync.WaitGroup

	for range 8 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			in, fresh, err := x.Record(t.Context(), request("EV1"))
			if err != nil || !fresh {
				return
			}

			_ = x.Do(t.Context(), in.ID, func(context.Context, outbox.Intent) (outbox.Outcome, string) {
				runs.Add(1)

				return outbox.Done, ""
			})
		}()
	}

	wg.Wait()

	if runs.Load() != 1 {
		t.Fatalf("effect ran %d times for one event, want 1", runs.Load())
	}

	intents := 0

	for _, ty := range j.types() {
		if ty == outbox.EventIntent {
			intents++
		}
	}

	if intents != 1 {
		t.Fatalf("%d intents recorded, want 1", intents)
	}
}

func TestExecutor_IgnoresOtherKinds(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	answers := newExecutor(j, "answer", g)
	reviews := newExecutor(j, "review", g)

	in, _, _ := answers.Record(t.Context(), request("EV1"))

	if _, ok := reviews.Get(in.ID); ok {
		t.Fatal("a review executor knows an answer intent")
	}

	if got := reviews.Pending(); len(got) != 0 {
		t.Fatalf("review pending = %v", got)
	}
}

func TestPending_OrderedAndShrinks(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)
	a, _, _ := x.Record(t.Context(), request("EV1"))
	b, _, _ := x.Record(t.Context(), request("EV2"))

	if got := x.Pending(); len(got) != 2 || got[0].ID != a.ID || got[1].ID != b.ID {
		t.Fatalf("pending = %+v", got)
	}

	_ = x.Do(t.Context(), a.ID, func(context.Context, outbox.Intent) (outbox.Outcome, string) { return outbox.Done, "" })

	if got := x.Pending(); len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("pending after one done = %+v", got)
	}
}

func TestComplete_IsIdempotent(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)
	in, _, _ := x.Record(t.Context(), request("EV1"))
	_, _ = x.Begin(t.Context(), in.ID)

	for range 2 {
		if err := x.Complete(t.Context(), in.ID, outbox.Done, ""); err != nil {
			t.Fatal(err)
		}
	}

	completed := 0

	for _, ty := range j.types() {
		if ty == outbox.EventCompleted {
			completed++
		}
	}

	if completed != 1 {
		t.Fatalf("%d completions written, want 1", completed)
	}
}

func TestComplete_PublishFailureRollsBackSoRetrySucceeds(t *testing.T) {
	t.Parallel()

	j, g := &journal{}, &ids{}
	x := newExecutor(j, "answer", g)

	in, _, err := x.Record(t.Context(), request("EV1"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := x.Begin(t.Context(), in.ID); err != nil {
		t.Fatal(err)
	}

	j.mu.Lock()
	j.failing = true
	j.mu.Unlock()

	if err := x.Complete(t.Context(), in.ID, outbox.Done, "ok"); err == nil {
		t.Fatal("Complete succeeded on a failing log")
	}

	got, _ := x.Get(in.ID)
	if got.Completed {
		t.Fatalf("failed Complete left intent marked completed: %+v", got)
	}

	if pending := x.Pending(); len(pending) != 1 || pending[0].ID != in.ID {
		t.Fatalf("pending after failed Complete = %+v, want %s", pending, in.ID)
	}

	j.mu.Lock()
	j.failing = false
	j.mu.Unlock()

	if err := x.Complete(t.Context(), in.ID, outbox.Done, "ok"); err != nil {
		t.Fatalf("retry Complete failed: %v", err)
	}

	got, _ = x.Get(in.ID)
	if !got.Completed || got.Outcome != outbox.Done {
		t.Fatalf("intent after retry = %+v", got)
	}

	if pending := x.Pending(); len(pending) != 0 {
		t.Fatalf("pending after retry = %+v, want empty", pending)
	}
}
