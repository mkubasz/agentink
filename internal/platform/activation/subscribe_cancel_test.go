package activation

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSubscribeAs_CancelledAfterEnqueueDoesNotLeakSubscription(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})
	inDecide := make(chan struct{})

	log := NewMemoryLog()

	a, err := New(context.Background(), "profile/cancel", log, func(_ context.Context, _ uint64, cmd Command) ([]Event, error) {
		if cmd.Name == "block" {
			close(inDecide)
			<-gate
		}

		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	// Block the actor goroutine inside decide so the subscribe request sits in the mailbox.
	cmdDone := make(chan error, 1)

	go func() {
		_, err := a.Send(context.Background(), Command{ID: "blocker", Name: "block"})
		cmdDone <- err
	}()

	<-inDecide

	ctx, cancel := context.WithCancel(context.Background())
	subDone := make(chan error, 1)

	go func() {
		_, _, err := a.SubscribeAs(ctx, "ipad", "client", "")
		subDone <- err
	}()

	// Let SubscribeAs push its request into a.mailbox, then cancel before the actor handles it.
	time.Sleep(25 * time.Millisecond)
	cancel()

	if err := <-subDone; !errors.Is(err, context.Canceled) {
		close(gate)
		t.Fatalf("SubscribeAs err = %v, want context.Canceled", err)
	}

	close(gate)

	if err := <-cmdDone; err != nil {
		t.Fatalf("blocker command err = %v", err)
	}

	// Send a follow-up command to guarantee the actor has drained the queued subscribe request.
	if _, err := a.Send(context.Background(), Command{ID: "drain", Name: "noop"}); err != nil {
		t.Fatalf("drain command err = %v", err)
	}

	a.mu.Lock()
	leaked := len(a.subs)
	a.mu.Unlock()

	if leaked != 0 {
		t.Fatalf("a.subs has %d leaked subscription(s), want 0", leaked)
	}
}
