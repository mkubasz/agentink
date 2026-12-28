package activation_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activation"
)

const wait = 5 * time.Second

// counter is a Decide function that turns every command into one event whose id
// sorts like a ULID, and refuses the command named "refuse".
type counter struct {
	next    atomic.Int64
	running atomic.Int32
	overlap atomic.Bool
}

func (c *counter) decide(_ context.Context, _ uint64, cmd activation.Command) ([]activation.Event, error) {
	if c.running.Add(1) > 1 {
		c.overlap.Store(true)
	}

	defer c.running.Add(-1)

	if cmd.Name == "refuse" {
		return nil, &activation.RejectionError{Code: "refused", Message: "no"}
	}

	id := fmt.Sprintf("%026d", c.next.Add(1))

	return []activation.Event{{ID: id, Name: cmd.Name, Data: json.RawMessage(`{}`)}}, nil
}

func start(t *testing.T, opts ...activation.Option) (*activation.Activation, *counter, *activation.MemoryLog) {
	t.Helper()

	log := activation.NewMemoryLog()
	c := &counter{}

	a, err := activation.New(context.Background(), "profile/rome", log, c.decide, opts...)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	return a, c, log
}

func send(t *testing.T, a *activation.Activation, name string, expected *uint64) activation.Ack {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	ack, err := a.Send(ctx, activation.Command{ID: name, Name: name, ExpectedVersion: expected})
	if err != nil {
		t.Fatalf("Send(%s): %v", name, err)
	}

	return ack
}

func recv(t *testing.T, sub *activation.Subscription) activation.Event {
	t.Helper()

	select {
	case ev, ok := <-sub.Events():
		if !ok {
			t.Fatalf("subscription closed: %v", sub.Err())
		}

		return ev
	case <-time.After(wait):
		t.Fatal("no event received")
	}

	return activation.Event{}
}

func TestSend_AcceptsInOrderAndCountsVersions(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	for want := uint64(1); want <= 3; want++ {
		ack := send(t, a, "do", nil)
		if ack.Status != activation.StatusAccepted || ack.Version != want {
			t.Fatalf("ack = %+v, want accepted at version %d", ack, want)
		}
	}
}

func TestSend_StaleExpectedVersionIsAConflict(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)
	send(t, a, "do", nil)

	stale := uint64(0)

	ack := send(t, a, "do", &stale)
	if ack.Status != activation.StatusConflict || ack.Error == nil || ack.Version != 1 {
		t.Fatalf("ack = %+v, want a conflict at version 1 with an error", ack)
	}

	if got := log.Len(); got != 1 {
		t.Fatalf("log has %d events, want 1: a conflict must not append", got)
	}

	current := uint64(1)
	if ack := send(t, a, "do", &current); ack.Status != activation.StatusAccepted {
		t.Fatalf("a current expected version was refused: %+v", ack)
	}
}

func TestSend_RejectionCarriesTheCode(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)

	ack := send(t, a, "refuse", nil)
	if ack.Status != activation.StatusRejected || ack.Error == nil || ack.Error.Code != "refused" {
		t.Fatalf("ack = %+v, want rejected with code refused", ack)
	}

	if log.Len() != 0 {
		t.Fatal("a rejected command appended an event")
	}
}

func TestSend_NeverRunsTwoCommandsAtOnce(t *testing.T) {
	t.Parallel()

	a, c, _ := start(t)

	var wg sync.WaitGroup

	for range 50 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			send(t, a, "do", nil)
		}()
	}

	wg.Wait()

	if c.overlap.Load() {
		t.Fatal("two commands ran at the same time")
	}
}

func TestSubscribe_EveryDeviceSeesTheSameOrder(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	ctx := context.Background()

	pc, replay, err := a.Subscribe(ctx, "pc", "")
	if err != nil || replay != activation.ReplayNone {
		t.Fatalf("Subscribe pc = %v, %v", replay, err)
	}

	tab, _, err := a.Subscribe(ctx, "tablet", "")
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		send(t, a, "do", nil)
	}

	for range 3 {
		x, y := recv(t, pc), recv(t, tab)
		if x.ID != y.ID {
			t.Fatalf("devices disagree: %s vs %s", x.ID, y.ID)
		}
	}
}

