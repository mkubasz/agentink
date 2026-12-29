package sessionclient_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/sessionclient"
	"github.com/mkubasz/agentink/internal/platform/session"
)

func ver(n uint64) *uint64 { return &n }

func TestOrderedCommandsAndEventsReachBothDevices(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)
	b := r.client(t, tokPC, "pc", newClock(false), nil)

	subA, subB := a.c.Subscribe(), b.c.Subscribe()

	waitState(t, a.c, sessionclient.StateReady)
	waitState(t, b.c, sessionclient.StateReady)

	var last string

	for i := 1; i <= 5; i++ {
		ack, err := a.c.Send(t.Context(), answerCmd(i))
		if err != nil || ack.Status != sessionclient.StatusAccepted || ack.Version == nil || *ack.Version != uint64(i) {
			t.Fatalf("command %d: ack %+v, err %v", i, ack, err)
		}
	}

	for _, sub := range []*sessionclient.Subscription{subA, subB} {
		last = ""

		for i := 1; i <= 5; i++ {
			ev := nextEvent(t, sub)
			if ev.Name != session.EventAnswerRecorded || ev.ID <= last {
				t.Fatalf("event %d out of order or wrong: %+v after %q", i, ev, last)
			}

			last = ev.ID
		}
	}

	// the cursor moves after the event is delivered, so it follows a moment later
	deadline := time.Now().Add(wait)
	for stored, _ := b.store.Load(); stored != last || b.c.Cursor() != last; stored, _ = b.store.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("cursor %q, stored %q, want the last event %q", b.c.Cursor(), stored, last)
		}

		time.Sleep(2 * time.Millisecond)
	}
}

func TestStaleExpectedVersionIsAConflict(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)
	b := r.client(t, tokPC, "pc", newClock(false), nil)

	waitState(t, a.c, sessionclient.StateReady)
	waitState(t, b.c, sessionclient.StateReady)

	if ack, err := a.c.Send(t.Context(), answerCmd(1)); err != nil || ack.Status != sessionclient.StatusAccepted {
		t.Fatalf("first: %+v %v", ack, err)
	}

	stale := answerCmd(2)
	stale.ExpectedVersion = ver(0)

	ack, err := b.c.Send(t.Context(), stale)
	if err != nil || ack.Status != sessionclient.StatusConflict || ack.Error == nil || ack.Version == nil || *ack.Version != 1 {
		t.Fatalf("stale command: %+v %v", ack, err)
	}

	fresh := answerCmd(2)
	fresh.ExpectedVersion = ver(1)

	if ack, err := b.c.Send(t.Context(), fresh); err != nil || ack.Status != sessionclient.StatusAccepted {
		t.Fatalf("fresh command: %+v %v", ack, err)
	}

	if ack, err := b.c.Send(t.Context(), sessionclient.Command{Name: "mission.launch"}); err != nil || ack.Status != sessionclient.StatusRejected || ack.Error.Code != "command_not_allowed" {
		t.Fatalf("a command the channel does not allow: %+v %v", ack, err)
	}
}

func TestServerRestartThenResumeWithReplay(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)
	b := r.client(t, tokPC, "pc", newClock(true), nil)

	sub := a.c.Subscribe()

	waitState(t, a.c, sessionclient.StateReady)
	waitState(t, b.c, sessionclient.StateReady)

	<-a.refetches // the first connection has no history: the UI loads REST once

	if _, err := b.c.Send(t.Context(), answerCmd(1)); err != nil {
		t.Fatal(err)
	}

	first := nextEvent(t, sub)

	r.stop() // bye shutdown: the client treats it as reconnectable
	a.clock.waitSleep(t)
	waitState(t, a.c, sessionclient.StateBackoff)

	r.start()

	b2 := r.client(t, tokPC, "pc2", newClock(false), nil)
	waitState(t, b2.c, sessionclient.StateReady)

	for i := 2; i <= 3; i++ {
		if ack, err := b2.c.Send(t.Context(), answerCmd(i)); err != nil || ack.Status != sessionclient.StatusAccepted || *ack.Version != uint64(i) {
			t.Fatalf("command %d after restart: %+v %v", i, ack, err)
		}
	}

	a.clock.release(t)
	waitState(t, a.c, sessionclient.StateReady)

	got := []string{nextEvent(t, sub).ID, nextEvent(t, sub).ID}
	if got[0] <= first.ID || got[1] <= got[0] {
		t.Fatalf("replay not in order after the cursor: %v after %s", got, first.ID)
	}

	select {
	case <-a.refetches:
		t.Fatal("a replay inside the window must not ask the UI to refetch")
	default:
	}
}

