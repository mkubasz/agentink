package deliveranswer_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/outbox"
)

const outboxAgent = `{"orchestrator":"rex","rex":{"block":"blk-1","server":"srv-1"}}`

// crashBus drops the events of the named types, as a process that dies before
// writing them: Publish reports an error and nothing is appended.
type crashBus struct {
	inner *bus.Bus
	mu    sync.Mutex
	drop  map[string]bool
}

func (c *crashBus) Publish(ctx context.Context, e eventlog.Envelope) error {
	c.mu.Lock()
	dropped := c.drop[e.Type]
	c.mu.Unlock()

	if dropped {
		return errors.New("process died before the write")
	}

	return c.inner.Publish(ctx, e)
}

type harness struct {
	dir   string
	store *eventlog.Store
	bus   *bus.Bus
	x     *outbox.Executor
	w     *deliveranswer.Worker
	rec   *callRecorder
}

// start opens the hub over dir the way app.New does: projections subscribe,
// the log is replayed, and recovery runs last.
func start(t *testing.T, dir string, drop ...string) *harness {
	t.Helper()

	store, err := eventlog.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	b := bus.New(store, slog.New(slog.DiscardHandler))
	cb := &crashBus{inner: b, drop: map[string]bool{}}

	for _, d := range drop {
		cb.drop[d] = true
	}

	refs := runtime.NewRefs()
	x := outbox.New(outbox.Options{Kind: deliveranswer.OutboxKind, Bus: cb})
	rec := &callRecorder{}
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	w := deliveranswer.New(deliveranswer.Options{
		Bus: cb, Refs: refs, Outbox: x, CmdTimeout: 2 * time.Second, Runner: rec.run,
		Now: func() time.Time { return at },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.Subscribe("outbox", func(_ context.Context, e eventlog.Envelope) error { return x.Apply(e) },
		outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted)
	b.Subscribe("agents.deliveranswer.state", func(_ context.Context, e eventlog.Envelope) error { return w.Apply(e) },
		outbox.EventIntent, runtime.EventConfirmed, mission.EventBatchConfirmed, runtime.EventDelivered, runtime.EventDeliveryFailed)
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)

	if err := store.ReplayAll(func(e eventlog.Envelope) error { b.Replay(t.Context(), e); return nil }); err != nil {
		t.Fatal(err)
	}

	return &harness{dir: dir, store: store, bus: b, x: x, w: w, rec: rec}
}

// stop ends the process: the worker drains and the log is closed.
func (h *harness) stop(t *testing.T) {
	t.Helper()
	h.w.Close()

	if err := h.store.Close(); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) types() []string {
	var out []string

	_ = h.store.ReplayAll(func(e eventlog.Envelope) error { out = append(out, e.Type); return nil })

	return out
}

func (h *harness) count(typ string) int {
	n := 0

	for _, ty := range h.types() {
		if ty == typ {
			n++
		}
	}

	return n
}

func (h *harness) ask(t *testing.T, qid string) {
	t.Helper()

	at := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	if err := h.bus.Publish(t.Context(), askedEnvelope(t, qid, outboxAgent, at)); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) failedReasons() []string {
	var out []string

	_ = h.store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDeliveryFailed {
			out = append(out, string(e.Data))
		}

		return nil
	})

	return out
}

func TestOutbox_LiveDeliveryWritesIntentAttemptOutcomeAndResult(t *testing.T) {
	t.Parallel()

	h := start(t, t.TempDir())
	h.ask(t, qBlock)

	if err := h.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	h.w.Close()
	defer func() { _ = h.store.Close() }()

	got := h.types()
	want := []string{
		runtime.EventAsked, runtime.EventConfirmed,
		outbox.EventIntent, outbox.EventAttempted, runtime.EventDelivered, outbox.EventCompleted,
	}

	if !slices.Equal(got, want) {
		t.Fatalf("events = %v\nwant     %v", got, want)
	}

	if n := len(h.rec.snapshot()); n != 2 {
		t.Fatalf("rex calls = %d, want 2 (send, send-key)", n)
	}

	if pending := h.x.Pending(); len(pending) != 0 {
		t.Fatalf("pending after delivery = %+v", pending)
	}
}

