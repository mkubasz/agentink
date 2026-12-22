package watchmissions_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
)

var errRexSilent = errors.New("rex: no answer")

// endedAs is what the watcher made of one mission after a restart or its polls.
func assertEndedAs(t *testing.T, m *domain.Missions, id, status string, unconfirmed bool) {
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
		"three misses":      {inspectStep{err: errRexSilent}, domain.MissionStatusFailed, true},
		"the pane is gone":  {inspectStep{res: domain.InspectResult{State: domain.InspectMissing}}, domain.MissionStatusFailed, false},
		"the program ended": {inspectStep{res: domain.InspectResult{State: domain.InspectExited, ExitCode: &one}}, domain.MissionStatusFailed, false},
		"it ended well":     {inspectStep{res: domain.InspectResult{State: domain.InspectExited}}, domain.MissionStatusFinished, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b, m := setupWatch(t)
			w := watchmissions.New(watchmissions.Options{
				Bus: b, Missions: m, Runtime: &stubRuntime{results: []inspectStep{tc.step}},
				PollInterval: 5 * time.Millisecond, MissThreshold: 3,
			})
			t.Cleanup(w.Close)

			b.React("agents.watchmissions", w.Handle, domain.EventMissionRunning)
			publishMissionEvent(t, b, "m1", domain.EventMissionQueued, domain.MissionQueuedData{MissionID: "m1", Project: testWatchProject})
			publishMissionEvent(t, b, "m1", domain.EventMissionRunning, domain.MissionRunningData{
				MissionID: "m1", RuntimeKind: domain.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "b1"},
			})

			for deadline := time.Now().Add(5 * time.Second); m.RunningCount() > 0 && time.Now().Before(deadline); {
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
		publishMissionEvent(t, b, id, domain.EventMissionQueued, domain.MissionQueuedData{MissionID: id, Project: testWatchProject})
		publishMissionEvent(t, b, id, domain.EventMissionRunning, domain.MissionRunningData{
			MissionID: id, RuntimeKind: domain.RuntimeKindRex, Handle: handle,
		})
	}

	publishMissionEvent(t, b, "waited", domain.EventMissionQueued, domain.MissionQueuedData{MissionID: "waited", Project: testWatchProject})
	publishMissionEvent(t, b, "launched", domain.EventMissionQueued, domain.MissionQueuedData{MissionID: "launched", Project: testWatchProject})
	publishMissionEvent(t, b, "launched", domain.EventMissionLaunching, domain.MissionLaunchingData{MissionID: "launched"})
	rex("ran without a pane", nil)
	rex("ran", map[string]string{testKeyRexBlock: "b1"})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, PollInterval: time.Hour}) // Rex is off
	t.Cleanup(w.Close)
	w.ReconcileOnce(t.Context())

	for id, unconfirmed := range map[string]bool{"waited": false, "launched": true, "ran without a pane": true, "ran": true} {
		assertEndedAs(t, m, id, domain.MissionStatusFailed, unconfirmed)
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
		"it answers later": {inspectStep{res: domain.InspectResult{State: domain.InspectExited}}, domain.MissionStatusFinished, false},
		"it never answers": {inspectStep{err: errRexSilent}, domain.MissionStatusFailed, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b, m := setupWatch(t)
			rt := &stubRuntime{results: []inspectStep{{err: errRexSilent}, {err: errRexSilent}, tc.later}}
			w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 200 * time.Millisecond, MissThreshold: 3})
			t.Cleanup(w.Close)

			time.Sleep(20 * time.Millisecond) // the poller has nothing to do, as before the replay
			publishMissionEvent(t, b, "m1", domain.EventMissionQueued, domain.MissionQueuedData{MissionID: "m1", Project: testWatchProject})
			publishMissionEvent(t, b, "m1", domain.EventMissionRunning, domain.MissionRunningData{
				MissionID: "m1", RuntimeKind: domain.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "b1"},
			})
			w.ReconcileOnce(t.Context())
			assertEndedAs(t, m, "m1", domain.MissionStatusRunning, false)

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

	for id, data := range map[string]domain.MissionQueuedData{
		"whole":                {Restorable: true},
		"of an older hub":      {},
		"on another machine":   {Host: "mini"},
		"caught in its launch": {Restorable: true},
		"stopped as it waited": {Restorable: true},
	} {
		data.MissionID, data.Project = id, testWatchProject
		publishMissionEvent(t, b, id, domain.EventMissionQueued, data)
	}

	publishMissionEvent(t, b, "caught in its launch", domain.EventMissionLaunching, domain.MissionLaunchingData{MissionID: "caught in its launch"})
	publishMissionEvent(t, b, "stopped as it waited", domain.EventMissionStopped, domain.MissionStoppedData{MissionID: "stopped as it waited"})

	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: &stubRuntime{}, PollInterval: time.Hour})
	t.Cleanup(w.Close)
	w.ReconcileOnce(t.Context())

	assertEndedAs(t, m, "whole", domain.MissionStatusQueued, false)
	assertEndedAs(t, m, "of an older hub", domain.MissionStatusFailed, false)
	assertEndedAs(t, m, "on another machine", domain.MissionStatusQueued, false)
	assertEndedAs(t, m, "caught in its launch", domain.MissionStatusFailed, true)
	assertEndedAs(t, m, "stopped as it waited", domain.MissionStatusStopped, false)
}