func TestSubscribe_CursorReplaysWhatWasMissed(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)

	for range 4 {
		send(t, a, "do", nil)
	}

	events := log.All()
	cursor := events[1].ID

	sub, replay, err := a.Subscribe(context.Background(), "tablet", cursor)
	if err != nil || replay != activation.ReplayFromCursor {
		t.Fatalf("Subscribe = %v, %v", replay, err)
	}

	if got := recv(t, sub).ID; got != events[2].ID {
		t.Fatalf("first replayed = %s, want %s", got, events[2].ID)
	}

	if got := recv(t, sub).ID; got != events[3].ID {
		t.Fatalf("second replayed = %s, want %s", got, events[3].ID)
	}

	send(t, a, "do", nil)

	if got := recv(t, sub).ID; got != log.All()[4].ID {
		t.Fatalf("live event after replay = %s", got)
	}
}

func TestSubscribe_ReplayAndLiveHaveNoGapAndNoDuplicate(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)

	for range 5 {
		send(t, a, "do", nil)
	}

	cursor := log.All()[1].ID

	var wg sync.WaitGroup

	for range 40 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			send(t, a, "do", nil)
		}()
	}

	sub, _, err := a.Subscribe(context.Background(), "tablet", cursor)
	if err != nil {
		t.Fatal(err)
	}

	wg.Wait()

	all := log.All()
	for i := 2; i < len(all); i++ {
		if got := recv(t, sub).ID; got != all[i].ID {
			t.Fatalf("event %d = %s, want %s", i, got, all[i].ID)
		}
	}
}

func TestSubscribe_UnknownCursorMeansRefetch(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)
	send(t, a, "do", nil)

	_, replay, err := a.Subscribe(context.Background(), "tablet", "99999999999999999999999999")
	if err != nil || replay != activation.ReplayRefetch {
		t.Fatalf("Subscribe = %v, %v; want refetch", replay, err)
	}
}

func TestSubscribe_SlowDeviceIsDroppedAndOthersContinue(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t, activation.WithSubscriberBuffer(2))

	slow, _, err := a.Subscribe(context.Background(), "slow", "")
	if err != nil {
		t.Fatal(err)
	}

	fast, _, err := a.Subscribe(context.Background(), "fast", "")
	if err != nil {
		t.Fatal(err)
	}

	for range 6 {
		send(t, a, "do", nil)
		recv(t, fast)
	}

	deadline := time.After(wait)

	for open := true; open; {
		select {
		case _, open = <-slow.Events():
		case <-deadline:
			t.Fatal("the slow subscription was never closed")
		}
	}

	if !errors.Is(slow.Err(), activation.ErrSlowConsumer) {
		t.Fatalf("slow.Err = %v, want ErrSlowConsumer", slow.Err())
	}
}

func TestStartingAgainRestoresTheVersion(t *testing.T) {
	t.Parallel()

	log := activation.NewMemoryLog()
	c := &counter{}

	first, err := activation.New(context.Background(), "profile/rome", log, c.decide)
	if err != nil {
		t.Fatal(err)
	}

	send(t, first, "do", nil)
	send(t, first, "do", nil)

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := activation.New(context.Background(), "profile/rome", log, c.decide)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = second.Close() })

	if ack := send(t, second, "do", nil); ack.Version != 3 {
		t.Fatalf("version after restart = %d, want 3", ack.Version)
	}
}

