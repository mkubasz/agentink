package domain_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const testLateBlock = "block:late"

var errRefused = errors.New("refused")

func TestEndUnconfirmed_LaunchOutcome(t *testing.T) {
	t.Parallel()

	const id = "m1"

	cut := &domain.LaunchCutError{Err: context.DeadlineExceeded}
	handle := domain.LaunchHandle{RuntimeKind: domain.RuntimeKindRex, Data: map[string]string{testKeyRexBlock: testLateBlock}}

	tests := []struct {
		name   string
		status string
		handle domain.LaunchHandle
		err    error
		want   domain.LaunchOutcomeDecision
	}{
		{
			name: "it failed before Rex was asked", status: domain.MissionStatusLaunching, err: errRefused,
			want: domain.LaunchOutcomeDecision{
				EmitFailed: true, ConfirmEnd: true, Failed: domain.MissionFailedData{MissionID: id, Reason: errRefused.Error()},
			},
		},
		{
			name: "its answer was lost", status: domain.MissionStatusLaunching, err: cut,
			want: domain.LaunchOutcomeDecision{EmitFailed: true, Failed: domain.MissionFailedData{
				MissionID: id, Reason: context.DeadlineExceeded.Error(), EndUnconfirmed: true,
			}},
		},
		{
			name: "stopped meanwhile, and nothing was started", status: domain.MissionStatusStopped, err: errRefused,
			want: domain.LaunchOutcomeDecision{ConfirmEnd: true},
		},
		{name: "stopped meanwhile, and nobody knows", status: domain.MissionStatusStopped, err: cut},
		{
			name: "stopped meanwhile, and its pane is there", status: domain.MissionStatusStopped, handle: handle,
			want: domain.LaunchOutcomeDecision{CloseOrphanHandle: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := domain.DecideLaunchOutcome(id, api.MissionView{MissionID: id, Status: tt.status}, true, tt.handle, tt.err)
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
		{"it waited", domain.MissionStatusQueued, nil, false},
		{"Rex opens its pane", domain.MissionStatusLaunching, nil, true},
		{"its pane is closed", domain.MissionStatusRunning, nil, false},
		{"Rex did not close it", domain.MissionStatusRunning, errRefused, true},
	}

	for _, tt := range tests {
		if got := domain.StopLeavesUnsure(api.MissionView{Status: tt.now}, tt.err); got != tt.want {
			t.Errorf("%s: unsure = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestEndUnconfirmed_OnlyRexsWordForTheEndCounts(t *testing.T) {
	t.Parallel()

	for state, want := range map[domain.InspectState]bool{
		domain.InspectMissing: true, domain.InspectExited: true,
		domain.InspectRunning: false, domain.InspectUnknown: false, "": false,
	} {
		if got := domain.InspectSaysOver(domain.InspectResult{State: state}); got != want {
			t.Errorf("%q says over = %v, want %v", state, got, want)
		}
	}
}

// launched is a mission that the hub started in a folder, with the events that ended it.
func launched(t *testing.T, id string, handle map[string]string) *domain.Missions {
	t.Helper()

	m := domain.NewMissions()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, domain.EventMissionQueued, id, now, domain.MissionQueuedData{MissionID: id, Project: "p", Cwd: "/here"})
	mustApplyMission(t, m, domain.EventMissionLaunching, id, now, domain.MissionLaunchingData{MissionID: id})

	if handle != nil {
		mustApplyMission(t, m, domain.EventMissionRunning, id, now, domain.MissionRunningData{MissionID: id, RuntimeKind: domain.RuntimeKindRex, Handle: handle})
	}

	return m
}

func assertUnsure(t *testing.T, when string, m *domain.Missions, id string, want bool) {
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
		{domain.EventMissionFailed, domain.MissionFailedData{MissionID: id, EndUnconfirmed: true}, domain.MissionFailedData{MissionID: id}},
		{domain.EventMissionStopped, domain.MissionStoppedData{MissionID: id, EndUnconfirmed: true}, domain.MissionStoppedData{MissionID: id}},
	}

	for _, end := range ends {
		m := launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.plain)
		assertUnsure(t, end.event+" as in an old log", m, id, false)

		m = launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.unsure)
		assertUnsure(t, end.event, m, id, true)

		mustApplyMission(t, m, domain.EventMissionEndConfirmed, id, at, domain.MissionEndConfirmedData{MissionID: id, By: domain.EndConfirmedByRex})
		assertUnsure(t, end.event+" confirmed", m, id, false)

		m = launched(t, id, handle)
		mustApplyMission(t, m, end.event, id, at, end.unsure)
		mustApplyMission(t, m, domain.EventMissionReopened, id, at, domain.MissionReopenedData{MissionID: id})
		assertUnsure(t, "its agent is back", m, id, false)
	}
}

// A person's own session holds no folder, so neither does its unsure end; the
// mission still says that its agent may run.
func TestEndUnconfirmed_OfAPersonsSessionHoldsNothing(t *testing.T) {
	t.Parallel()

	const id = "m1"

	m := domain.NewMissions()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, domain.EventMissionQueued, id, now, domain.MissionQueuedData{MissionID: id, Project: "p", Cwd: "/here"})
	mustApplyMission(t, m, domain.EventMissionRunning, id, now, domain.MissionRunningData{MissionID: id, Handle: map[string]string{testKeyRexBlock: testLateBlock}})
	mustApplyMission(t, m, domain.EventMissionFailed, id, now, domain.MissionFailedData{MissionID: id, EndUnconfirmed: true})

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
	late := domain.MissionRunningData{MissionID: id, RuntimeKind: domain.RuntimeKindRex, Handle: map[string]string{testKeyRexBlock: "block:late"}}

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
		mustApplyMission(t, m, domain.EventMissionStopped, id, at, domain.MissionStoppedData{MissionID: id, EndUnconfirmed: tt.unsure})
		mustApplyMission(t, m, domain.EventMissionRunning, id, at, late)

		if view, _ := m.Get(id); view.Status != domain.MissionStatusStopped || view.Handle[testKeyRexBlock] != tt.want {
			t.Errorf("%s: %s with pane %q, want stopped with %q", tt.name, view.Status, view.Handle[testKeyRexBlock], tt.want)
		}
	}
}

