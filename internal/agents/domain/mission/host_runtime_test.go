package mission_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const testHost = "vps-1"

// hostMissions folds events of missions on a machine as the hub's log holds them.
type hostMissions struct {
	t *testing.T
	m *mission.Missions
	n int
}

const noteCloning = "cloning"

func (h *hostMissions) apply(id, typ string, data any) {
	h.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		h.t.Fatal(err)
	}

	h.n++
	if err := h.m.Apply(eventlog.Envelope{Type: typ, Subject: "mission/" + id, Project: testProject, Data: raw, At: time.Unix(int64(h.n), 0)}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *hostMissions) queue(id, host string) api.MissionView {
	h.apply(id, mission.EventMissionQueued, mission.MissionQueuedData{MissionID: id, Project: testProject, SpecID: "INK-" + id, Host: host, Origin: runtime.OriginPanel})

	v, _ := h.m.Get(id)

	return v
}

func (h *hostMissions) report(id string, r api.HostMissionItem) api.MissionView {
	h.t.Helper()

	cur, _ := h.m.Get(id)
	if dec := mission.DecideHostReport(cur, r); dec.Type != "" {
		h.apply(id, dec.Type, dec.Data)
	}

	cur, _ = h.m.Get(id)

	return cur
}

func TestMissions_HostMissionsTakeNoPlaceHere(t *testing.T) {
	t.Parallel()

	h := &hostMissions{t: t, m: mission.NewMissions()}
	h.queue("1", testHost)
	h.queue("2", "")

	for _, id := range []string{"1", "2"} {
		h.apply(id, mission.EventMissionRunning, mission.MissionRunningData{MissionID: id})
	}

	if a, f, r := h.m.ActiveCount(), h.m.InFlightCount(), h.m.RunningCount(); a != 1 || f != 1 || r != 1 {
		t.Fatalf("counts here: active %d, in flight %d, running %d, want 1 each", a, f, r)
	}

	if run := h.m.Running(); len(run) != 1 || run[0].MissionID != "2" {
		t.Fatalf("missions to inspect here = %+v", run)
	}

	if len(h.m.Active()) != 2 || len(h.m.OnHost(testHost)) != 1 || len(h.m.OnHost("vps-2")) != 0 {
		t.Fatal("a mission on a machine is active, and belongs to its machine only")
	}

	h.report("1", api.HostMissionItem{Status: mission.MissionStatusFinished})

	if len(h.m.OnHost("")) != 0 {
		t.Fatal("a finished mission is not live on its machine")
	}
}

func TestDecideHostReport_MovesTheMission(t *testing.T) {
	t.Parallel()

	h := &hostMissions{t: t, m: mission.NewMissions()}
	h.queue("1", testHost)

	if v := h.report("1", api.HostMissionItem{Status: "launching", Note: noteCloning}); v.Status != mission.MissionStatusLaunching || v.HostNote != noteCloning {
		t.Fatalf("after cloning: %s %q", v.Status, v.HostNote)
	}

	v := h.report("1", api.HostMissionItem{Status: "running", RemoteDir: "/home/agentink-cli/a", Skipped: []string{"doc x.md"}})
	if v.Status != mission.MissionStatusRunning || v.HostNote != "" || v.RemoteDir != "/home/agentink-cli/a" || len(v.HostSkipped) != 1 || v.Cwd != "" {
		t.Fatalf("after running: %+v", v)
	}

	if v := h.report("1", api.HostMissionItem{Status: "launching", Note: noteCloning}); v.Status != mission.MissionStatusRunning {
		t.Fatal("a late report must not start a running mission again")
	}

	code := 3
	if v := h.report("1", api.HostMissionItem{Status: "failed", Reason: "boom", ExitCode: &code}); v.Status != mission.MissionStatusFailed || v.Reason != "boom" || *v.ExitCode != 3 {
		t.Fatalf("after failed: %+v", v)
	}

	if v := h.report("1", api.HostMissionItem{Status: "running"}); v.Status != mission.MissionStatusFailed {
		t.Fatal("an ended mission stays ended")
	}
}

func TestDecideHostReport_SameReportIsNoNews(t *testing.T) {
	t.Parallel()

	h := &hostMissions{t: t, m: mission.NewMissions()}
	h.queue("1", testHost)

	run := api.HostMissionItem{Status: mission.MissionStatusRunning, RemoteDir: "/srv/a", Skipped: []string{"doc x.md"}}
	v := h.report("1", run)

	if dec := mission.DecideHostReport(v, run); dec.Type != "" {
		t.Fatalf("the same report again writes %s", dec.Type)
	}

	if run.RemoteDir = "/srv/b"; mission.DecideHostReport(v, run).Type == "" {
		t.Fatal("a new directory is news")
	}
}

// The owner's Stop is shown until the machine confirms it, whatever it reports
// in between, and does not end the mission by itself.
func TestDecideHostReport_StopWaitsForTheMachine(t *testing.T) {
	t.Parallel()

	h := &hostMissions{t: t, m: mission.NewMissions()}
	cur := h.queue("1", testHost)

	stop := mission.DecideHostStopWaiting(cur)
	h.apply("1", stop.Type, stop.Data)

	want := runtime.StopWaitingNote(testHost)

	for _, r := range []api.HostMissionItem{{Status: "launching", Note: noteCloning}, {Status: "running", RemoteDir: "/x"}} {
		if v := h.report("1", r); v.HostNote != want || v.Status != r.Status {
			t.Fatalf("after %s: %s %q", r.Status, v.Status, v.HostNote)
		}
	}

	if v, _ := h.m.Get("1"); mission.DecideHostStopWaiting(v).Type != "" {
		t.Fatal("a second Stop writes nothing new")
	}

	if v := h.report("1", api.HostMissionItem{Status: "stopped"}); v.Status != mission.MissionStatusStopped || v.HostNote != "" {
		t.Fatalf("after stopped: %s %q", v.Status, v.HostNote)
	}
}

