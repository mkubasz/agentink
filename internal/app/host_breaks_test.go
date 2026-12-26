package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"

	agentactivity "github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// takeEntry hands the hub the n-th entry of activity the machine kept, said at at.
func (h *hostHub) takeEntry(t *testing.T, n uint64, at time.Time, kind, session string) {
	t.Helper()

	payload := fmt.Sprintf(`{"agent":"claude","kind":%q,"agent_session_id":%q,"at":%q}`, kind, session, at.Format(time.RFC3339Nano))

	out, err := h.app.TakeHostItem(t.Context(), hostName, hostlink.Item{
		Epoch: "e1", N: n, Kind: activityKind, Project: ownRepo, MissionID: hostMission, At: at, Payload: []byte(payload),
	})
	if err != nil || out.State != hostlink.Accepted {
		t.Fatalf("entry %d: %+v, %v", n, out, err)
	}
}

func (h *hostHub) hostMissionView(t *testing.T) api.MissionView {
	t.Helper()

	all, err := h.Missions(t.Context(), nil)
	if err != nil || len(all) != 1 {
		t.Fatalf("missions: %+v, %v", all, err)
	}

	return all[0]
}

// TestHostActivity_LateSessionEndDoesNotEndNewerRun: the end of an earlier session
// gets to the hub after the next session began. It ends nothing, and the mission
// stays with the newer session.
func TestHostActivity_LateSessionEndDoesNotEndNewerRun(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	h.missionOn(t, hostName, ownRepo)

	const older, newer = "11111111-aaaa", "22222222-bbbb"

	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)

	h.takeEntry(t, 1, t0, api.ActivitySessionStart, older)
	h.takeEntry(t, 2, t0.Add(2*time.Minute), api.ActivitySessionStart, newer)
	h.takeEntry(t, 3, t0.Add(time.Minute), api.ActivitySessionEnd, older)
	h.takeEntry(t, 4, t0.Add(3*time.Minute), api.ActivitySessionEnd, older)

	v := h.hostMissionView(t)
	if v.AgentSessionID != newer || v.ActivityState == agentactivity.ActivityEnded || agentmission.IsTerminalMissionStatus(v.Status) {
		t.Fatalf("session %q, state %q, status %q", v.AgentSessionID, v.ActivityState, v.Status)
	}

	h.takeEntry(t, 5, t0.Add(4*time.Minute), api.ActivitySessionEnd, newer)

	if v := h.hostMissionView(t); v.ActivityState != agentactivity.ActivityEnded {
		t.Fatalf("the newer session ended and the state is %q", v.ActivityState)
	}
}