func TestEndUnconfirmed_IsNotReopened(t *testing.T) {
	t.Parallel()

	m := api.MissionView{MissionID: "m1", Status: domain.MissionStatusFailed, EndUnconfirmed: true}
	if err := domain.DecideReopen(m, true, true, true); !errors.Is(err, domain.ErrEndUnconfirmed) {
		t.Errorf("reopen = %v, want %v", err, domain.ErrEndUnconfirmed)
	}

	m.EndUnconfirmed = false
	if err := domain.DecideReopen(m, true, true, true); err != nil {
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
			rt := domain.NewRexRuntime(domain.RexRuntimeOptions{Runner: func(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
				if extractRexMethod(args) == tt.method {
					return []byte(tt.out), tt.err
				}

				return stub.run(ctx, stdin, args...)
			}})

			_, err := rt.Launch(t.Context(), domain.LaunchRequest{MissionID: "m1", Project: "demo", Cwd: t.TempDir(), Command: []string{domain.AgentClaude}})

			var cut *domain.LaunchCutError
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

	works := (&domain.FolderHeldError{Holder: domain.Holder{MissionID: "m1"}}).Error()
	mayWork := (&domain.FolderHeldError{Holder: domain.Holder{MissionID: "m1", Unsure: true}}).Error()

	if works == mayWork || !strings.Contains(mayWork, "m1") || !strings.Contains(mayWork, "may still") {
		t.Errorf("%q and %q: want the second to say that nobody knows", works, mayWork)
	}
}