func TestCursorOutsideTheWindowAsksTheUIToRefetch(t *testing.T) {
	t.Parallel()

	r := newRig(t, 2)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)
	b := r.client(t, tokPC, "pc", newClock(true), nil)

	waitState(t, a.c, sessionclient.StateReady)
	waitState(t, b.c, sessionclient.StateReady)

	<-a.refetches // the first connection has no history either

	sub := a.c.Subscribe()

	if _, err := b.c.Send(t.Context(), answerCmd(1)); err != nil {
		t.Fatal(err)
	}

	nextEvent(t, sub)

	r.stop()
	a.clock.waitSleep(t)
	r.start()

	b2 := r.client(t, tokPC, "pc2", newClock(false), nil)
	waitState(t, b2.c, sessionclient.StateReady)

	for i := 2; i <= 8; i++ {
		if _, err := b2.c.Send(t.Context(), answerCmd(i)); err != nil {
			t.Fatal(err)
		}
	}

	a.clock.release(t)
	waitState(t, a.c, sessionclient.StateReady)

	select {
	case <-a.refetches:
	case <-time.After(wait):
		t.Fatal("the cursor is behind the replay window and the UI was not asked to refetch")
	}
}

func TestRevokedDeviceStopsRetrying(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	clock := newClock(false)
	a := r.client(t, tokIpad, "ipad", clock, nil)

	waitState(t, a.c, sessionclient.StateReady)
	r.auth.revoke("ipad")
	waitState(t, a.c, sessionclient.StateRevoked)

	select {
	case <-a.c.Done():
	case <-time.After(wait):
		t.Fatal("the client did not stop")
	}

	if !errors.Is(a.c.Err(), sessionclient.ErrRevoked) {
		t.Fatalf("err %v", a.c.Err())
	}

	if len(clock.all()) != 0 {
		t.Fatalf("a revoked device must not back off and retry: %v", clock.all())
	}

	if _, err := a.c.Send(t.Context(), answerCmd(1)); !errors.Is(err, sessionclient.ErrNotReady) {
		t.Fatalf("send after revoke: %v", err)
	}

	if s := a.c.Subscribe(); s.Err() == nil {
		t.Fatal("a subscription on a revoked client must be closed")
	}
}

func TestUnknownTokenIsRefusedWithoutRetry(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	clock := newClock(false)
	a := r.client(t, "not-a-token", "ipad", clock, nil)

	waitState(t, a.c, sessionclient.StateRevoked)

	if len(clock.all()) != 0 {
		t.Fatalf("retried: %v", clock.all())
	}
}

func TestTokenNeverInURLOrLogs(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)

	waitState(t, a.c, sessionclient.StateReady)

	if _, err := a.c.Send(t.Context(), answerCmd(1)); err != nil {
		t.Fatal(err)
	}

	r.stop()
	a.clock.waitSleep(t)

	for _, u := range r.seenURLs() {
		if strings.Contains(u, "SECRET") || strings.Contains(u, "?") {
			t.Fatalf("the token or a query is in the URL: %s", u)
		}
	}

	for name, logs := range map[string]string{"client": a.log.String(), "hub": r.hubLogs()} {
		if strings.Contains(logs, "SECRET") {
			t.Fatalf("the token is in the %s log:\n%s", name, logs)
		}
	}

	if a.log.String() == "" {
		t.Fatal("the test saw no client log at all")
	}
}

func TestConfigRefusesATokenInTheURLAndPlainWSOffLoopback(t *testing.T) {
	t.Parallel()

	base := sessionclient.Config{DeviceID: "ipad", Token: "t"}

	for name, url := range map[string]string{
		"query":    "wss://hub.example/v1/session?token=abc",
		"userinfo": "wss://user:" + "x@hub.example/v1/session",
		"plain ws": "ws://hub.example/v1/session",
		"scheme":   "https://hub.example/v1/session",
	} {
		cfg := base
		cfg.URL = url

		if _, err := sessionclient.New(cfg); err == nil {
			t.Errorf("%s: %s should be refused", name, url)
		}
	}

	cfg := base
	cfg.URL = "wss://hub.example/v1/session"

	if _, err := sessionclient.New(cfg); err != nil {
		t.Errorf("a wss URL is fine: %v", err)
	}

	cfg = sessionclient.Config{URL: "wss://hub.example/v1/session", DeviceID: "ipad"}
	if _, err := sessionclient.New(cfg); err == nil {
		t.Error("a remote hub needs a token")
	}
}

