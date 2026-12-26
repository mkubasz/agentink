package mission_test

import (
	"errors"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestDecideLaunch_Table(t *testing.T) {
	t.Parallel()

	dup := api.MissionView{MissionID: "M-existing", Status: mission.MissionStatusRunning}
	slots := api.MissionWait{Reason: mission.WaitsForSlots}

	tests := []struct {
		name      string
		in        mission.LaunchDecisionInput
		wantErr   error
		wantDedup bool
	}{
		{
			name:    "launch disabled",
			in:      mission.LaunchDecisionInput{EnableLaunch: false, HasRuntime: true},
			wantErr: runtime.ErrLaunchDisabled,
		},
		{
			name:    "runtime unavailable",
			in:      mission.LaunchDecisionInput{EnableLaunch: true, HasRuntime: false},
			wantErr: runtime.ErrRuntimeUnavailable,
		},
		{
			name:      "idempotency duplicate bypasses cap",
			in:        mission.LaunchDecisionInput{EnableLaunch: true, HasRuntime: true, ActiveCount: 4, MaxActive: 4, HasDuplicate: true, Duplicate: dup},
			wantDedup: true,
		},
		{
			name:    "active mission cap enforced",
			in:      mission.LaunchDecisionInput{EnableLaunch: true, HasRuntime: true, ActiveCount: 4, MaxActive: 4},
			wantErr: runtime.ErrMaxActiveMissions,
		},
		{
			name: "fresh mission emits queued and launching",
			in: mission.LaunchDecisionInput{
				EnableLaunch: true, HasRuntime: true, ActiveCount: 1, MaxActive: 4,
				Order: mission.MissionQueuedData{MissionID: "M1", Project: testProject, Profile: testProfileAgy, RuntimeKind: rex.RuntimeKindRex},
			},
		},
		{
			name: "one that has to wait emits queued only",
			in: mission.LaunchDecisionInput{
				EnableLaunch: true, HasRuntime: true, WaitsFor: &slots, MaxActive: 4, QueueOnLimit: true, MaxQueueSize: 100,
				Order: mission.MissionQueuedData{MissionID: "M2", Project: testProject, Profile: testProfileAgy, RuntimeKind: rex.RuntimeKindRex},
			},
		},
		{
			name: "queue full rejects with ErrMaxActiveMissions",
			in: mission.LaunchDecisionInput{
				EnableLaunch: true, HasRuntime: true, WaitsFor: &slots, QueuedPending: 10, MaxActive: 4, QueueOnLimit: true, MaxQueueSize: 10,
			},
			wantErr: runtime.ErrMaxActiveMissions,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dec, err := mission.DecideLaunch(tt.in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("DecideLaunch err = %v, want %v", err, tt.wantErr)
			}

			if err != nil {
				return
			}

			if dec.Deduplicated != tt.wantDedup {
				t.Fatalf("Deduplicated = %v, want %v", dec.Deduplicated, tt.wantDedup)
			}

			if tt.in.WaitsFor != nil {
				if !dec.QueuedOnly || dec.Queued.MissionID != tt.in.Order.MissionID || dec.Launching.MissionID != "" {
					t.Fatalf("expected queued-only decision, got %+v", dec)
				}

				return
			}

			if !tt.wantDedup && (dec.Queued.MissionID != tt.in.Order.MissionID || dec.Launching.MissionID != tt.in.Order.MissionID) {
				t.Fatalf("unexpected queued/launching payloads: %+v", dec)
			}
		})
	}
}

const testKeyRexBlock = "rex_block"

func TestDecideLaunchOutcome(t *testing.T) {
	t.Parallel()

	handle := runtime.LaunchHandle{RuntimeKind: rex.RuntimeKindRex, Data: map[string]string{testKeyRexBlock: "b1"}}

	// Launch failure -> EmitFailed.
	outErr := mission.DecideLaunchOutcome("M1", api.MissionView{}, false, runtime.LaunchHandle{}, errors.New("rex down"))
	if !outErr.EmitFailed || outErr.EmitRunning || outErr.CloseOrphanHandle || outErr.Failed.Reason != "rex down" {
		t.Fatalf("failed outcome = %+v", outErr)
	}

	// Race with concurrent Stop -> CloseOrphanHandle (no MissionRunning).
	outRace := mission.DecideLaunchOutcome("M1", api.MissionView{Status: mission.MissionStatusStopped}, true, handle, nil)
	if !outRace.CloseOrphanHandle || outRace.EmitRunning || outRace.EmitFailed {
		t.Fatalf("race outcome = %+v", outRace)
	}

	// Normal success -> EmitRunning with cloned handle.
	outOK := mission.DecideLaunchOutcome("M1", api.MissionView{Status: mission.MissionStatusLaunching}, true, handle, nil)
	if !outOK.EmitRunning || outOK.Running.Handle[testKeyRexBlock] != "b1" {
		t.Fatalf("ok outcome = %+v", outOK)
	}
}

func TestDecideStop(t *testing.T) {
	t.Parallel()

	handle := map[string]string{testKeyRexBlock: "b1"}

	// Stop on terminal mission -> ErrMissionTerminal.
	if _, err := mission.DecideStop(api.MissionView{MissionID: "M1", Status: mission.MissionStatusStopped}, true, true, true, ""); !errors.Is(err, runtime.ErrMissionTerminal) {
		t.Fatalf("stop terminal err = %v, want ErrMissionTerminal", err)
	}

	// With launching off only a mission that waits here can be stopped.
	for _, tt := range []struct {
		m    api.MissionView
		want error
	}{
		{api.MissionView{MissionID: "M1", Status: mission.MissionStatusQueued}, nil},
		{api.MissionView{MissionID: "M1", Status: mission.MissionStatusQueued, Host: testHost}, runtime.ErrLaunchDisabled},
		{api.MissionView{MissionID: "M1", Status: mission.MissionStatusRunning, Handle: handle}, runtime.ErrLaunchDisabled},
	} {
		if dec, err := mission.DecideStop(tt.m, true, false, false, ""); !errors.Is(err, tt.want) || dec.CallRuntimeStop {
			t.Fatalf("stop of a %s one on %q with launching off = (%+v, %v), want %v", tt.m.Status, tt.m.Host, dec, err, tt.want)
		}
	}

	// Stop on launching mission without handle -> CallRuntimeStop == false, still emits MissionStopped.
	stLaunch, err := mission.DecideStop(api.MissionView{MissionID: "M1", Status: mission.MissionStatusLaunching}, true, true, true, "")
	if err != nil || stLaunch.CallRuntimeStop || stLaunch.Stopped.MissionID != "M1" {
		t.Fatalf("stop launching = (%+v, %v)", stLaunch, err)
	}

	// Stop on running mission with handle -> CallRuntimeStop == true.
	stRun, err := mission.DecideStop(api.MissionView{MissionID: "M1", Status: mission.MissionStatusRunning, Handle: handle}, true, true, true, "")
	if err != nil || !stRun.CallRuntimeStop {
		t.Fatalf("stop running = (%+v, %v)", stRun, err)
	}
}
