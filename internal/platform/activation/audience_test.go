package activation_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activation"
)

func emitOne(t *testing.T, a *activation.Activation, id string, audience ...string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()

	err := a.Emit(ctx, func(uint64) []activation.Event {
		return []activation.Event{{ID: id, Name: "e", Data: json.RawMessage(`{}`), Audience: audience}}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func drain(sub *activation.Subscription, d time.Duration) []string {
	var ids []string

	timer := time.After(d)

	for {
		select {
		case ev, ok := <-sub.Events():
			if !ok {
				return ids
			}

			ids = append(ids, ev.ID)
		case <-timer:
			return ids
		}
	}
}

func TestSubscribeAs_LiveEventsAreFilteredByAudience(t *testing.T) {
	t.Parallel()

	a, _, _ := start(t)

	ctx := context.Background()

	client, _, _ := a.SubscribeAs(ctx, "d1", "client", "")
	reader, _, _ := a.SubscribeAs(ctx, "d2", "reader", "")
	plain, _, _ := a.Subscribe(ctx, "d3", "")

	emitOne(t, a, "000000000000000000000000A1", "client")
	emitOne(t, a, "000000000000000000000000A2")
	emitOne(t, a, "000000000000000000000000A3", "reader", "client")

	if got := drain(client, 100*time.Millisecond); len(got) != 3 {
		t.Fatalf("client saw %v", got)
	}

	if got := drain(reader, 100*time.Millisecond); len(got) != 2 || got[0] != "000000000000000000000000A2" {
		t.Fatalf("reader saw %v", got)
	}

	// A subscriber without a kind sees only what has no audience restriction.
	if got := drain(plain, 100*time.Millisecond); len(got) != 1 || got[0] != "000000000000000000000000A2" {
		t.Fatalf("plain saw %v", got)
	}
}

func TestSubscribeAs_ReplayIsFilteredByAudienceAndTheCursorStillWorks(t *testing.T) {
	t.Parallel()

	a, _, log := start(t)

	emitOne(t, a, "000000000000000000000000B1", "client")
	emitOne(t, a, "000000000000000000000000B2", "reader")
	emitOne(t, a, "000000000000000000000000B3", "client")

	if log.Len() != 3 {
		t.Fatalf("the log holds %d events", log.Len())
	}

	// The reader has the cursor of an event it never saw (B1 is the client's): the replay is what it may see.
	sub, replay, err := a.SubscribeAs(context.Background(), "d", "reader", "000000000000000000000000B1")
	if err != nil || replay != activation.ReplayFromCursor {
		t.Fatalf("replay = %v, err = %v", replay, err)
	}

	if got := drain(sub, 100*time.Millisecond); len(got) != 1 || got[0] != "000000000000000000000000B2" {
		t.Fatalf("reader replay = %v", got)
	}
}