func TestOutbox_TwoDeliveriesOfOneEventWakeTheAgentOnce(t *testing.T) {
	t.Parallel()

	h := start(t, t.TempDir())
	h.ask(t, qBlock)

	env := confirmedEnvelope(qBlock, time.Now())
	if err := h.bus.Publish(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	// The bus delivers the same live event a second time (a redelivery).
	if err := h.w.Handle(t.Context(), env); err != nil {
		t.Fatal(err)
	}

	h.w.Close()
	defer func() { _ = h.store.Close() }()

	if n := len(h.rec.snapshot()); n != 2 {
		t.Fatalf("rex calls = %d, want 2: the second delivery must be ignored by the key", n)
	}

	if n := h.count(outbox.EventIntent); n != 1 {
		t.Fatalf("%d intents, want 1", n)
	}
}

// Crash between the intent and the effect (INK-53 gate): after the restart the
// agent is woken once, and a repeat run of recovery does nothing.
func TestOutbox_CrashBetweenIntentAndEffectRunsOnceAfterRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := start(t, dir, outbox.EventAttempted) // the process dies before the attempt is written
	before.ask(t, qBlock)

	if err := before.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	before.stop(t)

	if n := len(before.rec.snapshot()); n != 0 {
		t.Fatalf("the effect ran %d calls before the crash point", n)
	}

	after := start(t, dir)

	n, err := after.w.Recover(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v, want 1", n, err)
	}

	after.w.Close()

	if calls := len(after.rec.snapshot()); calls != 2 {
		t.Fatalf("rex calls after restart = %d, want 2", calls)
	}

	if after.count(runtime.EventDelivered) != 1 || after.count(outbox.EventCompleted) != 1 {
		t.Fatalf("events = %v", after.types())
	}

	_ = after.store.Close()

	// A second restart finds nothing to do.
	again := start(t, dir)
	defer func() { _ = again.store.Close() }()

	if n, err := again.w.Recover(t.Context()); err != nil || n != 0 {
		t.Fatalf("second restart Recover = %d, %v, want 0", n, err)
	}

	again.w.Close()

	if calls := len(again.rec.snapshot()); calls != 0 {
		t.Fatalf("second restart woke the agent again: %d calls", calls)
	}
}

// Crash while the agent was being woken, before any result: the wake is not
// repeated; the owner sees a failure and can send it again.
func TestOutbox_CrashDuringEffectIsNotRepeatedAndAsksTheOwner(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := start(t, dir, runtime.EventDelivered, outbox.EventCompleted)
	before.ask(t, qBlock)

	if err := before.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	before.stop(t)

	if calls := len(before.rec.snapshot()); calls != 2 {
		t.Fatalf("effect calls before the crash = %d, want 2", calls)
	}

	after := start(t, dir)
	defer func() { _ = after.store.Close() }()

	if n, err := after.w.Recover(t.Context()); err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v, want 1", n, err)
	}

	after.w.Close()

	if calls := len(after.rec.snapshot()); calls != 0 {
		t.Fatalf("an attempted wake was repeated: %d calls", calls)
	}

	reasons := after.failedReasons()
	if len(reasons) != 1 || !strings.Contains(reasons[0], "send") {
		t.Fatalf("DeliveryFailed events = %v, want one that tells the owner to send it again", reasons)
	}

	if after.count(outbox.EventCompleted) != 1 {
		t.Fatalf("events = %v", after.types())
	}
}

// The result was written but the completion was not: the owner's view is
// right already, so recovery only closes the intent.
func TestOutbox_OutcomeWithoutCompletionIsOnlyClosed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := start(t, dir, outbox.EventCompleted)
	before.ask(t, qBlock)

	if err := before.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	before.stop(t)

	after := start(t, dir)
	defer func() { _ = after.store.Close() }()

	if n, err := after.w.Recover(t.Context()); err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v", n, err)
	}

	after.w.Close()

	if len(after.rec.snapshot()) != 0 || len(after.failedReasons()) != 0 {
		t.Fatalf("recovery acted on a wake whose result was written: calls %d, failures %v",
			len(after.rec.snapshot()), after.failedReasons())
	}

	if after.count(outbox.EventCompleted) != 1 {
		t.Fatalf("events = %v", after.types())
	}
}

