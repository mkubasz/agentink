package daemon_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// TestHostMission_StopOfUnknownMissionEnds: a Stop always ends. A mission this
// machine never heard of is stopped with the reason; one whose launch Rex never
// answered is looked for in Rex, and the pane Rex made all the same is closed.
func TestHostMission_StopOfUnknownMissionEnds(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, _ := vpsWith(t, rex)
	url := origin(t)

	h.wantEnd(h.end("m0"), ledger.StateDone)

	if got := h.waitState("m0", agentmission.MissionStatusStopped); !strings.Contains(got.Reason, "does not know") {
		t.Fatalf("stopped %+v", got)
	}

	// Rex made the pane, and its answer was lost.
	rex.mu.Lock()
	rex.cut = true
	rex.mu.Unlock()

	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateUncertain)
	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusStopped)

	if !slices.Contains(rex.ended(), "block:m1") {
		t.Fatalf("the pane Rex made was not closed: %v", rex.ended())
	}

	// Rex made nothing: there is no agent to stop.
	rex.mu.Lock()
	rex.cut, rex.launchErr = false, context.DeadlineExceeded
	rex.mu.Unlock()

	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateUncertain)
	h.wantEnd(h.end("m2"), ledger.StateDone)

	if got := h.waitState("m2", agentmission.MissionStatusStopped); !strings.Contains(got.Reason, "no pane") {
		t.Fatalf("stopped %+v", got)
	}

	// A live pane with the label that Rex places elsewhere may be the agent: the
	// Stop is refused and the mission stays, holding its directory.
	rex.mu.Lock()
	rex.cut, rex.launchErr, rex.unsure = true, nil, "block:stray"
	rex.mu.Unlock()

	h.wantEnd(h.start1(launchOf("m3", "INK-3", url)), ledger.StateUncertain)
	h.wantReason(h.end("m3"), "cannot say where")

	if last := h.heard("m3"); last[len(last)-1].Status == agentmission.MissionStatusStopped {
		t.Fatalf("a mission whose agent may run was stopped: %+v", last)
	}
}

// TestHostMission_StopIsNotHeldByAnotherMissionsPane: missions without a spec share
// their pane's label. B's launch was never answered; A runs, or ran, in a pane Rex
// names no directory for. B's Stop does not take A's pane for B's: it ends B. Rex is
// told of A's pane, and of the directory of C, whose launch was lost too; not of A's,
// whose pane is known: a program there may be B's.
func TestHostMission_StopIsNotHeldByAnotherMissionsPane(t *testing.T) {
	t.Parallel()

	for _, aEnded := range []bool{false, true} {
		rex, h := &fakeRex{unsure: "block:mA"}, startHub(t)
		run(t, h.machine(), daemon.Config{Limit: 3, Launcher: launcher(rex)}).waitLink(api.HostConnected)

		url := origin(t)

		h.wantEnd(h.start1(launchOf("mA", "", url)), ledger.StateDone)
		h.waitState("mA", agentmission.MissionStatusRunning)

		if aEnded { // A's agent stays in its pane after A ended
			h.wantEnd(h.end("mA"), ledger.StateDone)
			h.waitState("mA", agentmission.MissionStatusStopped)
		}

		rex.mu.Lock()
		rex.launchErr = context.DeadlineExceeded
		rex.mu.Unlock()

		h.wantEnd(h.start1(launchOf("mC", "", url)), ledger.StateUncertain)
		h.wantEnd(h.start1(launchOf("mB", "", url)), ledger.StateUncertain)
		h.wantEnd(h.end("mB"), ledger.StateDone)
		h.waitState("mB", agentmission.MissionStatusStopped)

		if !aEnded && slices.Contains(rex.ended(), "block:mA") {
			t.Fatalf("A's pane was closed: %v", rex.ended())
		}

		rex.mu.Lock()
		asked := slices.Clone(rex.others)
		rex.mu.Unlock()

		if len(asked) == 0 {
			t.Fatalf("ended %v: Rex was never asked for B's pane", aEnded)
		}

		told := asked[len(asked)-1]
		aDir, bDir, cDir := remoteDir(h.heard("mA")), remoteDir(h.heard("mB")), remoteDir(h.heard("mC"))

		if aDir == "" || cDir == "" || slices.Contains(told.Dirs, aDir) || !slices.Contains(told.Dirs, cDir) || slices.Contains(told.Dirs, bDir) {
			t.Fatalf("ended %v: Rex was told of %+v; A works in %q, C in %q", aEnded, told, aDir, cDir)
		}
	}
}

