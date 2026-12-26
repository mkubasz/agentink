package rex_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const testLateBlock = "block:late"

var errRefused = errors.New("refused")

func TestEndUnconfirmed_LaunchOutcome(t *testing.T) {
	t.Parallel()

	const id = "m1"

	cut := &runtime.LaunchCutError{Err: context.DeadlineExceeded}
	handle := runtime.LaunchHandle{RuntimeKind: rex.RuntimeKindRex, Data: map[string]string{testKeyRexBlock: testLateBlock}}

	tests := []struct {
		name   string
		status string
		handle runtime.LaunchHandle
		err    error
		want   mission.LaunchOutcomeDecision
	}{
		{
			name: "it failed before Rex was asked", status: mission.MissionStatusLaunching, err: errRefused,
			want: mission.LaunchOutcomeDecision{
				EmitFailed: true, ConfirmEnd: true, Failed: mission.MissionFailedData{MissionID: id, Reason: errRefused.Error()},
			},
		},
		{
			name: "its answer was lost", status: mission.MissionStatusLaunching, err: cut,
			want: mission.LaunchOutcomeDecision{EmitFailed: true, Failed: mission.MissionFailedData{
				MissionID: id, Reason: context.DeadlineExceeded.Error(), EndUnconfirmed: true,
			}},
		},
		{
			name: "stopped meanwhile, and nothing was started", status: mission.MissionStatusStopped, err: errRefused,
			want: mission.LaunchOutcomeDecision{ConfirmEnd: true},
		},
		{name: "stopped meanwhile, and nobody knows", status: mission.MissionStatusStopped, err: cut},
		{
			name: "stopped meanwhile, and its pane is there", status: mission.MissionStatusStopped, handle: handle,
			want: mission.LaunchOutcomeDecision{CloseOrphanHandle: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mission.DecideLaunchOutcome(id, api.MissionView{MissionID: id, Status: tt.status}, true, tt.handle, tt.err)
			if got.EmitFailed != tt.want.EmitFailed || got.Failed != tt.want.Failed || got.EmitRunning ||
				got.ConfirmEnd != tt.want.ConfirmEnd || got.CloseOrphanHandle != tt.want.CloseOrphanHandle {
				t.Errorf("outcome = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestEndUnconfirmed_WhatAStopLeaves(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		now  string // the mission's state when it is stopped
		err  error  // Rex's answer
		want bool
	}{
		{"it waited", mission.MissionStatusQueued, nil, false},
		{"Rex opens its pane", mission.MissionStatusLaunching, nil, true},
		{"its pane is closed", mission.MissionStatusRunning, nil, false},
		{"Rex did not close it", mission.MissionStatusRunning, errRefused, true},
	}

	for _, tt := range tests {
		if got := mission.StopLeavesUnsure(api.MissionView{Status: tt.now}, tt.err); got != tt.want {
			t.Errorf("%s: unsure = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestEndUnconfirmed_OnlyRexsWordForTheEndCounts(t *testing.T) {
	t.Parallel()

	for state, want := range map[runtime.InspectState]bool{
		runtime.InspectMissing: true, runtime.InspectExited: true,
		runtime.InspectRunning: false, runtime.InspectUnknown: false, "": false,
	} {
		if got := runtime.InspectSaysOver(runtime.InspectResult{State: state}); got != want {
			t.Errorf("%q says over = %v, want %v", state, got, want)
		}
	}
}

// launched is a mission that the hub started in a folder, with the events that ended it.
func launched(t *testing.T, id string, handle map[string]string) *mission.Missions {
	t.Helper()

	m := mission.NewMissions()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, mission.EventMissionQueued, id, now, mission.MissionQueuedData{MissionID: id, Project: "p", Cwd: "/here"})
	mustApplyMission(t, m, mission.EventMissionLaunching, id, now, mission.MissionLaunchingData{MissionID: id})

	if handle != nil {
		mustApplyMission(t, m, mission.EventMissionRunning, id, now, mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: handle})
	}

	return m
}

func assertUnsure(t *testing.T, when string, m *mission.Missions, id string, want bool) {
	t.Helper()

	view, _ := m.Get(id)
	unsure := m.UnsureInFolders()

	if view.EndUnconfirmed != want || (len(unsure) == 1) != want {
		t.Errorf("%s: end unconfirmed = %v and %d hold a folder, want %v", when, view.EndUnconfirmed, len(unsure), want)
	}
}

func TestEndUnconfirmed_UntilSomebodyConfirms(t *testing.T) {
	t.Parallel()

	const id = "m1"

	at := time.Date(2026, 12, 22, 12, 1, 0, 0, time.UTC)
	handle := map[string]string{testKeyRexBlock: testLateBlock}

	ends := []struct {
		event         string
		unsure, plain any
	}{
		{mission.EventMissionFailed, mission.MissionFailedData{MissionID: id, EndUnconfirmed: true}, mission.MissionFailedData{MissionID: id}},
		{mission.EventMissionStopped, mission.MissionStoppedData{MissionID: id, EndUnconfirmed: true}, mission.MissionStoppedData{MissionID: id}},
	}

	for _, end := range ends {
		m := launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.plain)
		assertUnsure(t, end.event+" as in an old log", m, id, false)

		m = launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.unsure)
		assertUnsure(t, end.event, m, id, true)

		mustApplyMission(t, m, mission.EventMissionEndConfirmed, id, at, mission.MissionEndConfirmedData{MissionID: id, By: mission.EndConfirmedByRex})
		assertUnsure(t, end.event+" confirmed", m, id, false)

		m = launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.unsure)
		mustApplyMission(t, m, mission.EventMissionReopened, id, at, mission.MissionReopenedData{MissionID: id})
		assertUnsure(t, "its agent is back", m, id, false)
	}
}

// A person's own session holds no folder, so neither does its unsure end; the
// mission still says that its agent may run.
func TestEndUnconfirmed_OfAPersonsSessionHoldsNothing(t *testing.T) {
	t.Parallel()

	const id = "m1"

	m := mission.NewMissions()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, mission.EventMissionQueued, id, now, mission.MissionQueuedData{MissionID: id, Project: "p", Cwd: "/here"})
	mustApplyMission(t, m, mission.EventMissionRunning, id, now, mission.MissionRunningData{MissionID: id, Handle: map[string]string{testKeyRexBlock: testLateBlock}})
	mustApplyMission(t, m, mission.EventMissionFailed, id, now, mission.MissionFailedData{MissionID: id, EndUnconfirmed: true})

	if view, _ := m.Get(id); !view.EndUnconfirmed || len(m.UnsureInFolders()) != 0 {
		t.Errorf("end unconfirmed = %v, %d hold a folder; want true and none", view.EndUnconfirmed, len(m.UnsureInFolders()))
	}
}

// The pane of a mission that was stopped while Rex opened it is known late. Only
// then can the hub ask about it.
func TestEndUnconfirmed_TakesTheHandleOfALatePane(t *testing.T) {
	t.Parallel()

	const id = "m1"

	at := time.Date(2026, 12, 22, 12, 1, 0, 0, time.UTC)
	late := mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "block:late"}}

	tests := []struct {
		name   string
		unsure bool
		before map[string]string
		want   string
	}{
		{"unsure", true, nil, "block:late"},
		{"confirmed", false, nil, ""},
		{"known already", true, map[string]string{testKeyRexBlock: testLateBlock}, testLateBlock},
	}

	for _, tt := range tests {
		m := launched(t, id, tt.before)
		mustApplyMission(t, m, mission.EventMissionStopped, id, at, mission.MissionStoppedData{MissionID: id, EndUnconfirmed: tt.unsure})
		mustApplyMission(t, m, mission.EventMissionRunning, id, at, late)

		if view, _ := m.Get(id); view.Status != mission.MissionStatusStopped || view.Handle[testKeyRexBlock] != tt.want {
			t.Errorf("%s: %s with pane %q, want stopped with %q", tt.name, view.Status, view.Handle[testKeyRexBlock], tt.want)
		}
	}
}

