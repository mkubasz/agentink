package watchmissions_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentrex "github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
)

var errRexSilent = errors.New("rex: no answer")

// endedAs is what the watcher made of one mission after a restart or its polls.
func assertEndedAs(t *testing.T, m *mission.Missions, id, status string, unconfirmed bool) {
	t.Helper()

	view, _ := m.Get(id)
	if view.Status != status || view.EndUnconfirmed != unconfirmed {
		t.Errorf("%s: %s, end unconfirmed %v, want %s, %v", id, view.Status, view.EndUnconfirmed, status, unconfirmed)
	}
}

// Rex that stops answering says nothing about the agent; a closed pane does.
func TestEndUnconfirmed_WhatThePollSaw(t *testing.T) {
	t.Parallel()

	one := 1

	for name, tc := range map[string]struct {
		step        inspectStep
		status      string
		unconfirmed bool
	}{
		"three misses":      {inspectStep{err: errRexSilent}, mission.MissionStatusFailed, true},
		"the pane is gone":  {inspectStep{res: runtime.InspectResult{State: runtime.InspectMissing}}, mission.MissionStatusFailed, false},
		"the program ended": {inspectStep{res: runtime.InspectResult{State: runtime.InspectExited, ExitCode: &one}}, mission.MissionStatusFailed, false},
		"it ended well":     {inspectStep{res: runtime.InspectResult{State: runtime.InspectExited}}, mission.MissionStatusFinished, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b, m := setupWatch(t)
			w := watchmissions.New(watchmissions.Options{
				Bus: b, Missions: m, Runtime: &stubRuntime{results: []inspectStep{tc.step}},
				PollInterval: 5 * time.Millisecond, MissThreshold: 3,
			})
			t.Cleanup(w.Close)

			b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)
			publishMissionEvent(t, b, "m1", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "m1", Project: testWatchProject})
			publishMissionEvent(t, b, "m1", mission.EventMissionRunning, mission.MissionRunningData{
				MissionID: "m1", RuntimeKind: agentrex.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "b1"},
			})

			for deadline := time.Now().Add(time.Minute); m.RunningCount() > 0 && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}

			assertEndedAs(t, m, "m1", tc.status, tc.unconfirmed)
		})
	}
}

// After a restart nobody knows what became of a launch under way; a mission that only
// waited has no agent.
func TestEndUnconfirmed_AfterARestart(t *testing.T) {
	t.Parallel()

	b, m := setupWatch(t)
	rex := func(id string, handle map[string]string) {
		publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{MissionID: id, Project: testWatchProject})
		publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{
			MissionID: id, RuntimeKind: agentrex.RuntimeKindRex, Handle: handle,
		})
	}

	publishMissionEvent(t, b, "waited", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "waited", Project: testWatchProject})
	publishMissionEvent(t, b, "launched", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "launched", Project: testWatchProject})
	publishMissionEvent(t, b, "launched", mission.EventMissionLaunching, mission.MissionLaunchingData{MissionID: "launched"})
	rex("ran without a pane", nil)
	rex("ran", map[string]string{testKeyRexBlock: "b1"})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, PollInterval: time.Hour}) // Rex is off
	t.Cleanup(w.Close)
	w.ReconcileOnce(t.Context())

	for id, unconfirmed := range map[string]bool{"waited": false, "launched": true, "ran without a pane": true, "ran": true} {
		assertEndedAs(t, m, id, mission.MissionStatusFailed, unconfirmed)
	}
}

// Rex starts with the machine too: its silence at the start is one miss of three.
func TestReconcile_RexSilentAtTheStart(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		later       inspectStep
		status      string
		unconfirmed bool
	}{
		"it answers later": {inspectStep{res: runtime.InspectResult{State: runtime.InspectExited}}, mission.MissionStatusFinished, false},
		"it never answers": {inspectStep{err: errRexSilent}, mission.MissionStatusFailed, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b, m := setupWatch(t)
			rt := &stubRuntime{results: []inspectStep{{err: errRexSilent}, {err: errRexSilent}, tc.later}}
			w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 200 * time.Millisecond, MissThreshold: 3})
			t.Cleanup(w.Close)

			time.Sleep(20 * time.Millisecond) // the poller has nothing to do, as before the replay
			publishMissionEvent(t, b, "m1", mission.EventMissionQueued, mission.MissionQueuedData{MissionID: "m1", Project: testWatchProject})
			publishMissionEvent(t, b, "m1", mission.EventMissionRunning, mission.MissionRunningData{
				MissionID: "m1", RuntimeKind: agentrex.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "b1"},
			})
			w.ReconcileOnce(t.Context())
			assertEndedAs(t, m, "m1", mission.MissionStatusRunning, false)

			waitUntil(func() bool { return m.RunningCount() == 0 })
			assertEndedAs(t, m, "m1", tc.status, tc.unconfirmed)

			if n := rt.calls.Load(); n != 3 {
				t.Errorf("Rex was asked %d times, want 3", n)
			}
		})
	}
}

// A mission that waits goes on waiting when the queue has all that its launch needs.
func TestReconcile_WaitingMissions(t *testing.T) {
	t.Parallel()

	b, m := setupWatch(t)

	for id, data := range map[string]mission.MissionQueuedData{
		"whole":                {Restorable: true},
		"of an older hub":      {},
		"on another machine":   {Host: "mini"},
		"caught in its launch": {Restorable: true},
		"stopped as it waited": {Restorable: true},
	} {
		data.MissionID, data.Project = id, testWatchProject
		publishMissionEvent(t, b, id, mission.EventMissionQueued, data)
	}

	publishMissionEvent(t, b, "caught in its launch", mission.EventMissionLaunching, mission.MissionLaunchingData{MissionID: "caught in its launch"})
	publishMissionEvent(t, b, "stopped as it waited", mission.EventMissionStopped, mission.MissionStoppedData{MissionID: "stopped as it waited"})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: &stubRuntime{}, PollInterval: time.Hour})
	t.Cleanup(w.Close)
	w.ReconcileOnce(t.Context())

	assertEndedAs(t, m, "whole", mission.MissionStatusQueued, false)
	assertEndedAs(t, m, "of an older hub", mission.MissionStatusFailed, false)
	assertEndedAs(t, m, "on another machine", mission.MissionStatusQueued, false)
	assertEndedAs(t, m, "caught in its launch", mission.MissionStatusFailed, true)
	assertEndedAs(t, m, "stopped as it waited", mission.MissionStatusStopped, false)
}
