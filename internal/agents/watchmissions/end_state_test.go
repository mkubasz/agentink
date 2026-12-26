package watchmissions_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The end of a mission seen in its pane carries where its folder stood then.
func TestWatchMissions_EndRecordsWhereTheFolderStood(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	run := func(args ...string) string {
		t.Helper()

		out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput() //nolint:gosec // G204: the test's own arguments
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}

		return strings.TrimSpace(string(out))
	}

	run("init", "-q")
	run("commit", "-q", "--allow-empty", "-m", "one")

	head := run("rev-parse", "HEAD")

	for name, code := range map[string]int{mission.MissionStatusFinished: 0, mission.MissionStatusFailed: 3} {
		b, m := setupWatch(t)
		rt := &stubRuntime{results: []inspectStep{{res: runtime.InspectResult{State: runtime.InspectExited, ExitCode: &code}}}}
		w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 5 * time.Millisecond, MissThreshold: 1})
		t.Cleanup(w.Close)

		id := eventlog.NewID(time.Now())

		b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)
		publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{MissionID: id, Project: testWatchProject, Cwd: dir, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
		publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s", testKeyRexBlock: "b"}})

		deadline := time.Now().Add(time.Minute)
		for time.Now().Before(deadline) {
			if got, _ := m.Get(id); mission.IsTerminalMissionStatus(got.Status) {
				break
			}

			time.Sleep(5 * time.Millisecond)
		}

		if got, _ := m.Get(id); got.Status != name || got.EndCommit != head {
			t.Errorf("mission = %s at %q, want %s at %q", got.Status, got.EndCommit, name, head)
		}
	}
}

// While somebody else ends a mission its pane is closed already: the watcher
// writes no end of its own, and does when that one came to nothing.
func TestWatchMissions_LeavesAnEndUnderWayAlone(t *testing.T) {
	t.Parallel()

	b, m := setupWatch(t)
	rt := &stubRuntime{results: []inspectStep{{res: runtime.InspectResult{State: runtime.InspectMissing}}}}
	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 5 * time.Millisecond, MissThreshold: 1})
	t.Cleanup(w.Close)

	id := eventlog.NewID(time.Now())
	publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{MissionID: id, Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s", testKeyRexBlock: "b"}})

	release, ok := m.TryEnd(id)
	if !ok {
		t.Fatal("a running mission cannot be ended")
	}

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)
	publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s", testKeyRexBlock: "b"}})

	waitUntil(func() bool { return rt.calls.Load() >= 3 })

	if got, _ := m.Get(id); got.Status != mission.MissionStatusRunning {
		t.Fatalf("mission = %s (%s) while somebody else was ending it", got.Status, got.Reason)
	}

	release()
	waitUntil(func() bool { got, _ := m.Get(id); return mission.IsTerminalMissionStatus(got.Status) })

	if got, _ := m.Get(id); got.Status != mission.MissionStatusFailed {
		t.Errorf("mission = %s, want it failed once nobody was ending it", got.Status)
	}
}

// waitUntil waits a bounded time; the caller then asserts what it waited for.
func waitUntil(done func() bool) {
	for deadline := time.Now().Add(time.Minute); !done() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
}

// reopenedRuntime loses the pane of a mission that is stopped and reopened while
// the hub asks for it.
type reopenedRuntime struct {
	stubRuntime

	reopen func()
	answer runtime.InspectState // about the old pane
}

func (r *reopenedRuntime) Inspect(ctx context.Context, handle runtime.LaunchHandle) (runtime.InspectResult, error) {
	res, err := r.stubRuntime.Inspect(ctx, handle)
	if handle.Data[testKeyRexBlock] == "old" {
		r.reopen()

		res.State = r.answer
	}

	return res, err
}

// An answer about the pane from before a reopen says nothing about the new one, and
// leaves the end of the mission free for others.
func TestWatchMissions_AnswerFromBeforeAReopen(t *testing.T) {
	t.Parallel()

	for _, answer := range []runtime.InspectState{runtime.InspectMissing, runtime.InspectExited} {
		t.Run(string(answer), func(t *testing.T) {
			t.Parallel()
			watchThroughAReopen(t, answer)
		})
	}
}

func watchThroughAReopen(t *testing.T, answer runtime.InspectState) {
	t.Helper()

	b, m := setupWatch(t)
	id := eventlog.NewID(time.Now())
	rt := &reopenedRuntime{answer: answer, reopen: func() {
		publishMissionEvent(t, b, id, mission.EventMissionStopped, mission.MissionStoppedData{MissionID: id})
		publishMissionEvent(t, b, id, mission.EventMissionReopened, mission.MissionReopenedData{
			MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s", testKeyRexBlock: "new"},
		})
	}}
	w := watchmissions.New(watchmissions.Options{Bus: b, Missions: m, Runtime: rt, PollInterval: 5 * time.Millisecond, MissThreshold: 1})
	t.Cleanup(w.Close)

	b.React("agents.watchmissions", w.Handle, mission.EventMissionRunning)
	publishMissionEvent(t, b, id, mission.EventMissionQueued, mission.MissionQueuedData{MissionID: id, Project: testWatchProject, Profile: testWatchProfile, RuntimeKind: rex.RuntimeKindRex})
	publishMissionEvent(t, b, id, mission.EventMissionRunning, mission.MissionRunningData{MissionID: id, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "s", testKeyRexBlock: "old"}})

	waitUntil(func() bool { return rt.calls.Load() >= 3 })

	if got, _ := m.Get(id); got.Status != mission.MissionStatusRunning {
		t.Errorf("reopened mission = %s (%s), want it running", got.Status, got.Reason)
	}

	free := false

	waitUntil(func() bool {
		var release func()
		if release, free = m.TryEnd(id); free {
			release()
		}

		return free
	})

	if !free {
		t.Error("the watcher still holds the end of the reopened mission")
	}
}
