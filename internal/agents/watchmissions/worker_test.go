package watchmissions_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type stubRuntime struct {
	mu      sync.Mutex
	calls   atomic.Int32
	results []inspectStep
}

type inspectStep struct {
	res runtime.InspectResult
	err error
}

const (
	testWatchProject = "agentink"
	testWatchProfile = "agy"

	testKeyRexSession = "rex_session"
	testKeyRexBlock   = "rex_block"
)

func (*stubRuntime) Kind() string { return rex.RuntimeKindRex }

func (*stubRuntime) Capabilities() runtime.RuntimeCapabilities { return runtime.RuntimeCapabilities{} }

func (*stubRuntime) Launch(context.Context, runtime.LaunchRequest) (runtime.LaunchHandle, error) {
	return runtime.LaunchHandle{}, nil
}

func (*stubRuntime) Focus(context.Context, runtime.LaunchHandle) (runtime.FocusResult, error) {
	return runtime.FocusResult{}, nil
}

func (*stubRuntime) SendInput(context.Context, runtime.LaunchHandle, string) error { return nil }

func (*stubRuntime) Stop(context.Context, runtime.LaunchHandle) error { return nil }

func (s *stubRuntime) Inspect(context.Context, runtime.LaunchHandle) (runtime.InspectResult, error) {
	s.calls.Add(1)

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.results) == 0 {
		return runtime.InspectResult{State: runtime.InspectRunning}, nil
	}

	step := s.results[0]
	if len(s.results) > 1 {
		s.results = s.results[1:]
	}

	return step.res, step.err
}

func setupWatch(t *testing.T) (*bus.Bus, *mission.Missions) {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	m := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return m.Apply(e) })

	return b, m
}

func publishMissionEvent(t *testing.T, b *bus.Bus, id, evType string, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := b.Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: evType, At: now, Project: testWatchProject,
		Subject: "mission/" + id, Rev: 1, Data: raw,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWatchMissions_ZeroIdlePollsAndTransientMissThreshold(t *testing.T) {
	t.Parallel()

	rt := &stubRuntime{}
	b, m := setupWatch(t)

	w := watchmissions.New(watchmissions.Options{
		Bus:           b,
		Missions:      m,
		Runtime:       rt,
		PollInterval:  10 * time.Millisecond,
		MissThreshold: 3,
	})
	defer w.Close()

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)

	// Idle period: 0 active missions MUST produce 0 Inspect calls.
	time.Sleep(45 * time.Millisecond)

	if got := rt.calls.Load(); got != 0 {
		t.Fatalf("idle Inspect calls = %d, want 0", got)
	}

	// Queue 2 transient errors then clean exit code 0 -> must survive misses and finish cleanly.
	zero := 0

	rt.mu.Lock()
	rt.results = []inspectStep{
		{err: errors.New("transient 1")},
		{err: errors.New("transient 2")},
		{res: runtime.InspectResult{State: runtime.InspectExited, ExitCode: &zero}},
	}
	rt.mu.Unlock()

	publishMissionEvent(t, b, "M1", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "M1", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M1", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "M1", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b1"},
	})

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if view, ok := m.Get("M1"); ok && view.Status == mission.MissionStatusFinished {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	got, _ := m.Get("M1")
	t.Fatalf("M1 did not reach finished: %+v", got)
}

func TestWatchMissions_ReconcileOrphansAfterReplay(t *testing.T) {
	t.Parallel()

	rt := &stubRuntime{
		results: []inspectStep{{res: runtime.InspectResult{State: runtime.InspectMissing, Reason: "block gone"}}},
	}
	b, m := setupWatch(t)

	// Simulate replayed active missions: M1 stuck in launching, M2 running whose Rex block vanished.
	publishMissionEvent(t, b, "M1", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "M1", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M1", mission.EventMissionLaunching, mission.MissionLaunchingData{MissionID: "M1", RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M2", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "M2", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M2", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "M2", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b2"},
	})

	w := watchmissions.New(watchmissions.Options{
		Bus:          b,
		Missions:     m,
		Runtime:      rt,
		PollInterval: 50 * time.Millisecond,
	})
	defer w.Close()

	w.ReconcileOnce(context.Background())

	// The first poll may be writing the end of M2 when reconcile comes to it.
	for _, id := range []string{"M1", "M2"} {
		waitUntil(func() bool { got, _ := m.Get(id); return got.Status == mission.MissionStatusFailed })

		if got, _ := m.Get(id); got.Status != mission.MissionStatusFailed {
			t.Errorf("orphan not failed after reconcile: %+v", got)
		}
	}
}

// A Rex that cannot say how a pane is after the restart is asked again.
func TestWatchMissions_UnknownAfterRestartIsWatched(t *testing.T) {
	t.Parallel()

	zero := 0
	rt := &stubRuntime{results: []inspectStep{
		{res: runtime.InspectResult{State: runtime.InspectUnknown}},
		{res: runtime.InspectResult{State: runtime.InspectExited, ExitCode: &zero}},
	}}
	b, m := setupWatch(t)

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 10 * time.Millisecond})
	defer w.Close()

	time.Sleep(50 * time.Millisecond) // the poller found nothing to do, as before the replay

	publishMissionEvent(t, b, "M1", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "M1", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M1", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "M1", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b1"},
	})

	w.ReconcileOnce(context.Background())

	if got, _ := m.Get("M1"); got.Status != mission.MissionStatusRunning {
		t.Fatalf("an unknown state ended the mission: %+v", got)
	}

	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got, _ := m.Get("M1"); got.Status == mission.MissionStatusFinished {
			return
		}
	}

	t.Fatal("nobody asked again")
}

