package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func TestClose_StopsWorkersAndModulesBeforeTheProfileAndTheInstanceLast(t *testing.T) {
	t.Parallel()

	a, err := New(config.Config{DataDir: t.TempDir()}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	var (
		mu    sync.Mutex
		steps []string
	)

	trace := func(step string) {
		mu.Lock()
		defer mu.Unlock()

		steps = append(steps, step)
	}

	a.HostRuntime.onClose, a.ProfileRuntime.onClose = trace, trace

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if err := a.Close(); err != nil {
		t.Fatalf("a second Close must be a no-op: %v", err)
	}

	want := []string{"quiesce", "workers", "modules", "index", "store", "instance"}
	if !slices.Equal(steps, want) {
		t.Fatalf("close order = %v, want %v", steps, want)
	}
}

// A hub that is opened and closed leaves no goroutine behind (a leak would grow with every idle
// close and reopen of a profile). It is not parallel: the count must not move under it.
func TestApp_CloseLeavesNoGoroutines(t *testing.T) { //nolint:paralleltest // the goroutine count must not move under it
	cycle := func() {
		a, err := New(config.Config{DataDir: t.TempDir()}, "test", nil)
		if err != nil {
			t.Fatal(err)
		}

		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}

	cycle() // the first cycle starts the process-wide helpers (DuckDB, loggers) that stay for good

	base := runtime.NumGoroutine()

	for range 3 {
		cycle()
	}

	deadline := time.Now().Add(10 * time.Second)

	for runtime.NumGoroutine() > base && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if got := runtime.NumGoroutine(); got > base {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d after three more hubs, %d before\n%s", got, base, buf[:runtime.Stack(buf, true)])
	}
}

// The sweeper finds nothing to close in a running hub: it holds the default profile's use.
func TestApp_SweeperNeverClosesTheProfileTheHubHolds(t *testing.T) {
	t.Parallel()

	a, err := New(config.Config{DataDir: t.TempDir()}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		a.sweep(ctx, time.Nanosecond, time.Millisecond)
	}()

	time.Sleep(80 * time.Millisecond)
	stop()
	<-done

	// The profile is still open and works: a write reaches its log.
	now := time.Now().UTC()
	probe := eventlog.Envelope{ID: eventlog.NewID(now), Type: "ProbeNoted", At: now, Project: "probe", Subject: "probe", Rev: 1, Data: json.RawMessage(`{}`)}

	if err := a.bus.Publish(t.Context(), probe); err != nil {
		t.Fatalf("the sweeper closed the profile the hub holds: %v", err)
	}
}

func TestSweepEvery_IsAThirdOfTheIdleTimeWithinBounds(t *testing.T) {
	t.Parallel()

	for idle, want := range map[time.Duration]time.Duration{
		15 * time.Minute: time.Minute, 90 * time.Second: 30 * time.Second, time.Second: 333333333 * time.Nanosecond, time.Millisecond: minSweepEvery,
	} {
		if got := sweepEvery(idle); got != want {
			t.Errorf("sweepEvery(%s) = %s, want %s", idle, got, want)
		}
	}
}

func queuedMissionEvent(t *testing.T) eventlog.Envelope {
	t.Helper()

	now := time.Now().UTC()

	data, err := json.Marshal(mission.QueuedData{MissionID: "m1", Project: "p", Prompt: "do it"})
	if err != nil {
		t.Fatal(err)
	}

	return eventlog.Envelope{ID: eventlog.NewID(now), Type: mission.EventMissionQueued, At: now, Project: "p", Subject: "mission/m1", Rev: 1, Data: data}
}

// A real ProfileRuntime goes through the registry's idle close: a mission keeps it open, an idle one
// is closed and reopens with its state (G14).
func TestProfileRuntime_IdleCloseSparesAMissionAndReopensWithItsState(t *testing.T) {
	t.Parallel()

	reg := tenancy.NewRegistry(profileOpener(config.Config{DataDir: t.TempDir()}, slog.New(slog.DiscardHandler), nil))
	reg.SetBusy((*ProfileRuntime).busy)

	t.Cleanup(func() { _ = reg.Close() })

	rt, release, err := reg.Acquire(t.Context(), tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	if err := rt.missions.Apply(queuedMissionEvent(t)); err != nil {
		t.Fatal(err)
	}

	if !rt.busy() {
		t.Fatal("a queued mission did not make the runtime busy")
	}

	probe := queuedMissionEvent(t)
	if err := rt.bus.Publish(t.Context(), probe); err != nil {
		t.Fatal(err)
	}

	release()

	if n, err := reg.CloseIdle(0); n != 0 || err != nil {
		t.Fatalf("a runtime with an active mission was closed: n=%d err=%v", n, err)
	}

	rt.missions = mission.NewMissions() // the mission ended: nothing is busy any more

	if n, err := reg.CloseIdle(0); n != 1 || err != nil {
		t.Fatalf("an idle runtime was not closed: n=%d err=%v", n, err)
	}

	reopened, release2, err := reg.Acquire(t.Context(), tenancy.DefaultScope())
	if err != nil {
		t.Fatalf("reopen after the idle close: %v", err)
	}

	defer release2()

	if reopened == rt {
		t.Fatal("the closed runtime was handed out again")
	}

	if seen := countEvent(t, reopened.store, probe.ID); seen != 1 {
		t.Fatalf("the reopened profile holds the event %d times, want its state back once", seen)
	}
}

func countEvent(t *testing.T, store *eventlog.Store, id string) int {
	t.Helper()

	seen := 0

	if err := store.ReplayAll(func(e eventlog.Envelope) error {
		if e.ID == id {
			seen++
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	return seen
}
