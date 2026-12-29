package session_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func TestWake_DropsPermanentErrNoProfileWithoutRetrying(t *testing.T) {
	t.Parallel()

	var deletedCalls atomic.Int32

	deletedSeen := make(chan struct{})
	probe1Seen := make(chan struct{})
	probe2Seen := make(chan struct{})

	deletedScope := tenancy.Scope{User: tenancy.DefaultUser, Profile: "deleted"}
	probe1Scope := tenancy.Scope{User: tenancy.DefaultUser, Profile: "probe1"}
	probe2Scope := tenancy.Scope{User: tenancy.DefaultUser, Profile: "probe2"}

	r := newFeedRig(t)
	hub := session.New(session.Config{
		DataDir:    r.data,
		RetryAfter: time.Hour, // never fires on a timer; synchronization is strictly via Wake
		Hold: func(_ context.Context, scope tenancy.Scope) (func(), error) {
			switch scope {
			case deletedScope:
				if deletedCalls.Add(1) == 1 {
					close(deletedSeen)
				}

				return nil, session.ErrNoProfile
			case probe1Scope:
				close(probe1Seen)

				return func() {}, nil
			case probe2Scope:
				close(probe2Seen)

				return func() {}, nil
			default:
				return func() {}, nil
			}
		},
		Feed: func(_ tenancy.Scope) session.FeedSource { return r.store },
	})

	t.Cleanup(func() { _ = hub.Close(context.Background()) })

	hub.Wake(deletedScope)

	select {
	case <-deletedSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("ringLoop did not process initial deletedScope wake")
	}

	// Trigger two subsequent wakes on distinct valid scopes. Because ringLoop drains every
	// entry in h.pending on each bell, if deletedScope had been re-queued for retry it would
	// be invoked again before probe2 finishes (independent of timer scheduling).
	hub.Wake(probe1Scope)

	select {
	case <-probe1Seen:
	case <-time.After(2 * time.Second):
		t.Fatal("ringLoop did not process probe1 wake")
	}

	hub.Wake(probe2Scope)

	select {
	case <-probe2Seen:
	case <-time.After(2 * time.Second):
		t.Fatal("ringLoop did not process probe2 wake")
	}

	if err := hub.Close(context.Background()); err != nil {
		t.Fatalf("hub.Close: %v", err)
	}

	if got := deletedCalls.Load(); got != 1 {
		t.Fatalf("Hold called %d times for permanent ErrNoProfile, want 1", got)
	}
}

func TestWake_RetriesTransientErrorAndRecovers(t *testing.T) {
	t.Parallel()

	var holdCalls atomic.Int32

	recovered := make(chan struct{})

	r := newFeedRig(t)
	hub := session.New(session.Config{
		DataDir:    r.data,
		RetryAfter: 15 * time.Millisecond,
		Hold: func(_ context.Context, _ tenancy.Scope) (func(), error) {
			n := holdCalls.Add(1)
			if n < 3 {
				return nil, errors.New("temporary disk busy")
			}

			if n == 3 {
				close(recovered)
			}

			return func() {}, nil
		},
		Feed: func(_ tenancy.Scope) session.FeedSource { return r.store },
	})

	t.Cleanup(func() { _ = hub.Close(context.Background()) })

	hub.Wake(tenancy.DefaultScope())

	select {
	case <-recovered:
	case <-time.After(2 * time.Second):
		t.Fatalf("transient wake did not recover; holdCalls=%d", holdCalls.Load())
	}
}