func TestBackoffGrowsAndIsCappedWithJitter(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	addr := r.addr
	r.stop() // nothing listens: every dial is refused

	clock := newClock(true)
	a := r.client(t, tokIpad, "ipad", clock, func(c *sessionclient.Config) {
		c.URL = "ws://" + addr + "/v1/session"
		c.BackoffBase = 100 * time.Millisecond
		c.BackoffMax = 500 * time.Millisecond
		c.Jitter = func() float64 { return 1 } // the longest wait of each step
	})

	for range 6 {
		clock.waitSleep(t)
	}

	_ = a.c.Close()

	want := []int{100, 200, 400, 500, 500, 500} // milliseconds
	got := clock.all()

	for i, w := range want {
		if got[i] != time.Duration(w)*time.Millisecond {
			t.Fatalf("delays %v, want %v ms", got[:len(want)], want)
		}
	}
}

func TestBackoffJitterBounds(t *testing.T) {
	t.Parallel()

	for _, j := range []float64{0, 0.5} {
		clock := newClock(true)
		r := newRig(t, 0)
		addr := r.addr
		r.stop()

		a := r.client(t, tokIpad, "ipad", clock, func(c *sessionclient.Config) {
			c.URL = "ws://" + addr + "/v1/session"
			c.BackoffBase = 200 * time.Millisecond
			c.Jitter = func() float64 { return j }
		})

		d := clock.waitSleep(t)
		_ = a.c.Close()

		want := 100*time.Millisecond + time.Duration(j*float64(100*time.Millisecond))
		if d != want {
			t.Fatalf("jitter %v: delay %v, want %v", j, d, want)
		}
	}
}

func TestBackoffResetsAfterAWelcome(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), func(c *sessionclient.Config) { c.BackoffBase = 100 * time.Millisecond })

	waitState(t, a.c, sessionclient.StateReady)
	r.stop()

	if d := a.clock.waitSleep(t); d != 50*time.Millisecond { // jitter 0: half of the base
		t.Fatalf("first delay %v", d)
	}

	a.clock.release(t) // dial fails again: the hub is still down

	if d := a.clock.waitSleep(t); d != 100*time.Millisecond {
		t.Fatalf("second delay %v", d)
	}

	r.start()
	a.clock.release(t)
	waitState(t, a.c, sessionclient.StateReady)
	r.stop()

	if d := a.clock.waitSleep(t); d != 50*time.Millisecond {
		t.Fatalf("after a welcome the delay starts again, got %v", d)
	}
}

func TestCloseIsIdempotentAndEndsSubscriptions(t *testing.T) {
	t.Parallel()

	r := newRig(t, 0)
	a := r.client(t, tokIpad, "ipad", newClock(false), nil)
	sub := a.c.Subscribe()

	waitState(t, a.c, sessionclient.StateReady)

	if err := a.c.Close(); err != nil {
		t.Fatal(err)
	}

	if err := a.c.Close(); err != nil {
		t.Fatal(err)
	}

	if a.c.State() != sessionclient.StateClosed {
		t.Fatalf("state %s", a.c.State())
	}

	if _, ok := <-sub.C; ok {
		t.Fatal("the subscription must be closed")
	}

	if err := a.c.Start(t.Context()); !errors.Is(err, sessionclient.ErrStarted) {
		t.Fatalf("second start: %v", err)
	}
}

func TestCloseBeforeStartClosesDoneAndStartIsNoOp(t *testing.T) {
	t.Parallel()

	c, err := sessionclient.New(sessionclient.Config{
		URL:      "ws://127.0.0.1:1/v1/session",
		DeviceID: "dev-preclose",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("Close before Start: %v", err)
	}

	select {
	case <-c.Done():
	case <-time.After(time.Second):
		t.Fatal("Done was not closed by Close before Start")
	}

	if c.State() != sessionclient.StateClosed {
		t.Fatalf("state = %s, want closed", c.State())
	}

	if err := c.Start(t.Context()); err != nil {
		t.Fatalf("Start after Close returned %v, want nil no-op", err)
	}

	if c.State() != sessionclient.StateClosed {
		t.Fatalf("state after no-op Start = %s, want closed", c.State())
	}
}

func TestStartAndCloseConcurrentNoRace(t *testing.T) {
	t.Parallel()

	for range 25 {
		c, err := sessionclient.New(sessionclient.Config{
			URL:      "ws://127.0.0.1:1/v1/session",
			DeviceID: "dev-race",
			Sleep: func(ctx context.Context, _ time.Duration) error {
				<-ctx.Done()

				return ctx.Err()
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		done := make(chan struct{})

		go func() {
			defer close(done)

			_ = c.Close()
		}()

		_ = c.Start(t.Context())

		<-done

		select {
		case <-c.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("Done not closed after concurrent Start/Close")
		}
	}
}