// A log from before the outbox has no intents. A confirmed answer that was
// delivered stays delivered: nothing is woken after the upgrade.
func TestOutbox_OldLogWithoutIntentsIsLeftAlone(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	old := start(t, dir)
	old.ask(t, qBlock)

	at := time.Date(2026, 12, 26, 11, 30, 0, 0, time.UTC)
	for _, e := range []eventlog.Envelope{
		confirmedEnvelope(qBlock, at),
		{
			ID: eventlog.NewID(at.Add(time.Second)), Type: runtime.EventDelivered, At: at, Project: testProject,
			Subject: "question/" + qBlock, Rev: 1, Data: []byte(`{"orchestrator":"rex","question_id":"` + qBlock + `"}`),
		},
	} {
		if err := old.store.Append(e); err != nil {
			t.Fatal(err)
		}
	}

	old.stop(t)

	upgraded := start(t, dir)
	defer func() { _ = upgraded.store.Close() }()

	if n, err := upgraded.w.Recover(t.Context()); err != nil || n != 0 {
		t.Fatalf("Recover on an old log = %d, %v, want 0", n, err)
	}

	upgraded.w.Close()

	if len(upgraded.rec.snapshot()) != 0 {
		t.Fatalf("an answer that was delivered before the upgrade was woken again: %v", upgraded.rec.snapshot())
	}

	if upgraded.count(outbox.EventIntent) != 0 {
		t.Fatal("recovery invented an intent for an old event")
	}
}

func TestOutbox_RetryRecordsItsOwnIntent(t *testing.T) {
	t.Parallel()

	h := start(t, t.TempDir())
	h.ask(t, qBlock)

	for range 2 {
		for {
			err := h.w.RetryQuestion(t.Context(), testProject, qBlock)
			if err == nil {
				break
			}

			if !errors.Is(err, deliveranswer.ErrRetryAlreadyInFlight) {
				t.Fatal(err)
			}

			time.Sleep(time.Millisecond)
		}
	}

	h.w.Close()
	defer func() { _ = h.store.Close() }()

	if n := h.count(outbox.EventIntent); n != 2 {
		t.Fatalf("%d intents for two manual retries, want 2 (each retry is its own request)", n)
	}

	if n := len(h.rec.snapshot()); n != 4 {
		t.Fatalf("rex calls = %d, want 4", n)
	}
}

func TestOutbox_QueueFullClosesTheIntentAsFailed(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	runner := func(ctx context.Context, _ ...string) error {
		select {
		case started <- struct{}{}:
		default:
		}

		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	x := outbox.New(outbox.Options{Kind: deliveranswer.OutboxKind, Bus: b})
	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, Outbox: x, Concurrency: 1, QueueSize: 1, CmdTimeout: 5 * time.Second,
		Runner: runner, Now: func() time.Time { return at },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.Subscribe("outbox", func(_ context.Context, e eventlog.Envelope) error { return x.Apply(e) },
		outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted)

	ids := []string{"01JBQ4P9V7G3ZK8XW2M5N90000", "01JBQ4P9V7G3ZK8XW2M5N90001", "01JBQ4P9V7G3ZK8XW2M5N90002"}
	for i, id := range ids {
		b.Replay(t.Context(), askedEnvelope(t, id, `{"orchestrator":"rex","rex":{"block":"block:qf-`+string(rune('a'+i))+`"}}`, at))
	}

	_ = w.Handle(t.Context(), confirmedEnvelope(ids[0], at))

	<-started

	_ = w.Handle(t.Context(), confirmedEnvelope(ids[1], at.Add(time.Millisecond)))
	_ = w.Handle(t.Context(), confirmedEnvelope(ids[2], at.Add(2*time.Millisecond)))

	close(release)
	w.Close()

	var failed *outbox.Intent

	for _, in := range allIntents(x, store) {
		if in.Outcome == outbox.Failed {
			failed = &in
		}
	}

	if failed == nil || !strings.Contains(failed.Reason, "delivery queue full") {
		t.Fatalf("no intent closed as failed with the queue-full reason: %+v", failed)
	}
}

func allIntents(x *outbox.Executor, store *eventlog.Store) []outbox.Intent {
	var out []outbox.Intent

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == outbox.EventIntent {
			if in, ok := x.Get(e.ID); ok {
				out = append(out, in)
			}
		}

		return nil
	})

	return out
}