// event writes down one event of a mission, as the hub's own code does.
func (h *hostHub) event(t *testing.T, id, typ string, data any) {
	t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}

	e := eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: typ, At: time.Now().UTC(), Project: ownRepo, Subject: "mission/" + id, Rev: 1, Data: raw,
	}
	if err := h.app.Bus().Publish(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

// onHost writes down a mission of vps-1 in a status.
func (h *hostHub) onHost(t *testing.T, id, origin, typ string) {
	t.Helper()

	h.event(t, id, agentmission.EventMissionQueued, agentmission.MissionQueuedData{
		MissionID: id, Project: ownRepo, Profile: testCLIClaude, Host: hostName, RuntimeKind: agentruntime.RuntimeKindHost, Origin: origin,
	})

	switch typ {
	case agentmission.EventMissionLaunching:
		h.event(t, id, typ, agentmission.MissionLaunchingData{MissionID: id, RuntimeKind: agentruntime.RuntimeKindHost})
	case agentmission.EventMissionRunning:
		h.event(t, id, typ, agentmission.MissionRunningData{MissionID: id, RuntimeKind: agentruntime.RuntimeKindHost})
	case agentmission.EventMissionStopped:
		h.event(t, id, typ, agentmission.MissionStoppedData{MissionID: id})
	}
}

// connect opens the machine's stream with its list of missions and reads the Hello.
func (h *hostHub) connect(t *testing.T, id daemon.Identity, list ...*hostpb.HostMission) hostpb.HostLink_CommandsClient {
	t.Helper()

	conn, err := grpcapi.Dial(h.addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)

	ctx = metadata.AppendToOutgoingContext(ctx, grpcapi.MetaAuthorization, "Bearer "+id.Token,
		grpcapi.MetaInstall, id.InstallID, grpcapi.MetaProtocol, "1")

	s, err := hostpb.NewHostLinkClient(conn).Commands(ctx, &hostpb.CommandsRequest{Missions: list})
	if err != nil {
		t.Fatal(err)
	}

	if c, err := s.Recv(); err != nil || c.GetHello() == nil {
		t.Fatalf("no Hello: %v, %v", c, err)
	}

	return s
}

func (h *hostHub) status(t *testing.T, id string) api.MissionView {
	t.Helper()

	all, err := h.Missions(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, v := range all {
		if v.MissionID == id {
			return v
		}
	}

	t.Fatalf("no mission %s", id)

	return api.MissionView{}
}

// TestHostLink_MissionListsAreCompared: at each connect the hub compares its
// missions on the machine with the machine's list. What the machine does not know,
// and has no command on its way, ended there; what the hub ended and the machine
// still runs gets a Stop; an uncertain launch is shown uncertain; one the hub lost
// (restored from a copy) is written down again if its project is granted. A mission
// of a terminal and one whose launch waits are left alone.
func TestHostLink_MissionListsAreCompared(t *testing.T) {
	t.Parallel()

	const (
		gone, waiting, unsure, ended, same, terminal = "01MA00000000000000000000A1", "01MA00000000000000000000A2",
			"01MA00000000000000000000A3", "01MA00000000000000000000A4", "01MA00000000000000000000A5", "01MA00000000000000000000A6"
		restored, hidden = "01MA00000000000000000000A7", "01MA00000000000000000000A8"
		closedHere       = "01MA00000000000000000000A9" // a terminal's session the hub marked ended: its hooks end it, no Stop
	)

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)

	h.onHost(t, gone, agentruntime.OriginPanel, agentmission.EventMissionRunning)
	h.onHost(t, waiting, agentruntime.OriginPanel, agentmission.EventMissionLaunching)
	h.onHost(t, unsure, agentruntime.OriginPanel, agentmission.EventMissionLaunching)
	h.onHost(t, ended, agentruntime.OriginPanel, agentmission.EventMissionStopped)
	h.onHost(t, same, agentruntime.OriginPanel, agentmission.EventMissionRunning)
	h.onHost(t, terminal, agentruntime.OriginTerminal, agentmission.EventMissionRunning)
	h.onHost(t, closedHere, agentruntime.OriginTerminal, agentmission.EventMissionStopped)
	h.enqueueLaunch(t, waiting)

	s := h.connect(t, id,
		&hostpb.HostMission{MissionId: unsure, Project: ownRepo, Status: agentruntime.HostNoteUncertain},
		&hostpb.HostMission{MissionId: closedHere, Project: ownRepo, Origin: agentruntime.OriginTerminal, Status: agentmission.MissionStatusRunning},
		&hostpb.HostMission{MissionId: ended, Project: ownRepo, Status: agentmission.MissionStatusRunning},
		&hostpb.HostMission{MissionId: same, Project: ownRepo, Status: agentmission.MissionStatusRunning},
		&hostpb.HostMission{
			MissionId: restored, Project: ownRepo, SpecId: "INK-7", Profile: testCLIClaude, Origin: agentruntime.OriginPanel,
			RemoteDir: "/srv/agentink", Status: agentmission.MissionStatusRunning,
		},
		&hostpb.HostMission{MissionId: hidden, Project: "elsewhere", Profile: testCLIClaude, Status: agentmission.MissionStatusRunning},
	)

	if got := firstStop(t, s); got != ended {
		t.Fatalf("stopped %s, want %s", got, ended)
	}

	if v := h.status(t, restored); v.Status != agentmission.MissionStatusRunning || v.Host != hostName || v.SpecID != "INK-7" || v.RemoteDir != "/srv/agentink" {
		t.Errorf("restored: %+v", v)
	}

	if all, err := h.Missions(t.Context(), nil); err != nil || slices.ContainsFunc(all, func(v api.MissionView) bool { return v.MissionID == hidden }) {
		t.Errorf("a mission of a project the machine may not see was written down: %v", err)
	}

	for id, want := range map[string]api.MissionView{
		gone:     {Status: agentmission.MissionStatusFailed, Reason: "vps-1 no longer knows this mission"},
		unsure:   {Status: agentmission.MissionStatusLaunching, HostNote: agentruntime.HostNoteUncertain},
		waiting:  {Status: agentmission.MissionStatusLaunching},
		same:     {Status: agentmission.MissionStatusRunning},
		terminal: {Status: agentmission.MissionStatusRunning},
	} {
		if v := h.status(t, id); v.Status != want.Status || v.Reason != want.Reason || (want.HostNote != "" && v.HostNote != want.HostNote) {
			t.Errorf("%s: %s %q %q, want %+v", id, v.Status, v.Reason, v.HostNote, want)
		}
	}
}

// allow lets vps-1 see the project.
func (h *hostHub) allow(t *testing.T) {
	t.Helper()

	if _, err := h.AllowHost(t.Context(), hostName, ownRepo); err != nil {
		t.Fatal(err)
	}
}

// enqueueLaunch stores a launch for vps-1, as the panel's launch does.
func (h *hostHub) enqueueLaunch(t *testing.T, id string) {
	t.Helper()

	launch := &hostpb.Command{Body: &hostpb.Command_Launch{Launch: &hostpb.Launch{MissionId: id, Project: ownRepo}}}
	if _, err := h.app.HostLink().Enqueue(t.Context(), hostName, launch); err != nil {
		t.Fatal(err)
	}
}

// firstStop is the mission of the first Stop the machine gets.
func firstStop(t *testing.T, s hostpb.HostLink_CommandsClient) string {
	t.Helper()

	for {
		c, err := s.Recv()
		if err != nil {
			t.Fatal(err)
		}

		if st := c.GetStop(); st != nil {
			return st.GetMissionId()
		}
	}
}

// age moves back the time each waiting command of the machine was made.
func (h *hostHub) age(t *testing.T, by time.Duration) {
	t.Helper()

	dir := filepath.Join(h.dataDir, "hosts", "links", hostName, "commands")

	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		t.Fatalf("commands: %v, %v", files, err)
	}

	for _, f := range files {
		path := filepath.Join(dir, f.Name())

		raw, err := os.ReadFile(path) //nolint:gosec // the test's own file
		if err != nil {
			t.Fatal(err)
		}

		var c map[string]any
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}

		stamp, _ := c["at"].(string)

		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			t.Fatal(err)
		}

		c["at"] = at.Add(-by)

		if raw, err = json.Marshal(c); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestHostMission_LaunchNeverReceivedEnds: a launch that waited ten minutes for a