func TestEndUnconfirmed_IsNotReopened(t *testing.T) {
	t.Parallel()

	m := api.MissionView{MissionID: "m1", Status: mission.MissionStatusFailed, EndUnconfirmed: true}
	if err := mission.DecideReopen(m, true, true, true); !errors.Is(err, runtime.ErrEndUnconfirmed) {
		t.Errorf("reopen = %v, want %v", err, runtime.ErrEndUnconfirmed)
	}

	m.EndUnconfirmed = false
	if err := mission.DecideReopen(m, true, true, true); err != nil {
		t.Errorf("reopen after it was confirmed: %v", err)
	}
}

// A launch that Rex refused, or that never reached it, started nothing. Of any other
// failure after the request nobody knows.
func TestEndUnconfirmed_WhenRexWasAskedForThePane(t *testing.T) {
	t.Parallel()

	const create, window, list = "session.create", "session.new_window", "session.list"

	tests := []struct {
		name   string
		method string // the call that fails, or answers with out
		out    string
		err    error
		cut    bool
	}{
		{"the list before it", list, "", context.DeadlineExceeded, false},
		{"cut", create, "", context.DeadlineExceeded, true},
		{"cancelled", window, "", context.Canceled, true},
		{"the connection was lost", window, "", errors.New("rex: exit status 1 (Error: connection reset)"), true},
		{"Rex broke down", create, "", errors.New("rex: exit status 1 (Error: failed (status=500 code=internal))"), true},
		{"Rex refused", create, "", errors.New("rex: exit status 3 (Error: bad layout (status=400 code=invalid_argument))"), false},
		{"Rex gave up waiting", create, "", errors.New("rex: exit status 3 (Error: timed out (status=408 code=deadline_exceeded))"), true},
		{"Rex saw the caller leave", window, "", errors.New("rex: exit status 3 (Error: canceled (status=499 code=canceled))"), true},
		{"Rex has no such session", window, "", errors.New("rex: exit status 3 (Error: session s1 not found (status=404 code=not_found))"), false},
		{"half an answer", create, `{"session_id":`, nil, true},
		{"an answer without the pane", create, `{"session_id":"session:s1","initial_windows":[]}`, nil, true},
		{"half an answer in an old session", window, `{"window_id":`, nil, true},
		{"an answer without the pane in an old session", window, `{"window_id":"window:w2"}`, nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stub := &stubRexState{t: t, sessionCreated: tt.method == window}
			rt := rex.NewRexRuntime(rex.RexRuntimeOptions{Runner: func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
				if extractRexMethod(args) == tt.method {
					return []byte(tt.out), tt.err
				}

				return stub.run(ctx, stdin, args...)
			}})

			_, err := rt.Launch(t.Context(), runtime.LaunchRequest{MissionID: "m1", Project: "demo", Cwd: t.TempDir(), Command: []string{activity.AgentClaude}})

			var cut *runtime.LaunchCutError
			if err == nil || errors.As(err, &cut) != tt.cut {
				t.Errorf("launch = %v, may have started = %v, want %v", err, cut != nil, tt.cut)
			}

			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Errorf("launch = %v, want it to keep %v", err, tt.err)
			}
		})
	}
}

func TestEndUnconfirmed_HeldFolderSaysSo(t *testing.T) {
	t.Parallel()

	works := (&mission.FolderHeldError{Holder: mission.Holder{MissionID: "m1"}}).Error()
	mayWork := (&mission.FolderHeldError{Holder: mission.Holder{MissionID: "m1", Unsure: true}}).Error()

	if works == mayWork || !strings.Contains(mayWork, "m1") || !strings.Contains(mayWork, "may still") {
		t.Errorf("%q and %q: want the second to say that nobody knows", works, mayWork)
	}
}
