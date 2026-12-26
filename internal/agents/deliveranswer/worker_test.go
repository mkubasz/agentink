package deliveranswer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	qBlock      = "01JBQ4P9V7G3ZK8XW2M5N6C7D1"
	qBadTarget  = "01JBQ4P9V7G3ZK8XW2M5N6C7D2"
	secretWords = "SUPER_SECRET_OWNER_ANSWER_DO_NOT_LEAK"

	flagNoStart = "--autostart=false"
	flagServer  = "--server"
	flagSession = "--session"
	flagBlock   = "--block"
)

type callRecorder struct {
	mu    sync.Mutex
	calls [][]string
}

func (c *callRecorder) run(_ context.Context, args ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.calls = append(c.calls, append([]string(nil), args...))

	return nil
}

func (c *callRecorder) snapshot() [][]string {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([][]string, len(c.calls))
	copy(out, c.calls)

	return out
}

func askedEnvelope(t *testing.T, id, agentJSON string, at time.Time) eventlog.Envelope {
	t.Helper()

	raw := `{"question":{"kind":"stamp","title":"Deploy?","agent":` + agentJSON + `},"content_hash":"h"}`

	return eventlog.Envelope{
		ID: eventlog.NewID(at), Type: runtime.EventAsked, At: at,
		Project: testProject, Subject: "question/" + id, Rev: 1, Data: json.RawMessage(raw),
	}
}

func confirmedEnvelope(id string, at time.Time) eventlog.Envelope {
	raw := `{"question_id":"` + id + `","question_rev":1,"status":"confirmed","source":{"kind":"browser"},"fields":{},"words":"` + secretWords + `","confirmed_at":"2026-12-15T12:01:00.000Z"}`

	return eventlog.Envelope{
		ID: eventlog.NewID(at), Type: runtime.EventConfirmed, At: at,
		Project: testProject, Subject: "question/" + id, Rev: 1, Data: json.RawMessage(raw),
	}
}

func TestDeliverAnswer_WakesRexWithoutAnswerTextAndIgnoresReplay(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	rec := &callRecorder{}

	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, CmdTimeout: 2 * time.Second, Runner: rec.run,
		Now: func() time.Time { return at.Add(2 * time.Minute) },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)

	b.Replay(context.Background(), askedEnvelope(t, qBlock, `{"orchestrator":"rex","rex":{"block":"blk-1","server":"srv-1"}}`, at))
	b.Replay(context.Background(), confirmedEnvelope(qBlock, at.Add(time.Second)))

	if len(rec.snapshot()) != 0 {
		t.Fatalf("replay triggered rex calls: %+v", rec.snapshot())
	}

	confEnv := confirmedEnvelope(qBlock, at.Add(time.Minute))
	if err := b.Publish(context.Background(), confEnv); err != nil {
		t.Fatal(err)
	}

	w.Close()
	assertRexCalls(t, rec.snapshot())
	assertDeliveredEvent(t, store, confEnv.ID)
}

func assertRexCalls(t *testing.T, calls [][]string) {
	t.Helper()

	if len(calls) != 2 {
		t.Fatalf("rex calls = %d (%+v), want 2", len(calls), calls)
	}

	sendArgs := calls[0]
	for _, want := range []string{flagNoStart, flagBlock, "blk-1", flagServer, "--"} {
		if !slices.Contains(sendArgs, want) {
			t.Fatalf("rex send missing %q: %+v", want, sendArgs)
		}
	}

	prompt := sendArgs[len(sendArgs)-1]
	if !strings.Contains(prompt, qBlock) || !strings.Contains(prompt, "agentink-cli answer "+qBlock+" --json") {
		t.Fatalf("prompt missing question_id / command: %q", prompt)
	}

	if strings.Contains(prompt, secretWords) {
		t.Fatalf("SECURITY VIOLATION: owner answer leaked into rex prompt: %q", prompt)
	}

	keyArgs := calls[1]
	if keyArgs[0] != "send-key" || keyArgs[len(keyArgs)-1] != "enter" || !slices.Contains(keyArgs, flagNoStart) {
		t.Fatalf("unexpected rex send-key args: %+v", keyArgs)
	}
}

