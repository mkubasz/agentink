package tenancy_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

type fakeRuntime struct {
	scope  tenancy.Scope
	closed atomic.Int32
}

func (f *fakeRuntime) Close() error { f.closed.Add(1); return nil }

func newRegistry(opens *atomic.Int32, now func() time.Time) *tenancy.Registry[*fakeRuntime] {
	return tenancy.NewRegistry(func(_ context.Context, s tenancy.Scope) (*fakeRuntime, error) {
		opens.Add(1)

		return &fakeRuntime{scope: s}, nil
	}, tenancy.WithClock(now))
}

func TestRegistry_OpensOncePerScopeUnderConcurrency(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	reg := newRegistry(&opens, time.Now)
	scope := tenancy.DefaultScope()

	var wg sync.WaitGroup

	for range 32 {
		wg.Go(func() {
			rt, release, err := reg.Acquire(t.Context(), scope)
			if err != nil || rt.scope != scope {
				t.Errorf("acquire: %v %+v", err, rt)
			}

			release()
		})
	}

	wg.Wait()

	if opens.Load() != 1 {
		t.Fatalf("opened %d times, want 1", opens.Load())
	}
}

func TestRegistry_ScopesAreIsolated(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	reg := newRegistry(&opens, time.Now)
	a, ra, _ := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "a"})
	b, rb, _ := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "b"})

	defer ra()
	defer rb()

	if a == b || opens.Load() != 2 {
		t.Fatalf("profiles share a runtime or opened %d", opens.Load())
	}
}

func TestRegistry_InvalidScopeIsNotOpened(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	reg := newRegistry(&opens, time.Now)

	_, _, err := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: ".."})
	if !errors.Is(err, tenancy.ErrInvalidScope) || opens.Load() != 0 {
		t.Fatalf("err %v opens %d", err, opens.Load())
	}
}

func TestRegistry_FailedOpenIsRetried(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	reg := tenancy.NewRegistry(func(_ context.Context, s tenancy.Scope) (*fakeRuntime, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("disk")
		}

		return &fakeRuntime{scope: s}, nil
	})

	if _, _, err := reg.Acquire(t.Context(), tenancy.DefaultScope()); err == nil {
		t.Fatal("want first open to fail")
	}

	rt, release, err := reg.Acquire(t.Context(), tenancy.DefaultScope())
	if err != nil || rt == nil {
		t.Fatalf("second acquire: %v", err)
	}

	release()
}

func TestRegistry_CloseIdleSkipsRuntimesInUse(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	clock := time.Unix(0, 0)
	reg := newRegistry(&opens, func() time.Time { return clock })

	busy, releaseBusy, _ := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "busy"})
	idle, releaseIdle, _ := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "idle"})

	releaseIdle()

	clock = clock.Add(time.Hour)

	if n, err := reg.CloseIdle(time.Minute); n != 1 || err != nil {
		t.Fatalf("closed %d err %v, want 1", n, err)
	}

	if idle.closed.Load() != 1 || busy.closed.Load() != 0 {
		t.Fatalf("idle closed %d busy closed %d", idle.closed.Load(), busy.closed.Load())
	}

	releaseBusy()

	// An idle one reopens on next use.
	if _, rel, _ := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "idle"}); rel != nil {
		rel()
	}

	if opens.Load() != 3 {
		t.Fatalf("opens %d, want 3", opens.Load())
	}
}

func TestRegistry_CloseClosesAllAndRefusesNewWork(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	reg := newRegistry(&opens, time.Now)
	rt, release, _ := reg.Acquire(t.Context(), tenancy.DefaultScope())

	release()

	if err := reg.Close(); err != nil || rt.closed.Load() != 1 {
		t.Fatalf("close: %v closed %d", err, rt.closed.Load())
	}

	if err := reg.Close(); err != nil || rt.closed.Load() != 1 {
		t.Fatalf("second close must be a no-op: %v closed %d", err, rt.closed.Load())
	}

	if _, _, err := reg.Acquire(t.Context(), tenancy.DefaultScope()); !errors.Is(err, tenancy.ErrRegistryClosed) {
		t.Fatalf("err %v, want ErrRegistryClosed", err)
	}
}