func TestWatchMissions_ThreeConsecutiveMissesMarksFailed(t *testing.T) {
	t.Parallel()

	rt := &stubRuntime{
		results: []inspectStep{
			{err: errors.New("miss 1")},
			{err: errors.New("miss 2")},
			{err: errors.New("miss 3")},
			{res: runtime.InspectResult{State: runtime.InspectRunning}},
		},
	}
	b, m := setupWatch(t)

	w := watchmissions.New(watchmissions.Options{
		Bus:           b,
		Missions:      m,
		Runtime:       rt,
		PollInterval:  10 * time.Millisecond,
		MissThreshold: 3,
	})
	defer w.Close()

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)

	publishMissionEvent(t, b, "M3", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "M3", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, "M3", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "M3", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b3"},
	})

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if view, ok := m.Get("M3"); ok && view.Status == mission.MissionStatusFailed {
			if rt.calls.Load() != 3 || !strings.Contains(view.Reason, "miss 3") {
				t.Fatalf("unexpected 3-miss failure: calls=%d reason=%q", rt.calls.Load(), view.Reason)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	got, _ := m.Get("M3")
	t.Fatalf("M3 did not fail after 3 consecutive misses: %+v", got)
}

type parallelInspectRuntime struct {
	stubRuntime
	delay    time.Duration
	inFlight atomic.Int32
	peak     atomic.Int32
}

func (p *parallelInspectRuntime) Inspect(context.Context, runtime.LaunchHandle) (runtime.InspectResult, error) {
	cur := p.inFlight.Add(1)
	for {
		peak := p.peak.Load()
		if cur <= peak || p.peak.CompareAndSwap(peak, cur) {
			break
		}
	}

	defer p.inFlight.Add(-1)

	if p.delay > 0 {
		time.Sleep(p.delay)
	}

	p.calls.Add(1)

	zero := 0

	return runtime.InspectResult{State: runtime.InspectExited, ExitCode: &zero}, nil
}

func TestWatchMissions_BoundedWorkerPoolHandlesManyMissionsConcurrently(t *testing.T) {
	t.Parallel()

	const (
		missionCount = 48
		poolSize     = 8
	)

	rt := &parallelInspectRuntime{delay: 5 * time.Millisecond}
	b, m := setupWatch(t)

	for i := range missionCount {
		id := fmt.Sprintf("MP-%03d", i)
		publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{
			MissionID: id, Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex,
		})
		publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{
			MissionID: id, RuntimeKind: rex.RuntimeKindRex,
			Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b-" + id},
		})
	}

	w := watchmissions.New(watchmissions.Options{
		Bus:          b,
		Missions:     m,
		Runtime:      rt,
		PollInterval: time.Hour,
		Concurrency:  poolSize,
	})
	defer w.Close()

	w.ReconcileOnce(context.Background())

	if got := m.RunningCount(); got != 0 {
		t.Fatalf("RunningCount after reconcile = %d, want 0", got)
	}

	if calls := rt.calls.Load(); calls != missionCount {
		t.Fatalf("Inspect calls = %d, want %d", calls, missionCount)
	}

	if peak := rt.peak.Load(); peak < 2 || peak > poolSize {
		t.Fatalf("peak inspect concurrency = %d, want in [2, %d]", peak, poolSize)
	}
}

func TestWatchMissions_UpdatesLiveShellAndSubagentTelemetry(t *testing.T) {
	t.Parallel()

	rt := &stubRuntime{
		results: []inspectStep{
			{res: runtime.InspectResult{
				State:      runtime.InspectRunning,
				Foreground: "zsh",
				Shells: []api.MissionShellView{
					{ID: "pid:9001", Name: "zsh", Command: "/bin/zsh -c go test", PID: 9001, Source: "process"},
				},
				Subagents: []api.MissionSubagentView{
					{ID: "pid:9002", AgentType: "claude", Source: "process"},
				},
			}},
		},
	}

	b, m := setupWatch(t)

	var notified atomic.Int32

	w := watchmissions.New(watchmissions.Options{
		Bus:          b,
		Missions:     m,
		Runtime:      rt,
		PollInterval: 10 * time.Millisecond,
		OnTelemetryChanged: func(missionID, _ string, _ time.Time) {
			if missionID == "M-TEL" {
				notified.Add(1)
			}
		},
	})
	defer w.Close()

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)

	publishMissionEvent(t, b, "M-TEL", mission.EventMissionQueued, mission.MissionQueuedData{
		MissionID: "M-TEL", Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex,
	})
	publishMissionEvent(t, b, "M-TEL", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "M-TEL", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b1"},
	})

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		// The notice follows the view: a loaded machine shows the gap between them.
		if view, ok := m.Get("M-TEL"); ok && view.HasShells && view.HasSubagents && notified.Load() > 0 {
			if view.ShellCount != 1 || view.SubagentCount != 1 || view.Shells[0].PID != 9001 {
				t.Fatalf("unexpected telemetry view: %+v", view)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	got, _ := m.Get("M-TEL")
	t.Fatalf("M-TEL never populated shell/subagent telemetry: %+v", got)
}