// machine which then says it never got it ends as failed, with the reason; the
// machine does not run it later.
func TestHostMission_LaunchNeverReceivedEnds(t *testing.T) {
	t.Parallel()

	const lost = "01MA00000000000000000000B1"

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)

	h.onHost(t, lost, agentruntime.OriginPanel, agentmission.EventMissionLaunching)
	h.enqueueLaunch(t, lost)

	h.stop()
	h.age(t, 11*time.Minute)

	h = startHostHubOn(t, h.dataDir)
	s := h.connect(t, id)

	if v := h.status(t, lost); v.Status != agentmission.MissionStatusFailed || v.Reason != "did not reach vps-1" {
		t.Fatalf("the lost launch: %s %q", v.Status, v.Reason)
	}

	got := make(chan *hostpb.Command, 8)

	go func() {
		for {
			c, err := s.Recv()
			if err != nil {
				return
			}

			got <- c
		}
	}()

	select {
	case c := <-got:
		t.Fatalf("the machine got %v", c)
	case <-time.After(300 * time.Millisecond):
	}
}

// answerStops plays a machine that does what it is told: each Stop it gets ends
// with its mission stopped.
func (h *hostHub) answerStops(t *testing.T, id daemon.Identity, s hostpb.HostLink_CommandsClient) {
	t.Helper()

	conn, err := grpcapi.Dial(h.addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	ctx := metadata.AppendToOutgoingContext(context.WithoutCancel(t.Context()), grpcapi.MetaAuthorization, "Bearer "+id.Token,
		grpcapi.MetaInstall, id.InstallID, grpcapi.MetaProtocol, "1")
	client := hostpb.NewHostLinkClient(conn)
	epoch := eventlog.NewID(time.Now())

	go func() {
		for n := uint64(1); ; n++ {
			c, err := s.Recv()
			if err != nil {
				return
			}

			if c.GetStop() == nil {
				continue
			}

			at := time.Now().UTC().Format(api.HostTime)
			report := &hostpb.Item{
				Seq: &hostpb.Seq{Epoch: epoch, N: 2*n - 1}, Kind: missionKind, Project: c.GetStop().GetProject(), MissionId: c.GetStop().GetMissionId(),
				At: at, Payload: []byte(`{"status":"stopped"}`),
			}
			done := &hostpb.Item{
				Seq: &hostpb.Seq{Epoch: epoch, N: 2 * n}, Kind: "outcome", At: at,
				Payload: fmt.Appendf(nil, `{"command_id":%q,"state":"done"}`, c.GetId()),
			}

			if _, err := client.Push(ctx, &hostpb.PushRequest{Items: []*hostpb.Item{report, done}}); err != nil {
				return
			}
		}
	}()
}

// TestHostMission_RevokeStopsAndRefuses: a machine with a running mission is not
// revoked unless the owner says to stop it. With that, the mission is stopped by
// the machine and the machine is revoked; then it may push nothing and launch nothing.
func TestHostMission_RevokeStopsAndRefuses(t *testing.T) {
	t.Parallel()

	const running = "01MA00000000000000000000C1"

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)

	h.onHost(t, running, agentruntime.OriginPanel, agentmission.EventMissionRunning)
	h.answerStops(t, id, h.connect(t, id, &hostpb.HostMission{MissionId: running, Project: ownRepo, Status: agentmission.MissionStatusRunning}))

	if err := h.RevokeHost(t.Context(), hostName, false); err == nil || !strings.Contains(err.Error(), "--stop") {
		t.Fatalf("revoke with a running mission: %v", err)
	}

	if err := h.RevokeHost(t.Context(), hostName, true); err != nil {
		t.Fatalf("revoke --stop: %v", err)
	}

	if v := h.status(t, running); v.Status != agentmission.MissionStatusStopped {
		t.Fatalf("after revoke --stop: %s %q", v.Status, v.Reason)
	}

	if err := push(t, h.addr, id); grpcapi.Reason(err) != grpcapi.ReasonHostRevoked {
		t.Fatalf("push after revoke: %v", err)
	}

	req := api.LaunchMissionRequest{Project: ownRepo, Profile: testCLIClaude, Prompt: "go", Host: hostName}
	if _, err := h.LaunchMission(t.Context(), ownRepo, req); err == nil {
		t.Fatal("a launch on a revoked machine was taken")
	}
}