// A caller that stops waiting while another goroutine still opens the runtime must not
// race with the opener, and a failed open must not stay cached.
func TestRegistry_ACallerThatGivesUpWhileTheRuntimeOpensDoesNotRace(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})
	started := make(chan struct{})

	var opens atomic.Int32

	reg := tenancy.NewRegistry(func(context.Context, tenancy.Scope) (*fakeRuntime, error) {
		if opens.Add(1) == 1 {
			close(started)
			<-gate

			return nil, errors.New("disk full")
		}

		return &fakeRuntime{}, nil
	})

	scope := tenancy.DefaultScope()
	opener := make(chan error, 1)

	go func() {
		_, _, err := reg.Acquire(t.Context(), scope)
		opener <- err
	}()

	<-started

	ctx, cancel := context.WithCancel(t.Context())
	waiter := make(chan error, 1)

	go func() {
		_, _, err := reg.Acquire(ctx, scope)
		waiter <- err
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()
	close(gate) // the waiter's drop and the opener's write now run side by side

	if err := <-waiter; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter: %v", err)
	}

	if err := <-opener; err == nil {
		t.Fatal("the opener should see the failed open")
	}

	rt, release, err := reg.Acquire(t.Context(), scope)
	if err != nil || rt == nil {
		t.Fatalf("a failed open was cached: %v", err)
	}

	release()
}

// slowRuntime stands for a runtime that holds one exclusive resource (a DuckDB file): opening a
// second while the first is not closed is the failure CloseIdle must prevent.
type slowRuntime struct {
	held   *atomic.Int32
	closed atomic.Bool
}

func (s *slowRuntime) Close() error {
	time.Sleep(2 * time.Millisecond)
	s.closed.Store(true)
	s.held.Add(-1)

	return nil
}

func TestRegistry_AcquireDuringIdleCloseNeverHoldsTwoRuntimes(t *testing.T) {
	t.Parallel()

	var held, doubled atomic.Int32

	reg := tenancy.NewRegistry(func(context.Context, tenancy.Scope) (*slowRuntime, error) {
		if held.Add(1) > 1 {
			doubled.Add(1)
		}

		return &slowRuntime{held: &held}, nil
	})

	scope := tenancy.DefaultScope()
	stop := make(chan struct{})

	var wg sync.WaitGroup

	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}

				rt, release, err := reg.Acquire(t.Context(), scope)
				if err != nil {
					t.Errorf("acquire: %v", err)

					return
				}

				if rt.closed.Load() {
					t.Error("a closed runtime was handed out")
				}

				release()
			}
		})
	}

	for range 200 {
		if _, err := reg.CloseIdle(0); err != nil {
			t.Fatal(err)
		}

		time.Sleep(100 * time.Microsecond)
	}

	close(stop)
	wg.Wait()

	if doubled.Load() != 0 {
		t.Fatalf("%d times a second runtime was opened before the first was closed", doubled.Load())
	}

	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}

	if held.Load() != 0 {
		t.Fatalf("%d runtimes still open after Close", held.Load())
	}
}

