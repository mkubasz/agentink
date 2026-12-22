package watchmissions_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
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
		publishMissionEvent(t, b, id, domain.EventMissionQueued, domain.MissionQueuedData{
			MissionID: id, Project: testWatchProject, Profile: testWatchProfile, Host: "vps-1", RuntimeKind: domain.RuntimeKindHost,
		})
	}

	host("H1")
	publishMissionEvent(t, b, "H1", domain.EventMissionLaunching, domain.MissionLaunchingData{
		MissionID: "H1", RuntimeKind: domain.RuntimeKindHost, HostNote: domain.HostNoteUncertain,
	})
	host("H2")
	publishMissionEvent(t, b, "H2", domain.EventMissionRunning, domain.MissionRunningData{
		MissionID: "H2", RuntimeKind: domain.RuntimeKindHost, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b2"},
	})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 5 * time.Millisecond, MissThreshold: 2})
	defer w.Close()

	b.React("agents.watchmissions", w.Handle, domain.EventMissionRunning)
	w.ReconcileOnce(context.Background())
	publishMissionEvent(t, b, "H2", domain.EventMissionRunning, domain.MissionRunningData{
		MissionID: "H2", RuntimeKind: domain.RuntimeKindHost, Handle: map[string]string{testKeyRexSession: "s1", testKeyRexBlock: "b2"},
	})
	time.Sleep(100 * time.Millisecond)

	for id, want := range map[string]string{"H1": domain.MissionStatusLaunching, "H2": domain.MissionStatusRunning} {
		if v, _ := m.Get(id); v.Status != want {
			t.Errorf("%s: %+v", id, v)
		}
	}

	if n := rt.calls.Load(); n != 0 {
		t.Fatalf("Rex here was asked %d times about missions of another machine", n)
	}
}