func TestDecideHostLaunchOutcome(t *testing.T) {
	t.Parallel()

	h := &hostMissions{t: t, m: mission.NewMissions()}
	cur := h.queue("1", testHost)

	if d := mission.DecideHostLaunchOutcome(cur, runtime.HostOutcome{State: runtime.HostDone}); d.Type != "" {
		t.Fatalf("done wrote %s", d.Type)
	}

	unsure := mission.DecideHostLaunchOutcome(cur, runtime.HostOutcome{State: runtime.HostUncertain})
	h.apply("1", unsure.Type, unsure.Data)

	if v, _ := h.m.Get("1"); v.Status != mission.MissionStatusLaunching || v.HostNote != runtime.HostNoteUncertain {
		t.Fatalf("uncertain: %s %q", v.Status, v.HostNote)
	}

	if d := mission.DecideHostLaunchOutcome(cur, runtime.HostOutcome{State: runtime.HostRefused, Reason: "no"}); d.Type != mission.EventMissionFailed {
		t.Fatalf("refused wrote %q", d.Type)
	}
}

func TestDecideHostLaunch_Table(t *testing.T) {
	t.Parallel()

	on := func(host, spec, origin string) api.MissionView {
		return api.MissionView{Host: host, SpecID: spec, Project: testProject, Origin: origin}
	}
	ready := runtime.HostReach{State: api.HostConnected, Limit: 2}

	tests := map[string]struct {
		in   mission.HostLaunchInput
		want error
	}{
		"ready":                  {mission.HostLaunchInput{EnableLaunch: true, Reach: ready}, nil},
		"launch disabled":        {mission.HostLaunchInput{Reach: ready}, runtime.ErrLaunchDisabled},
		"nobody registered it":   {mission.HostLaunchInput{EnableLaunch: true}, runtime.ErrUnknownHost},
		"revoked":                {mission.HostLaunchInput{EnableLaunch: true, Reach: runtime.HostReach{State: api.HostRevoked}}, runtime.ErrUnknownHost},
		"gone for a moment":      {mission.HostLaunchInput{EnableLaunch: true, Reach: runtime.HostReach{State: api.HostReconnecting}}, runtime.ErrHostOffline},
		"gone":                   {mission.HostLaunchInput{EnableLaunch: true, Reach: runtime.HostReach{State: api.HostUnknown}}, runtime.ErrHostOffline},
		"another version":        {mission.HostLaunchInput{EnableLaunch: true, Reach: runtime.HostReach{State: api.HostIncompatible}}, runtime.ErrHostIncompatible},
		"full":                   {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, Live: []api.MissionView{on(testHost, "A-1", "panel"), on(testHost, "A-2", "panel")}}, runtime.ErrHostLimit},
		"a terminal is no place": {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, Live: []api.MissionView{on(testHost, "A-1", "panel"), on(testHost, "A-2", "terminal")}}, nil},
		"another machine's":      {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, Live: []api.MissionView{on("b", "A-1", "panel"), on("b", "A-2", "panel")}}, nil},
		"the spec is busy":       {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, SpecID: "a-1", Live: []api.MissionView{on("b", "A-1", "panel")}}, runtime.ErrHostSpecBusy},
		// INK-19 scenario 33: its commits would go nowhere.
		"its branch is on another machine": {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, SpecID: "A-1", BranchHost: "b"}, runtime.ErrHostBranch},
		"its branch is on this machine":    {mission.HostLaunchInput{EnableLaunch: true, Reach: ready, SpecID: "A-1", BranchHost: testHost}, nil},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tc.in.Host, tc.in.Project = testHost, testProject
			if err := mission.DecideHostLaunch(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestDecideReopen_HostMissionNamesTheCommand(t *testing.T) {
	t.Parallel()

	m := api.MissionView{MissionID: "1", Host: testHost, Status: mission.MissionStatusFinished, RemoteDir: "/home/agentink-cli/a", AgentSessionID: "s-1"}

	err := mission.DecideReopen(m, true, true, true)
	if !errors.Is(err, runtime.ErrHostMission) || !strings.Contains(err.Error(), "cd /home/agentink-cli/a && claude --resume s-1") {
		t.Fatalf("err = %v", err)
	}
}

func TestDecideStop_HostMissionAsksTheMachine(t *testing.T) {
	t.Parallel()

	m := api.MissionView{MissionID: "1", Host: testHost, Status: mission.MissionStatusLaunching, Origin: runtime.OriginPanel}
	if dec, err := mission.DecideStop(m, true, true, true, ""); err != nil || !dec.CallRuntimeStop {
		t.Fatalf("a mission without a handle: %+v, %v", dec, err)
	}

	m.Origin = runtime.OriginTerminal
	if dec, err := mission.DecideStop(m, true, true, false, ""); err != nil || dec.CallRuntimeStop {
		t.Fatalf("a terminal session is only marked: %+v, %v", dec, err)
	}
}