func TestClose_IsIdempotentAndStopsSend(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	sub, _, err := a.Subscribe(context.Background(), "pc", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	if err := a.Close(); err != nil {
		t.Fatalf("second Close = %v", err)
	}

	if _, err := a.Send(context.Background(), activation.Command{ID: "x", Name: "do"}); !errors.Is(err, activation.ErrClosed) {
		t.Fatalf("Send after Close = %v, want ErrClosed", err)
	}

	if _, ok := <-sub.Events(); ok {
		t.Fatal("subscription still open after Close")
	}
}

func TestSend_FullMailboxPushesBack(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	log := activation.NewMemoryLog()

	block := func(ctx context.Context, _ uint64, _ activation.Command) ([]activation.Event, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}

		return nil, nil
	}

	a, err := activation.New(context.Background(), "profile/rome", log, block, activation.WithMailbox(1))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { close(release); _ = a.Close() })

	var full atomic.Bool

	var wg sync.WaitGroup

	for range 8 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()

			if _, err := a.Send(ctx, activation.Command{ID: "x", Name: "do"}); errors.Is(err, activation.ErrMailboxFull) {
				full.Store(true)
			}
		}()
	}

	wg.Wait()

	if !full.Load() {
		t.Fatal("no sender was told the mailbox is full")
	}
}