// remoteDir is the directory a mission was last heard to work in.
func remoteDir(items []api.HostMissionItem) string {
	dir := ""

	for _, it := range items {
		if it.RemoteDir != "" {
			dir = it.RemoteDir
		}
	}

	return dir
}

// input sends text to a mission's agent.
func (h *hub) input(mission, text string) string {
	h.t.Helper()

	return h.send(&hostpb.Command{Body: &hostpb.Command_Input{Input: &hostpb.Input{MissionId: mission, Text: text}}})
}

func (f *fakeRex) typedInto(mission string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []string

	for _, t := range f.typed {
		if strings.HasPrefix(t, "block:"+mission+" ") {
			out = append(out, t)
		}
	}

	return out
}

// settled waits for the daemon to look at its missions a few times.
func settled() { time.Sleep(15 * 20 * time.Millisecond) }

// TestDaemon_RestartKeepsLiveMissions: the daemon starts again on a machine that did
// not; its agent still runs, so the mission still runs and still takes input.
func TestDaemon_RestartKeepsLiveMissions(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)
	must(t, m.stop())

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)
	settled()

	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	if all := h.heard("m1"); all[len(all)-1].Status != agentmission.MissionStatusRunning {
		t.Fatalf("reported %+v", all)
	}

	if got := rex.typedInto("m1"); !slices.Equal(got, []string{"block:m1 hello"}) {
		t.Fatalf("typed %v", got)
	}
}

// TestDaemon_RebootEndsLostMissions: the machine started again, so no agent of
// before runs, whether Rex brought its pane back or not.
func TestDaemon_RebootEndsLostMissions(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	url := origin(t)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)
	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateDone)
	h.waitState("m2", agentmission.MissionStatusRunning)
	must(t, m.stop())

	box.restart()
	// Rex brought back m1's pane with a shell in it; m2's is gone.
	rex.says(func(id string) (agentruntime.InspectResult, error) {
		if id == "block:m2" {
			return agentruntime.InspectResult{State: agentruntime.InspectMissing}, nil
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: 1_000_001, Name: "bash", Argv0: "-bash"}}, nil
	})

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)

	for _, id := range []string{"m1", "m2"} {
		if got := h.waitState(id, agentmission.MissionStatusFailed); got.Reason != "the machine restarted" {
			t.Fatalf("%s: %+v", id, got)
		}
	}

	h.wantReason(h.input("m1", "hello"), "")

	if got := rex.typedInto("m1"); len(got) > 0 {
		t.Fatalf("typed into a shell: %v", got)
	}
}

// TestDaemon_RebootEndsMissionsWhileRexIsDown: the machine started again and Rex
// does not answer. Another boot proves no agent of before runs, without Rex.
func TestDaemon_RebootEndsMissionsWhileRexIsDown(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)
	must(t, m.stop())

	box.restart()
	rex.says(func(string) (agentruntime.InspectResult, error) {
		return agentruntime.InspectResult{}, errors.New("rex is not running")
	})

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != "the machine restarted" {
		t.Fatalf("%+v", got)
	}
}

// TestHostMission_StopDuringIdentify: Rex has not named the agent's program yet, and
// the daemon asks again for seconds. The launch that ends after a Stop does not undo it.
func TestHostMission_StopDuringIdentify(t *testing.T) {
	t.Parallel()

	const poll = 3 * time.Second // identify waits four of them

	rex := &fakeRex{hide: true}
	h := startHub(t)
	l := launcherOn(rex, newMachine())
	l.Poll = poll
	m := run(t, h.machine(), daemon.Config{Launcher: l})
	m.waitLink(api.HostConnected)

	launch := h.start1(launchOf("m1", specOne, origin(t)))

	eventually(t, "the launch at Rex", func() bool { return len(rex.requests()) == 1 })
	time.Sleep(poll / 2)
	h.wantEnd(h.end("m1"), ledger.StateDone)
	h.wantEnd(launch, ledger.StateDone)

	if got := h.heard("m1"); got[len(got)-1].Status != agentmission.MissionStatusStopped {
		t.Fatalf("reported %+v", got[len(got)-1])
	}
}