func assertDeliveredEvent(t *testing.T, store *eventlog.Store, causationID string) {
	t.Helper()

	var delivered []eventlog.Envelope

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDelivered {
			delivered = append(delivered, e)
		}

		return nil
	})

	if len(delivered) != 1 || delivered[0].Subject != "question/"+qBlock || delivered[0].CausationID != causationID {
		t.Fatalf("AnswerDelivered envelopes = %+v", delivered)
	}

	raw, _ := json.Marshal(delivered[0])
	if err := contracts.Validate(contracts.Event, raw); err != nil {
		t.Fatalf("AnswerDelivered breaks event schema: %v", err)
	}
}

func TestDeliverAnswer_RejectsFlagLikeOrMissingTargetWithDeliveryFailed(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	rec := &callRecorder{}

	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, CmdTimeout: time.Second, Runner: rec.run,
		Now: func() time.Time { return at.Add(time.Minute) },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)

	if err := b.Publish(context.Background(), askedEnvelope(t, qBadTarget, `{"orchestrator":"rex","rex":{"session":"--evil"}}`, at)); err != nil {
		t.Fatal(err)
	}

	if err := b.Publish(context.Background(), confirmedEnvelope(qBadTarget, at.Add(time.Second))); err != nil {
		t.Fatal(err)
	}

	w.Close()

	if len(rec.snapshot()) != 0 {
		t.Fatalf("malicious target spawned rex: %+v", rec.snapshot())
	}

	failed := 0

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDeliveryFailed && e.Subject == "question/"+qBadTarget {
			failed++
		}

		return nil
	})

	if failed != 1 {
		t.Fatalf("DeliveryFailed count = %d, want 1", failed)
	}
}

func TestDeliverAnswer_SessionTargetAndMissingRexEmitExpectedEvents(t *testing.T) {
	t.Parallel()

	const (
		qSess    = "01JBQ4P9V7G3ZK8XW2M5N6C7D3"
		qMissing = "01JBQ4P9V7G3ZK8XW2M5N6C7D4"
	)

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	rec := &callRecorder{}

	wSess := deliveranswer.New(deliveranswer.Options{Bus: b, Refs: refs, CmdTimeout: time.Second, Runner: rec.run})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.React("agents.deliver.sess", wSess.Handle, runtime.EventConfirmed)

	if err := b.Publish(context.Background(), askedEnvelope(t, qSess, `{"orchestrator":"rex","rex":{"session":"sess-9"}}`, at)); err != nil {
		t.Fatal(err)
	}

	if err := b.Publish(context.Background(), confirmedEnvelope(qSess, at.Add(time.Second))); err != nil {
		t.Fatal(err)
	}

	wSess.Close()

	calls := rec.snapshot()
	if len(calls) != 2 || !slices.Contains(calls[0], flagSession) || !slices.Contains(calls[0], "sess-9") {
		t.Fatalf("session target calls = %+v", calls)
	}

	// Missing binary emits DeliveryFailed.
	wMiss := deliveranswer.New(deliveranswer.Options{Bus: b, Refs: refs, RexBin: "/nonexistent/rex-bin", CmdTimeout: time.Second})

	if err := b.Publish(context.Background(), askedEnvelope(t, qMissing, `{"orchestrator":"rex","rex":{"session":"sess-9"}}`, at.Add(2*time.Second))); err != nil {
		t.Fatal(err)
	}

	if err := wMiss.Handle(context.Background(), confirmedEnvelope(qMissing, at.Add(3*time.Second))); err != nil {
		t.Fatal(err)
	}

	wMiss.Close()

	failed := 0

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDeliveryFailed && e.Subject == "question/"+qMissing {
			failed++
		}

		return nil
	})

	if failed != 1 {
		t.Fatalf("missing rex DeliveryFailed = %d, want 1", failed)
	}
}

