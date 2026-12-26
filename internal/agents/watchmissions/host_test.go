package watchmissions_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
)

// TestWatchMissions_LeavesHostMissionsRunningWhenOffline: a mission on another
// machine is that machine's to report. A restart of the hub, or a Rex here that
// does not answer, ends none of them, whatever their state, uncertain included.
func TestWatchMissions_LeavesHostMissionsRunningWhenOffline(t *testing.T) {
	t.Parallel()

	rt := &stubRuntime{results: []inspectStep{{err: errors.New("no Rex here")}}}
	b, m := setupWatch(t)

	host := func(id string) {
		publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{
			MissionID: id, Project: testWatchProject, Profile: testWatchProfile, Host: "vps-1", RuntimeKind: runtime.RuntimeKindHost,
		})
	}

	host("H1")
	publishMissionEvent(t, b, "H1", mission.EventMissionLaunching, mission.MissionLaunchingData{
		MissionID: "H1", RuntimeKind: runtime.RuntimeKindHost, HostNote: runtime.HostNoteUncertain,
	})
	host("H2")
	publishMissionEvent(t, b, "H2", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "H2", RuntimeKind: runtime.RuntimeKindHost, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b2"},
	})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 5 * time.Millisecond, MissThreshold: 2})
	defer w.Close()

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)
	w.ReconcileOnce(context.Background())
	publishMissionEvent(t, b, "H2", mission.EventMissionRunning, mission.MissionRunningData{
		MissionID: "H2", RuntimeKind: runtime.RuntimeKindHost, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b2"},
	})
	time.Sleep(100 * time.Millisecond)

	for id, want := range map[string]string{"H1": mission.MissionStatusLaunching, "H2": mission.MissionStatusRunning} {
		if v, _ := m.Get(id); v.Status != want {
			t.Errorf("%s: %+v", id, v)
		}
	}

	if n := rt.calls.Load(); n != 0 {
		t.Fatalf("Rex here was asked %d times about missions of another machine", n)
	}
}