// TestDaemon_RebootEndsUnansweredLaunch: Rex never answered a launch, so the daemon
// has no pane for it. The machine started again: no agent of before runs, and the
// mission ends without a Stop.
func TestDaemon_RebootEndsUnansweredLaunch(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{launchErr: context.DeadlineExceeded}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateUncertain)
	must(t, m.stop())

	box.restart()
	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != "the machine restarted" {
		t.Fatalf("%+v", got)
	}
}

// TestHostMission_SlowProgramIsNotCalledUncertain: Rex names the agent's program only
// at its third answer. While the launch still asks, the daemon's own looks leave the
// mission alone: it is never reported uncertain on the way to running.
func TestHostMission_SlowProgramIsNotCalledUncertain(t *testing.T) {
	t.Parallel()

	var asked int

	rex := &fakeRex{}
	rex.says(func(block string) (agentruntime.InspectResult, error) {
		asked++ // under rex.mu, as children

		if asked < 3 {
			return agentruntime.InspectResult{State: agentruntime.InspectRunning}, nil
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: rex.children[block], Name: "claude"}}, nil
	})

	rex.hide = true // only the answer above names the program
	h, _ := vpsWith(t, rex)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	for _, it := range h.heard("m1") {
		if it.Note == agentruntime.HostNoteUncertain {
			t.Fatalf("reported %+v", h.heard("m1"))
		}
	}
}

// TestDaemon_RestoredPaneIsNotTheMission: Rex started again and brought the pane
// back with its id and a shell in it. A pane is not the program: nothing is typed
// into the shell, and the mission ends.
func TestDaemon_RestoredPaneIsNotTheMission(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	url := origin(t)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)
	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateDone)
	h.waitState("m2", agentmission.MissionStatusRunning)

	// While the daemon runs, m1's agent is gone and a shell holds its pane.
	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	rex.says(func(id string) (agentruntime.InspectResult, error) {
		if id == "block:m1" {
			return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: 1_000_002, Name: "zsh", Argv0: "-zsh"}}, nil
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning}, nil
	})

	h.wantReason(h.input("m1", "hello"), "")

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != "the agent's program is gone" {
		t.Fatalf("m1: %+v", got)
	}

	// While the daemon was down, m2's agent ended and another process took its pid.
	must(t, m.stop())

	box.mu.Lock()
	box.again[rex.child("m2")] = true
	box.mu.Unlock()

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)
	h.wantReason(h.input("m2", "hello"), "")

	if got := h.waitState("m2", agentmission.MissionStatusFailed); got.Reason != "the agent's program is gone" {
		t.Fatalf("m2: %+v", got)
	}

	if got := append(rex.typedInto("m1"), rex.typedInto("m2")...); len(got) > 0 {
		t.Fatalf("typed into a pane that is not the mission: %v", got)
	}
}

