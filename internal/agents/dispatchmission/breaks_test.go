package dispatchmission_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// TestHostMission_LaunchCutAfterSend: the launch went, and the link broke before the
// machine said how it ended. The mission is not failed: it waits, and then is
// uncertain, and no second agent starts for its spec. The machine's report decides.
func TestHostMission_LaunchCutAfterSend(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	v, created, err := h.Launch(t.Context(), "", hostLaunchReq("INK-1"))
	if err != nil || !created || v.Status != mission.MissionStatusLaunching {
		t.Fatalf("launch = %+v, %v, %v", v, created, err)
	}

	hosts.setReach(api.HostReconnecting)

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusLaunching || v.HostNote != "waiting for vps-1" {
		t.Fatalf("while away: %s %q", v.Status, v.HostNote)
	}

	hosts.setReach(api.HostConnected)

	if err := h.SettleHostLaunch(t.Context(), v.MissionID, runtime.HostOutcome{State: runtime.HostUncertain}); err != nil {
		t.Fatal(err)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusLaunching || v.HostNote != runtime.HostNoteUncertain {
		t.Fatalf("uncertain: %s %q", v.Status, v.HostNote)
	}

	if _, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-1")); !errors.Is(err, runtime.ErrHostSpecBusy) {
		t.Fatalf("a second agent for the spec: %v", err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: mission.MissionStatusRunning})

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusRunning || v.HostNote != "" {
		t.Fatalf("after the report: %s %q", v.Status, v.HostNote)
	}

	if n := len(hosts.commands()); n != 1 {
		t.Fatalf("%d commands, want the one launch", n)
	}
}

// TestHostMission_OfflineStopWaitsForConfirmation: a Stop while the machine is away
// is stored and waits. The mission is not stopped until the machine says so.
func TestHostMission_OfflineStopWaitsForConfirmation(t *testing.T) {
	t.Parallel()

	h, _, hosts, _ := setupHost(t)

	v, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, v.MissionID, api.HostMissionItem{Status: mission.MissionStatusRunning})
	hosts.setReach(api.HostReconnecting)

	if v, err = h.Stop(t.Context(), v.MissionID); err != nil || v.Status != mission.MissionStatusRunning || v.HostNote != noteStopping {
		t.Fatalf("Stop while away: %s %q, %v", v.Status, v.HostNote, err)
	}

	if cmds := hosts.commands(); len(cmds) != 2 || !cmds[1].Stop {
		t.Fatalf("commands %+v", cmds)
	}

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusRunning {
		t.Fatalf("stopped before the machine said so: %+v", v)
	}

	hosts.setReach(api.HostConnected)
	report(t, h, v.MissionID, api.HostMissionItem{Status: mission.MissionStatusStopped})

	if v = get(t, h, v.MissionID); v.Status != mission.MissionStatusStopped {
		t.Fatalf("after the machine said so: %+v", v)
	}
}

// TestHostMission_LateStopRefusalIsShown: the machine refused a Stop after nobody
// waited for the answer any more. Its reason stays beside the mission, which goes on.
func TestHostMission_LateStopRefusalIsShown(t *testing.T) {
	t.Parallel()

	const why = "rex has a live pane with the agent's label: pane block:b7"

	h, _, hosts, _ := setupHost(t)

	running, _, err := h.Launch(t.Context(), "", hostLaunchReq(""))
	if err != nil {
		t.Fatal(err)
	}

	report(t, h, running.MissionID, api.HostMissionItem{Status: mission.MissionStatusRunning})

	unsure, _, err := h.Launch(t.Context(), "", hostLaunchReq("INK-2"))
	if err != nil {
		t.Fatal(err)
	}

	if err := h.SettleHostLaunch(t.Context(), unsure.MissionID, runtime.HostOutcome{State: runtime.HostUncertain}); err != nil {
		t.Fatal(err)
	}

	hosts.setReach(api.HostReconnecting)

	for _, m := range []api.MissionView{running, unsure} {
		ctx, cancel := context.WithCancel(t.Context())
		hosts.onSend = func(runtime.HostCommand) { cancel() } // nobody waits for the answer

		_, err := h.Stop(ctx, m.MissionID)

		cancel()

		if err != nil {
			t.Fatal(err)
		}

		if err := h.SettleHostStop(t.Context(), m.MissionID, runtime.HostOutcome{State: runtime.HostRefused, Reason: why}); err != nil {
			t.Fatal(err)
		}
	}

	for m, status := range map[string]string{running.MissionID: mission.MissionStatusRunning, unsure.MissionID: mission.MissionStatusLaunching} {
		if v := get(t, h, m); v.Status != status || v.Reason != why {
			t.Fatalf("after the late refusal: %s %q", v.Status, v.Reason)
		}
	}

	// The agent then ends by itself: the refusal is old news.
	code := 0
	report(t, h, running.MissionID, api.HostMissionItem{Status: mission.MissionStatusFinished, ExitCode: &code})

	if v := get(t, h, running.MissionID); v.Status != mission.MissionStatusFinished || v.Reason != "" {
		t.Fatalf("after it ended: %s %q", v.Status, v.Reason)
	}
}