// G12 (Must not 5): the wake prompt is the question id and the command, word
// for word: a live mission's activity (its state, the tool it ran) never
// rides along, however much of it the log holds.
func TestWakePromptCarriesNoActivity(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()
	rec := &callRecorder{}
	w := deliveranswer.New(deliveranswer.Options{Bus: b, Refs: refs, CmdTimeout: 2 * time.Second, Runner: rec.run, Now: func() time.Time { return at }})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)
	b.Replay(context.Background(), askedEnvelope(t, qBlock, `{"orchestrator":"rex","rex":{"block":"blk-1","server":"srv-1"}}`, at))

	state, _ := json.Marshal(activity.MissionStateChangedData{MissionID: qBadTarget, State: activity.ActivityWorking, Tool: "Bash_ACTIVITY_TOOL"}) //nolint:errchkjson // static shape
	if err := b.Publish(context.Background(), eventlog.Envelope{ID: eventlog.NewID(at), Type: activity.EventMissionStateChanged, At: at, Project: testProject, Subject: "mission/" + qBadTarget, Data: state}); err != nil {
		t.Fatal(err)
	}

	if err := b.Publish(context.Background(), confirmedEnvelope(qBlock, at.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}

	w.Close()

	calls := rec.snapshot()
	if len(calls) == 0 {
		t.Fatal("no rex call")
	}

	want := "AgentInk answer confirmed for question " + qBlock + ". Retrieve it with: agentink-cli answer " + qBlock + " --json"
	if got := calls[0][len(calls[0])-1]; got != want {
		t.Fatalf("wake prompt = %q, want %q", got, want)
	}
}

func TestDeliverAnswer_WorkerPoolRunsDistinctTargetsConcurrently(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	const (
		questionCount = 40
		poolSize      = 6
	)

	var (
		inFlight atomic.Int32
		peak     atomic.Int32
		calls    atomic.Int32
		overlap  = make(chan struct{})
		once     sync.Once
	)

	// The first delivery waits until a second one runs beside it, so the test
	// does not depend on how fast the publishing loop feeds the queue.
	runner := func(ctx context.Context, _ ...string) error {
		cur := inFlight.Add(1)

		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}

		defer inFlight.Add(-1)

		if cur >= 2 {
			once.Do(func() { close(overlap) })
		}

		select {
		case <-overlap:
		case <-ctx.Done():
			return ctx.Err()
		}

		time.Sleep(4 * time.Millisecond)
		calls.Add(1)

		return nil
	}

	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()

	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, CmdTimeout: 30 * time.Second, Concurrency: poolSize, QueueSize: 128,
		Runner: runner, Now: func() time.Time { return at },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed)

	for i := range questionCount {
		qid := fmt.Sprintf("01JBQ4P9V7G3ZK8XW2M5N6%04d", i)
		b.Replay(context.Background(), askedEnvelope(t, qid, fmt.Sprintf(`{"orchestrator":"rex","rex":{"block":"blk-%d","server":"srv-1"}}`, i), at))

		if err := b.Publish(context.Background(), confirmedEnvelope(qid, at.Add(time.Duration(i)*time.Millisecond))); err != nil {
			t.Fatal(err)
		}
	}

	w.Close()

	if got := peak.Load(); got < 2 || got > poolSize {
		t.Fatalf("peak delivery concurrency = %d, want in [2, %d]", got, poolSize)
	}

	if got := calls.Load(); got != questionCount*2 {
		t.Fatalf("rex calls = %d, want %d", got, questionCount*2)
	}
}