func TestRegistry_BusyRuntimeIsNeverClosedAsIdle(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	reg := newRegistry(&opens, time.Now)

	var busy atomic.Bool

	reg.SetBusy(func(*fakeRuntime) bool { return busy.Load() })

	rt, release, err := reg.Acquire(t.Context(), tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	release()
	busy.Store(true)

	if n, _ := reg.CloseIdle(0); n != 0 || rt.closed.Load() != 0 {
		t.Fatalf("a busy runtime was closed: n=%d closed=%d", n, rt.closed.Load())
	}

	busy.Store(false)

	if n, _ := reg.CloseIdle(0); n != 1 || rt.closed.Load() != 1 {
		t.Fatalf("an idle runtime was not closed: n=%d closed=%d", n, rt.closed.Load())
	}
}

func TestRegistry_CloseWaitsForAnIdleCloseInFlight(t *testing.T) {
	t.Parallel()

	var held atomic.Int32

	reg := tenancy.NewRegistry(func(context.Context, tenancy.Scope) (*slowRuntime, error) {
		held.Add(1)

		return &slowRuntime{held: &held}, nil
	})

	_, release, err := reg.Acquire(t.Context(), tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	release()

	done := make(chan struct{})

	go func() {
		_, _ = reg.CloseIdle(0)

		close(done)
	}()

	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}

	<-done

	if held.Load() != 0 {
		t.Fatalf("%d runtimes still open", held.Load())
	}
}

func TestRegistry_CloseDuringOpenDoesNotDeadlockOrReturnClosedRuntime(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	releaseOpen := make(chan struct{})

	var rt *fakeRuntime

	reg := tenancy.NewRegistry(func(_ context.Context, s tenancy.Scope) (*fakeRuntime, error) {
		close(started)
		<-releaseOpen

		rt = &fakeRuntime{scope: s}

		return rt, nil
	})

	scope := tenancy.DefaultScope()
	acqErr := make(chan error, 1)

	go func() {
		got, rel, err := reg.Acquire(t.Context(), scope)
		if rel != nil {
			rel()
		}

		if err == nil && got != nil {
			acqErr <- errors.New("returned runtime after registry Close")

			return
		}

		acqErr <- err
	}()

	<-started

	// Waiter whose context cancels while Close is waiting for open: must not deadlock on r.mu.
	waitCtx, cancelWait := context.WithCancel(t.Context())
	waitDone := make(chan error, 1)

	go func() {
		_, rel, err := reg.Acquire(waitCtx, scope)
		if rel != nil {
			rel()
		}

		waitDone <- err
	}()

	time.Sleep(15 * time.Millisecond)

	closeDone := make(chan error, 1)

	go func() {
		closeDone <- reg.Close()
	}()

	time.Sleep(15 * time.Millisecond)
	cancelWait()

	select {
	case err := <-waitDone:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, tenancy.ErrRegistryClosed) {
			t.Fatalf("waiter err = %v", err)
		}
	case <-time.After(2 * time.Second):
		close(releaseOpen)
		t.Fatal("waiter deadlocked waiting on r.mu held by Close")
	}

	close(releaseOpen)

	if err := <-closeDone; err != nil {
		t.Fatalf("Close err = %v", err)
	}

	if err := <-acqErr; !errors.Is(err, tenancy.ErrRegistryClosed) {
		t.Fatalf("Acquire err = %v, want ErrRegistryClosed", err)
	}

	if rt == nil || rt.closed.Load() != 1 {
		t.Fatalf("opened runtime closed count = %d, want 1", rt.closed.Load())
	}
}

func TestRegistry_AcquirePassiveReleaseDoesNotRefreshLastUsed(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32

	clock := time.Unix(1000, 0)
	reg := newRegistry(&opens, func() time.Time { return clock })

	// Passive holder opens profile at t=1000 and holds it for an hour.
	passiveRT, releasePassive, err := reg.AcquirePassive(t.Context(), tenancy.Scope{User: "u", Profile: "passive"})
	if err != nil {
		t.Fatal(err)
	}

	// Active holder opens another profile at t=1000 and holds it for an hour.
	activeRT, releaseActive, err := reg.Acquire(t.Context(), tenancy.Scope{User: "u", Profile: "active"})
	if err != nil {
		t.Fatal(err)
	}

	clock = clock.Add(time.Hour)

	releasePassive()
	releaseActive()

	// Immediately after release, CloseIdle(time.Minute) reaps the passive profile in the same pass
	// (its lastUsed is still t=1000), while keeping the active profile (its release refreshed lastUsed).
	n, err := reg.CloseIdle(time.Minute)
	if err != nil || n != 1 {
		t.Fatalf("CloseIdle = (%d, %v), want (1, nil)", n, err)
	}

	if passiveRT.closed.Load() != 1 || activeRT.closed.Load() != 0 {
		t.Fatalf("passive closed=%d active closed=%d, want 1 and 0", passiveRT.closed.Load(), activeRT.closed.Load())
	}
}