func TestActivation_EffectRunsAfterDecideAndBeforeAppend(t *testing.T) {
	t.Parallel()

	var seen []string

	log := activation.NewMemoryLog()
	c := &counter{}

	a, err := activation.New(context.Background(), "p", log, c.decide, activation.WithEffect(func(_ context.Context, cmd activation.Command, events []activation.Event) error {
		seen = append(seen, fmt.Sprintf("%s/%s/%d/%d", cmd.Name, cmd.Device, len(events), log.Len()))

		if cmd.Name == "veto" {
			return &activation.RejectionError{Code: "vetoed", Message: "the slice said no"}
		}

		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	ok, err := a.Send(context.Background(), activation.Command{ID: "1", Name: "go", Device: "ipad"})
	if err != nil || ok.Status != activation.StatusAccepted {
		t.Fatalf("ack = %+v, %v", ok, err)
	}

	veto, err := a.Send(context.Background(), activation.Command{ID: "2", Name: "veto"})
	if err != nil || veto.Status != activation.StatusRejected || veto.Error.Code != "vetoed" || veto.Version != 1 {
		t.Fatalf("veto ack = %+v, %v", veto, err)
	}

	// A command the decider refuses, or a stale one, never reaches the effect.
	_, _ = a.Send(context.Background(), activation.Command{ID: "3", Name: "refuse"})
	stale := uint64(0)
	_, _ = a.Send(context.Background(), activation.Command{ID: "4", Name: "go", ExpectedVersion: &stale})

	if want := []string{"go/ipad/1/0", "veto//1/1"}; fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Fatalf("effect saw %v, want %v", seen, want)
	}

	if log.Len() != 1 {
		t.Fatalf("log holds %d events, want 1 (a vetoed command appends nothing)", log.Len())
	}
}

func TestActivation_EmitAppendsInOrderWithTheCommandsAndFansOut(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)

	sub, _, err := a.Subscribe(context.Background(), "ipad", "")
	if err != nil {
		t.Fatal(err)
	}

	var versions []uint64

	for _, id := range []string{"00000000000000000000000001", "00000000000000000000000002"} {
		if err := a.Emit(context.Background(), func(v uint64) []activation.Event {
			versions = append(versions, v)

			return []activation.Event{{ID: id, Name: "bridged", Data: json.RawMessage(`{}`)}}
		}); err != nil {
			t.Fatal(err)
		}
	}

	if fmt.Sprint(versions) != "[0 1]" || log.Len() != 2 {
		t.Fatalf("versions %v, log %d", versions, log.Len())
	}

	for _, want := range []string{"00000000000000000000000001", "00000000000000000000000002"} {
		select {
		case ev := <-sub.Events():
			if ev.ID != want {
				t.Fatalf("got %s, want %s", ev.ID, want)
			}
		case <-time.After(wait):
			t.Fatal("no event")
		}
	}

	// A command after an emit sees the new version.
	two := uint64(2)

	if ack := send(t, a, "go", &two); ack.Status != activation.StatusAccepted {
		t.Fatalf("ack = %+v", ack)
	}
}

func sendAs(t *testing.T, a *activation.Activation, device, id, name string, expected *uint64) activation.Ack {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	ack, err := a.Send(ctx, activation.Command{Device: device, ID: id, Name: name, ExpectedVersion: expected})
	if err != nil {
		t.Fatalf("Send(%s): %v", id, err)
	}

	return ack
}

func TestDedupe_ARepeatedCommandIdReturnsTheFirstAckAndRunsNothingAgain(t *testing.T) {
	t.Parallel()

	a, c, log := start(t)

	first := sendAs(t, a, "ipad", "c1", "do", nil)
	again := sendAs(t, a, "ipad", "c1", "do", nil)

	if first.Status != activation.StatusAccepted || again != first {
		t.Fatalf("first %+v, again %+v", first, again)
	}

	if n := c.next.Load(); n != 1 {
		t.Fatalf("decide ran %d times, want 1", n)
	}

	if evs, _ := log.ReadAfter(context.Background(), ""); len(evs) != 1 {
		t.Fatalf("log holds %d events, want 1", len(evs))
	}
}

func TestDedupe_IsPerDeviceAndRefusesAnIdReusedForAnotherCommand(t *testing.T) {
	t.Parallel()

	a, c, _ := start(t)

	sendAs(t, a, "ipad", "c1", "do", nil)

	if ack := sendAs(t, a, "pc", "c1", "do", nil); ack.Status != activation.StatusAccepted || c.next.Load() != 2 {
		t.Fatalf("another device with the same id must run its own command: %+v", ack)
	}

	ack := sendAs(t, a, "ipad", "c1", "other", nil)
	if ack.Status != activation.StatusRejected || ack.Error == nil || ack.Error.Code != "command_id_reused" || c.next.Load() != 2 {
		t.Fatalf("ack = %+v", ack)
	}
}

func TestDedupe_ConflictsAreNotRemembered(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	stale := uint64(7)
	if ack := sendAs(t, a, "ipad", "c1", "do", &stale); ack.Status != activation.StatusConflict {
		t.Fatalf("ack = %+v", ack)
	}

	// The same id, now with the right expectation, runs.
	if ack := sendAs(t, a, "ipad", "c1", "do", nil); ack.Status != activation.StatusAccepted {
		t.Fatalf("ack = %+v", ack)
	}
}

func TestDedupe_TheWindowIsBounded(t *testing.T) {
	t.Parallel()

	a, c, _ := start(t, activation.WithDedupWindow(2))

	for _, id := range []string{"c1", "c2", "c3"} {
		sendAs(t, a, "ipad", id, "do", nil)
	}

	sendAs(t, a, "ipad", "c3", "do", nil) // inside the window: no second run

	if c.next.Load() != 3 {
		t.Fatalf("decide ran %d times, want 3", c.next.Load())
	}

	sendAs(t, a, "ipad", "c1", "do", nil) // fell out of the window: it runs again

	if c.next.Load() != 4 {
		t.Fatalf("decide ran %d times, want 4", c.next.Load())
	}
}

func TestSubscription_HeadIsTheLastEventOfTheLogAtSubscribeTime(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	empty, _, err := a.Subscribe(context.Background(), "d0", "")
	if err != nil {
		t.Fatal(err)
	}

	if empty.Head() != "" {
		t.Fatalf("head of an empty log = %q", empty.Head())
	}

	send(t, a, "one", nil)
	send(t, a, "two", nil)

	sub, _, err := a.Subscribe(context.Background(), "d1", "")
	if err != nil {
		t.Fatal(err)
	}

	if want := fmt.Sprintf("%026d", 2); sub.Head() != want {
		t.Fatalf("head = %q, want %q", sub.Head(), want)
	}
}
