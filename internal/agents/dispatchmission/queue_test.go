package dispatchmission_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type concurrencyTrackingRuntime struct {
	fakeRuntime
	inFlight    atomic.Int32
	peakFlight  atomic.Int32
	launchDelay time.Duration
}

func (r *concurrencyTrackingRuntime) Launch(ctx context.Context, req runtime.LaunchRequest) (runtime.LaunchHandle, error) {
	cur := r.inFlight.Add(1)
	for {
		peak := r.peakFlight.Load()
		if cur <= peak || r.peakFlight.CompareAndSwap(peak, cur) {
			break
		}
	}

	defer r.inFlight.Add(-1)

	if r.launchDelay > 0 {
		time.Sleep(r.launchDelay)
	}

	return r.fakeRuntime.Launch(ctx, req)
}

func setupQueuedDispatch(t *testing.T, maxActive *atomic.Int32, launchConc int, rt runtime.Runtime) (*dispatchmission.Handler, *mission.Missions) {
	t.Helper()

	repo := t.TempDir()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	h := dispatchmission.New(dispatchmission.Options{
		Bus:               b,
		Projects:          fakeProjects{bySlug: map[string]api.Project{testProjectAgentInk: {Slug: testProjectAgentInk, Path: repo, Type: "go"}}},
		Missions:          missions,
		Runtime:           rt,
		EnableLaunch:      true,
		MaxActive:         int(maxActive.Load()),
		MaxActiveFn:       func() int { return int(maxActive.Load()) },
		QueueEnabled:      true,
		LaunchConcurrency: launchConc,
		DataDir:           t.TempDir(),
	})
	b.React("agents.dispatchmission", h.HandleEvent,
		mission.EventMissionFinished, mission.EventMissionFailed, mission.EventMissionStopped)

	t.Cleanup(h.Close)

	return h, missions
}

func waitForStatus(t *testing.T, missions *mission.Missions, id, want string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute) // git is slow on a busy computer
	for time.Now().Before(deadline) {
		v, _ := missions.Get(id)
		if v.Status == want {
			return
		}

		if mission.IsTerminalMissionStatus(v.Status) {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	got, _ := missions.Get(id)
	t.Fatalf("mission %s status=%q (%s), want %q", id, got.Status, got.Reason, want)
}

func launchBatchForQueueTest(t *testing.T, h *dispatchmission.Handler, count int) []api.MissionView {
	t.Helper()

	views := make([]api.MissionView, count)
	ctx := context.Background()

	for i := range count {
		v, created, err := h.Launch(ctx, testProjectAgentInk, api.LaunchMissionRequest{
			Prompt:         fmt.Sprintf("task %d", i),
			IdempotencyKey: fmt.Sprintf("q-k-%d", i),
			ShareFolder:    true, // these tests are about the slots
		})
		if err != nil || !created {
			t.Fatalf("Launch %d = (%+v, %v, %v)", i, v, created, err)
		}

		views[i] = v
	}

	return views
}

func TestDispatchMission_QueuedConsumerAutoDispatchesOnSlotFreeAndCapacityIncrease(t *testing.T) {
	t.Parallel()

	var maxActive atomic.Int32
	maxActive.Store(2)

	rt := &concurrencyTrackingRuntime{launchDelay: 5 * time.Millisecond}
	h, missions := setupQueuedDispatch(t, &maxActive, 4, rt)

	ctx := context.Background()

	// Launch 5 missions with maxActive=2: first 2 run, next 3 queue in FIFO order.
	views := launchBatchForQueueTest(t, h, 5)

	if views[0].Status != mission.MissionStatusRunning || views[1].Status != mission.MissionStatusRunning {
		t.Fatalf("first two should run immediately: %q, %q", views[0].Status, views[1].Status)
	}

	for i := 2; i < 5; i++ {
		if views[i].Status != mission.MissionStatusQueued {
			t.Fatalf("mission %d status=%q, want queued", i, views[i].Status)
		}
	}

	if depth := h.QueueDepth(); depth != 3 {
		t.Fatalf("QueueDepth = %d, want 3", depth)
	}

	// Stopping a queued mission (#3) removes it without ever launching it.
	if _, err := h.Stop(ctx, views[3].MissionID); err != nil {
		t.Fatalf("Stop queued mission: %v", err)
	}

	// Stopping running mission #0 frees a slot and dispatches #2 automatically.
	if _, err := h.Stop(ctx, views[0].MissionID); err != nil {
		t.Fatalf("Stop running mission: %v", err)
	}

	waitForStatus(t, missions, views[2].MissionID, mission.MissionStatusRunning)

	// Raising maxActive live in Profile wakes the consumer and dispatches #4 immediately.
	maxActive.Store(100)
	h.NotifyCapacityChanged()

	waitForStatus(t, missions, views[4].MissionID, mission.MissionStatusRunning)

	// Stopped queued mission #3 stayed stopped and was never launched.
	if v3, _ := missions.Get(views[3].MissionID); v3.Status != mission.MissionStatusStopped || len(v3.Handle) != 0 {
		t.Fatalf("stopped queued mission mutated: %+v", v3)
	}

	if got := missions.RunningCount(); got != 3 {
		t.Fatalf("RunningCount = %d, want 3 (#1, #2, #4)", got)
	}
}

func TestDispatchMission_Scale100MissionsBoundedLaunchWorkers(t *testing.T) {
	t.Parallel()

	var maxActive atomic.Int32
	maxActive.Store(100)

	const (
		totalMissions = 100
		launchWorkers = 6
	)

	rt := &concurrencyTrackingRuntime{launchDelay: 2 * time.Millisecond}
	h, missions := setupQueuedDispatch(t, &maxActive, launchWorkers, rt)

	var wg sync.WaitGroup

	errCh := make(chan error, totalMissions)

	for i := range totalMissions {
		wg.Add(1)

		go func(idx int) {
			defer wg.Done()

			_, _, err := h.Launch(context.Background(), testProjectAgentInk, api.LaunchMissionRequest{
				Prompt:         fmt.Sprintf("scale mission %d", idx),
				IdempotencyKey: fmt.Sprintf("scale-100-%d", idx),
				ShareFolder:    true,
			})
			if err != nil {
				errCh <- err
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent launch failed: %v", err)
	}

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && missions.RunningCount() < totalMissions {
		time.Sleep(10 * time.Millisecond)
	}

	if got := missions.RunningCount(); got != totalMissions {
		t.Fatalf("RunningCount = %d, want %d", got, totalMissions)
	}

	if peak := rt.peakFlight.Load(); peak > launchWorkers {
		t.Fatalf("peak concurrent Runtime.Launch = %d, want <= %d", peak, launchWorkers)
	}
}