// Crash between AnswerConfirmed and its intent: no intent exists, so the wake
// is not found by the outbox. Once the project has used the outbox, such an
// answer is reported to the owner, not woken (the same at-most-once rule as an
// attempt that has no result), and only once.
func TestOutbox_ConfirmedAnswerWithoutIntentAsksTheOwner(t *testing.T) {
	t.Parallel()

	const qLost = "01JBQ4P9V7G3ZK8XW2M5N6C7D9"

	dir := t.TempDir()
	first := start(t, dir)
	first.ask(t, qBlock)

	if err := first.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	first.stop(t) // the outbox is in use now: the log holds an intent

	second := start(t, dir)
	second.ask(t, qLost)

	// The process died right after the answer was written, before its intent.
	if err := second.store.Append(confirmedEnvelope(qLost, time.Now().Add(time.Minute))); err != nil {
		t.Fatal(err)
	}

	second.stop(t)

	after := start(t, dir)

	n, err := after.w.Recover(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v, want 1", n, err)
	}

	after.w.Close()

	if len(after.rec.snapshot()) != 0 {
		t.Fatalf("an answer without an intent was woken: %v", after.rec.snapshot())
	}

	reasons := after.failedReasons()
	if len(reasons) != 1 || !strings.Contains(reasons[0], "before the agent was woken") {
		t.Fatalf("DeliveryFailed events = %v", reasons)
	}

	_ = after.store.Close()

	again := start(t, dir)
	defer func() { _ = again.store.Close() }()

	if n, err := again.w.Recover(t.Context()); err != nil || n != 0 {
		t.Fatalf("second restart Recover = %d, %v, want 0", n, err)
	}

	again.w.Close()
}

type noopHosts struct{}

func (noopHosts) SendAnswers(context.Context, string, deliveranswer.HostAnswers) error { return nil }

// A4: remote-host questions do not record outbox intents, so settleLost on
// restart must skip OrchestratorHost questions rather than emitting bogus
// DeliveryFailed (orchestrator: "rex") events.
func TestWorker_SettleLostSkipsHost(t *testing.T) {
	t.Parallel()

	const (
		qHost    = "01JBQ4P9V7G3ZK8XW2M5N6C7H1"
		qLostRex = "01JBQ4P9V7G3ZK8XW2M5N6C7R1"
		hostRef  = `{"orchestrator":"host","host":"laptop-1","mission_id":"01MISSIONHOST"}`
	)

	dir := t.TempDir()

	// Seed one completed Rex delivery so the project has outbox inUse=true.
	first := start(t, dir)
	first.ask(t, qBlock)

	if err := first.bus.Publish(t.Context(), confirmedEnvelope(qBlock, time.Now())); err != nil {
		t.Fatal(err)
	}

	first.stop(t)

	// Append one confirmed remote-host question and one confirmed Rex question
	// with no outbox intents.
	store, err := eventlog.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 26, 12, 5, 0, 0, time.UTC)
	for _, env := range []eventlog.Envelope{
		askedEnvelope(t, qHost, hostRef, at),
		confirmedEnvelope(qHost, at.Add(time.Second)),
		askedEnvelope(t, qLostRex, outboxAgent, at.Add(2*time.Second)),
		confirmedEnvelope(qLostRex, at.Add(3*time.Second)),
	} {
		if err := store.Append(env); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// Restart with BOTH Rex and Hosts enabled so w.takes(ref) is true for both.
	reopen, err := eventlog.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = reopen.Close() }()

	b := bus.New(reopen, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	x := outbox.New(outbox.Options{Kind: deliveranswer.OutboxKind, Bus: b})
	rec := &callRecorder{}
	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, Outbox: x, Hosts: noopHosts{}, CmdTimeout: 2 * time.Second, Runner: rec.run,
		Now: func() time.Time { return at.Add(time.Minute) },
	})

	defer w.Close()

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.Subscribe("outbox", func(_ context.Context, e eventlog.Envelope) error { return x.Apply(e) },
		outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted)
	b.Subscribe("agents.deliveranswer.state", func(_ context.Context, e eventlog.Envelope) error { return w.Apply(e) },
		outbox.EventIntent, runtime.EventConfirmed, mission.EventBatchConfirmed, runtime.EventDelivered, runtime.EventDeliveryFailed)

	if err := reopen.ReplayAll(func(e eventlog.Envelope) error { b.Replay(t.Context(), e); return nil }); err != nil {
		t.Fatal(err)
	}

	n, err := w.Recover(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("Recover = (%d, %v), want (1, nil) for Rex only", n, err)
	}

	var failedSubjects []string

	_ = reopen.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDeliveryFailed {
			failedSubjects = append(failedSubjects, e.Subject)
		}

		return nil
	})

	if !slices.Equal(failedSubjects, []string{"question/" + qLostRex}) {
		t.Fatalf("DeliveryFailed subjects = %v, want only %q", failedSubjects, "question/"+qLostRex)
	}
}