// TestDaemon_LaunchCutBeforeIdentityIsChecked: Rex made the pane, and the daemon
// went before it knew the program. It is called running only when the pane's
// process is the profile's program on the same boot; else it stays uncertain, is
// not launched again, and nothing is typed.
func TestDaemon_LaunchCutBeforeIdentityIsChecked(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{hide: true}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	url := origin(t)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateUncertain)
	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateUncertain)

	if got := h.heard("m1"); got[len(got)-1].Status != agentmission.MissionStatusLaunching || got[len(got)-1].Note != agentruntime.HostNoteUncertain {
		t.Fatalf("reported %+v", got)
	}

	h.wantReason(h.input("m1", "hello"), "does not run")
	must(t, m.stop())

	// m1's pane runs the profile's program; m2's holds a shell.
	rex.mu.Lock()
	rex.hide = false
	rex.mu.Unlock()
	rex.says(func(id string) (agentruntime.InspectResult, error) {
		if id == "block:m2" {
			return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: 1_000_003, Name: "bash", Argv0: "-bash"}}, nil
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning}, nil
	})

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)
	h.waitState("m1", agentmission.MissionStatusRunning)
	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	settled()
	h.wantReason(h.input("m2", "hello"), "does not run")

	if got := h.heard("m2"); got[len(got)-1].Status != agentmission.MissionStatusLaunching || got[len(got)-1].Note != agentruntime.HostNoteUncertain {
		t.Fatalf("m2 reported %+v", got)
	}

	if len(rex.requests()) != 2 || len(rex.typedInto("m2")) > 0 {
		t.Fatalf("launched %d, typed into m2 %v", len(rex.requests()), rex.typedInto("m2"))
	}
}

// listed is what the machine said it runs when it last connected.
func (h *hub) listed() (int, map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := map[string]string{}
	if len(h.lists) == 0 {
		return 0, out
	}

	for _, m := range h.lists[len(h.lists)-1] {
		out[m.GetMissionId()] = m.GetStatus()
	}

	return len(h.lists), out
}

// TestHostMission_UncertainIsListedAtConnect: at each connect the machine lists
// what lives there; a mission whose launch Rex never answered is uncertain, and it
// is not launched again.
func TestHostMission_UncertainIsListedAtConnect(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	url := origin(t)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)

	rex.mu.Lock()
	rex.cut = true
	rex.mu.Unlock()

	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateUncertain)
	must(t, m.stop())

	before, _ := h.listed()

	run(t, dir, daemon.Config{Launcher: launcherOn(rex, box)}).waitLink(api.HostConnected)

	var got map[string]string

	eventually(t, "a new list", func() bool {
		var n int

		n, got = h.listed()

		return n > before
	})

	if want := map[string]string{"m1": agentmission.MissionStatusRunning, "m2": agentruntime.HostNoteUncertain}; !maps.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}

	settled()

	if n := len(rex.requests()); n != 2 {
		t.Fatalf("Rex was asked for %d agents", n)
	}
}

// TestHostMission_RexTimeoutIsListedUncertain: Rex does not answer a launch in time.
// The daemon goes on; when only the hub comes back, the machine lists the mission as
// uncertain, not as launching.
func TestHostMission_RexTimeoutIsListedUncertain(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{launchErr: context.DeadlineExceeded}
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, newMachine())})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateUncertain)

	if got := h.heard("m1"); got[len(got)-1].Note != agentruntime.HostNoteUncertain {
		t.Fatalf("reported %+v", got)
	}

	before, _ := h.listed()

	h.stop()
	h.start()
	m.waitLink(api.HostConnected)

	var got map[string]string

	eventually(t, "a new list", func() bool {
		var n int

		n, got = h.listed()

		return n > before
	})

	if got["m1"] != agentruntime.HostNoteUncertain {
		t.Fatalf("listed %v", got)
	}
}

// TestHostActivity_CorrectsClockSkew: this machine's clock is an hour behind the
// hub's. What it says happened goes on the timeline at the hub's time.
func TestHostActivity_CorrectsClockSkew(t *testing.T) {
	t.Parallel()

	const behind = time.Hour

	h := startHub(t)
	dir := h.machine()
	clock := func() time.Time { return time.Now().Add(-behind) }

	sp := openSpool(t, dir)
	_, err := sp.Add(&hostpb.Item{Kind: activity, Project: project, MissionId: "m1", At: clock().UTC().Format(api.HostTime), Payload: []byte(`{"n":1}`)}, "")
	must(t, err)

	run(t, dir, daemon.Config{Now: clock}).waitLink(api.HostConnected)
	eventually(t, "the activity", func() bool { return len(h.got()) == 1 })

	h.mu.Lock()
	at := h.times[0]
	h.mu.Unlock()

	if off := time.Since(at); off > time.Minute || off < -time.Minute {
		t.Fatalf("the activity is %v off the hub's time", off)
	}
}