// While agentinkd's own REX_BLOCK is a live pane, rex looks for --block only in that
// pane's session, so a wake that names the block alone misses every other one.
func TestDeliverAnswer_NamesTheSessionOfTheBlock(t *testing.T) {
	t.Parallel()

	const blockID = "block:b-1"

	tests := []struct {
		name string
		rex  string
		want []string
	}{
		{
			name: "a full block id stands for its session",
			rex:  `{"block":"block:b-1"}`,
			want: []string{flagNoStart, flagSession, blockID, flagBlock, blockID},
		},
		{
			name: "a full block id wins over a session the pane may have left",
			rex:  `{"block":"block:b-1","session":"session:old","server":"srv-1"}`,
			want: []string{flagNoStart, flagServer, "srv-1", flagSession, blockID, flagBlock, blockID},
		},
		{
			name: "a block label keeps the session it came with",
			rex:  `{"block":"logs","session":"session:s-1"}`,
			want: []string{flagNoStart, flagSession, "session:s-1", flagBlock, "logs"},
		},
		{
			name: "a block label alone",
			rex:  `{"block":"logs"}`,
			want: []string{flagNoStart, flagBlock, "logs"},
		},
		{
			name: "a session alone",
			rex:  `{"session":"session:s-1"}`,
			want: []string{flagNoStart, flagSession, "session:s-1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
			refs := runtime.NewRefs()
			rec := &callRecorder{}

			if err := refs.Apply(askedEnvelope(t, qBlock, `{"orchestrator":"rex","rex":`+tt.rex+`}`, at)); err != nil {
				t.Fatal(err)
			}

			w := deliveranswer.New(deliveranswer.Options{Refs: refs, CmdTimeout: 2 * time.Second, Runner: rec.run})
			if err := w.Handle(context.Background(), confirmedEnvelope(qBlock, at.Add(time.Minute))); err != nil {
				t.Fatal(err)
			}

			w.Close()

			calls := rec.snapshot()
			if len(calls) != 2 {
				t.Fatalf("rex calls = %+v, want send and send-key", calls)
			}

			send := calls[0]
			if got := send[1 : len(send)-2]; send[0] != "send" || !slices.Equal(got, tt.want) {
				t.Errorf("rex send target = %v, want %v", got, tt.want)
			}

			key := calls[1]
			if got := key[1 : len(key)-1]; key[0] != "send-key" || !slices.Equal(got, tt.want) {
				t.Errorf("rex send-key target = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDeliverAnswer_WorkerPoolSaturatesToPoolSize(t *testing.T) {
	t.Parallel()

	const poolSize = 4

	var (
		inFlight  atomic.Int32
		peak      atomic.Int32
		saturated = make(chan struct{})
		once      sync.Once
	)

	runner := func(ctx context.Context, args ...string) error {
		if len(args) > 0 && args[0] == "send-key" {
			return nil
		}

		cur := inFlight.Add(1)

		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}

		defer inFlight.Add(-1)

		if cur == poolSize {
			once.Do(func() { close(saturated) })
		}

		select {
		case <-saturated:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	refs := runtime.NewRefs()

	w := deliveranswer.New(deliveranswer.Options{
		Refs: refs, CmdTimeout: 5 * time.Second, Concurrency: poolSize, QueueSize: 32,
		Runner: runner, Now: func() time.Time { return at },
	})

	// Pick distinct rex targets that hash to distinct lock stripes.
	for i := range 16 {
		qid := fmt.Sprintf("01JBQ4P9V7G3ZK8XW2M5N7%04d", i)
		if err := refs.Apply(askedEnvelope(t, qid, fmt.Sprintf(`{"orchestrator":"rex","rex":{"block":"block:sat-%d","server":"srv-%d"}}`, i, i), at)); err != nil {
			t.Fatal(err)
		}

		if err := w.Handle(context.Background(), confirmedEnvelope(qid, at.Add(time.Duration(i)*time.Millisecond))); err != nil {
			t.Fatal(err)
		}
	}

	w.Close()

	if got := peak.Load(); got != poolSize {
		t.Fatalf("peak delivery concurrency = %d, want exact poolSize %d", got, poolSize)
	}
}

func TestDeliverAnswer_QueueFullEmitsDeliveryFailed(t *testing.T) {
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

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()

	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, CmdTimeout: 5 * time.Second, Concurrency: 1, QueueSize: 1,
		Runner: runner, Now: func() time.Time { return at },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })

	for i := range 3 {
		qid := fmt.Sprintf("01JBQ4P9V7G3ZK8XW2M5N8%04d", i)
		b.Replay(context.Background(), askedEnvelope(t, qid, fmt.Sprintf(`{"orchestrator":"rex","rex":{"block":"block:qf-%d"}}`, i), at))
	}

	// Job 0 occupies the single worker; wait until it starts.
	_ = w.Handle(context.Background(), confirmedEnvelope("01JBQ4P9V7G3ZK8XW2M5N80000", at))

	<-started

	// Job 1 fills the 1-slot buffer.
	_ = w.Handle(context.Background(), confirmedEnvelope("01JBQ4P9V7G3ZK8XW2M5N80001", at.Add(time.Millisecond)))

	// Job 2 overflows -> emits DeliveryFailed("delivery queue full").
	_ = w.Handle(context.Background(), confirmedEnvelope("01JBQ4P9V7G3ZK8XW2M5N80002", at.Add(2*time.Millisecond)))

	close(release)
	w.Close()

	var sawQueueFull bool

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == runtime.EventDeliveryFailed && e.Subject == "question/01JBQ4P9V7G3ZK8XW2M5N80002" && strings.Contains(string(e.Data), "delivery queue full") {
			sawQueueFull = true
		}

		return nil
	})

	if !sawQueueFull {
		t.Fatal("expected DeliveryFailed with 'delivery queue full' for overflowing job")
	}
}

func TestDeliverAnswer_RetryDedupQueueFullClosedAndReasonRedaction(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	secretErr := "rex send failed: Authorization: Bearer sk-1234567890abcdefghijklmnop " + strings.Repeat("x", 700)

	w := deliveranswer.New(deliveranswer.Options{
		Bus: b, Refs: refs, CmdTimeout: 5 * time.Second, Concurrency: 1, QueueSize: 1,
		Runner: func(ctx context.Context, _ ...string) error {
			select {
			case started <- struct{}{}:
			default:
			}

			select {
			case <-release:
				return errors.New(secretErr)
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		Now: func() time.Time { return at },
	})

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })

	const (
		q1 = "01JBQ4P9V7G3ZK8XW2M5N90001"
		q2 = "01JBQ4P9V7G3ZK8XW2M5N90002"
		q3 = "01JBQ4P9V7G3ZK8XW2M5N90003"
	)

	b.Replay(context.Background(), askedEnvelope(t, q1, `{"orchestrator":"rex","rex":{"block":"block:r1"}}`, at))
	b.Replay(context.Background(), askedEnvelope(t, q2, `{"orchestrator":"rex","rex":{"block":"block:r2"}}`, at))
	b.Replay(context.Background(), askedEnvelope(t, q3, `{"orchestrator":"rex","rex":{"block":"block:r3"}}`, at))

	if err := w.RetryQuestion(context.Background(), testProject, q1); err != nil {
		t.Fatalf("RetryQuestion(q1): %v", err)
	}

	<-started

	// Duplicate retry for in-flight q1 -> ErrRetryAlreadyInFlight.
	if err := w.RetryQuestion(context.Background(), testProject, q1); !errors.Is(err, deliveranswer.ErrRetryAlreadyInFlight) {
		t.Fatalf("duplicate RetryQuestion(q1) = %v, want ErrRetryAlreadyInFlight", err)
	}

	// Fill 1-slot queue with q2, then q3 -> ErrQueueFull.
	if err := w.RetryQuestion(context.Background(), testProject, q2); err != nil {
		t.Fatalf("RetryQuestion(q2): %v", err)
	}

	if err := w.RetryQuestion(context.Background(), testProject, q3); !errors.Is(err, deliveranswer.ErrQueueFull) {
		t.Fatalf("overflow RetryQuestion(q3) = %v, want ErrQueueFull", err)
	}

	close(release)
	w.Close()

	// After Close -> ErrWorkerClosed.
	if err := w.RetryQuestion(context.Background(), testProject, q1); !errors.Is(err, deliveranswer.ErrWorkerClosed) {
		t.Fatalf("RetryQuestion after Close = %v, want ErrWorkerClosed", err)
	}

	assertRedactedDeliveryFailedReasons(t, store)
}

func assertRedactedDeliveryFailedReasons(t *testing.T, store *eventlog.Store) {
	t.Helper()

	var checked int

	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type != runtime.EventDeliveryFailed {
			return nil
		}

		var d struct {
			Reason string `json:"reason"`
		}

		_ = json.Unmarshal(e.Data, &d)
		checked++

		if strings.Contains(d.Reason, "sk-1234567890") {
			t.Errorf("secret leaked in DeliveryFailed reason: %q", d.Reason)
		}

		if len(d.Reason) > 512 {
			t.Errorf("DeliveryFailed reason length = %d, want <= 512", len(d.Reason))
		}

		return nil
	})

	if checked < 1 {
		t.Fatal("expected at least 1 DeliveryFailed event")
	}
}