type blockOnCompleteBus struct {
	inner           *bus.Bus
	blockOnce       sync.Once
	enteredComplete chan struct{}
	releaseComplete chan struct{}
}

func (b *blockOnCompleteBus) Publish(ctx context.Context, e eventlog.Envelope) error {
	if e.Type == outbox.EventCompleted {
		b.blockOnce.Do(func() {
			close(b.enteredComplete)
			<-b.releaseComplete
		})
	}

	return b.inner.Publish(ctx, e)
}

// A5: deliver() clears in-flight before outbox.Complete() so the owner may
// retry immediately; the deferred clearInFlight() in deliverSerialized must not
// clobber that new RetryQuestion's in-flight guard.
func TestWorker_RetryInFlightNotClobbered(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = store.Close() }()

	b := bus.New(store, slog.New(slog.DiscardHandler))
	bb := &blockOnCompleteBus{
		inner:           b,
		enteredComplete: make(chan struct{}),
		releaseComplete: make(chan struct{}),
	}

	refs := runtime.NewRefs()
	x := outbox.New(outbox.Options{Kind: deliveranswer.OutboxKind, Bus: bb})

	var (
		runMu           sync.Mutex
		runCount        int
		enteredRetryRun = make(chan struct{})
		releaseRetryRun = make(chan struct{})
	)

	runner := func(context.Context, ...string) error {
		runMu.Lock()
		runCount++
		n := runCount
		runMu.Unlock()

		// Calls 1 & 2 are send + send-key of the initial delivery.
		// Call 3 is the manual retry's send; pause it so the retry stays in-flight.
		if n == 3 {
			close(enteredRetryRun)
			<-releaseRetryRun
		}

		return nil
	}

	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	w := deliveranswer.New(deliveranswer.Options{
		Bus: bb, Refs: refs, Outbox: x, Concurrency: 1, CmdTimeout: 5 * time.Second, Runner: runner,
		Now: func() time.Time { return at },
	})

	defer w.Close()

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.Subscribe("outbox", func(_ context.Context, e eventlog.Envelope) error { return x.Apply(e) },
		outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted)
	b.Subscribe("agents.deliveranswer.state", func(_ context.Context, e eventlog.Envelope) error { return w.Apply(e) },
		outbox.EventIntent, runtime.EventConfirmed, mission.EventBatchConfirmed, runtime.EventDelivered, runtime.EventDeliveryFailed)
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)

	if err := b.Publish(t.Context(), askedEnvelope(t, qBlock, outboxAgent, at)); err != nil {
		t.Fatal(err)
	}

	if err := b.Publish(t.Context(), confirmedEnvelope(qBlock, at.Add(time.Second))); err != nil {
		t.Fatal(err)
	}

	// Wait until job #1 has cleared its own in-flight flag and is inside outbox.Complete.
	<-bb.enteredComplete

	// Enqueue manual retry #1 while job #1 has not yet exited deliverSerialized.
	if err := w.RetryQuestion(t.Context(), testProject, qBlock); err != nil {
		t.Fatalf("first RetryQuestion: %v", err)
	}

	// Let job #1 exit deliverSerialized (running its deferred clearInFlight).
	close(bb.releaseComplete)

	// Wait until retry #1 is actively running in runner (proving job #1's defer ran).
	<-enteredRetryRun

	// A concurrent second RetryQuestion must still be rejected as in-flight.
	if err := w.RetryQuestion(t.Context(), testProject, qBlock); !errors.Is(err, deliveranswer.ErrRetryAlreadyInFlight) {
		close(releaseRetryRun)
		t.Fatalf("second RetryQuestion err = %v, want ErrRetryAlreadyInFlight (inFlight clobbered!)", err)
	}

	close(releaseRetryRun)
}
