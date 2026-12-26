package mission_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject    = "agentink"
	testProfileAgy = "agy"
	keyMissionID   = "mission_id"
)

func mustApplyMission(t *testing.T, m *mission.Missions, evType, id string, at time.Time, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	env := eventlog.Envelope{
		ID:      eventlog.NewID(at),
		Type:    evType,
		At:      at,
		Project: testProject,
		Subject: "mission/" + id,
		Rev:     1,
		Data:    raw,
	}
	if err := m.Apply(env); err != nil {
		t.Fatalf("Apply %s: %v", evType, err)
	}
}

func TestMissions_LifecycleStickyTerminalAndIdempotency(t *testing.T) {
	t.Parallel()

	m := mission.NewMissions()
	t0 := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, mission.EventMissionQueued, "M1", t0, mission.MissionQueuedData{
		MissionID: "M1", Project: testProject, Profile: testProfileAgy, RuntimeKind: rex.RuntimeKindRex, IdempotencyKey: "k1",
	})
	mustApplyMission(t, m, mission.EventMissionLaunching, "M1", t0.Add(time.Second), mission.MissionLaunchingData{MissionID: "M1", RuntimeKind: rex.RuntimeKindRex})
	mustApplyMission(t, m, mission.EventMissionRunning, "M1", t0.Add(2*time.Second), mission.MissionRunningData{
		MissionID: "M1", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "session:1", testKeyRexBlock: "block:1"},
	})

	if m.ActiveCount() != 1 {
		t.Fatalf("ActiveCount = %d, want 1", m.ActiveCount())
	}

	if dup, ok := m.FindByIdempotencyKey(testProject, "k1"); !ok || dup.MissionID != "M1" {
		t.Fatalf("FindByIdempotencyKey k1 = (%+v, %v)", dup, ok)
	}

	// Stop transitions M1 to sticky terminal state.
	mustApplyMission(t, m, mission.EventMissionStopped, "M1", t0.Add(3*time.Second), mission.MissionStoppedData{MissionID: "M1", Reason: "owner stop"})

	// Late MissionFinished / MissionRunning must NOT overwrite sticky stopped state.
	mustApplyMission(t, m, mission.EventMissionFinished, "M1", t0.Add(4*time.Second), mission.MissionFinishedData{MissionID: "M1", ExitCode: 0})
	mustApplyMission(t, m, mission.EventMissionRunning, "M1", t0.Add(5*time.Second), mission.MissionRunningData{MissionID: "M1", RuntimeKind: rex.RuntimeKindRex})

	got, ok := m.Get("M1")
	if !ok || got.Status != mission.MissionStatusStopped || got.ExitCode != nil || got.FinishedAt == nil {
		t.Fatalf("sticky stopped violated: %+v", got)
	}

	if m.ActiveCount() != 0 {
		t.Fatalf("ActiveCount after stop = %d, want 0", m.ActiveCount())
	}

	assertFailedMissionAndOrder(t, m, t0)
}

func assertFailedMissionAndOrder(t *testing.T, m *mission.Missions, t0 time.Time) {
	t.Helper()

	// Failed mission is excluded from FindByIdempotencyKey so retries can proceed.
	mustApplyMission(t, m, mission.EventMissionQueued, "M2", t0.Add(10*time.Second), mission.MissionQueuedData{
		MissionID: "M2", Project: testProject, Profile: testProfileAgy, RuntimeKind: rex.RuntimeKindRex, IdempotencyKey: "k2",
	})
	mustApplyMission(t, m, mission.EventMissionFailed, "M2", t0.Add(11*time.Second), mission.MissionFailedData{MissionID: "M2", Reason: "rex offline"})

	if _, ok := m.FindByIdempotencyKey(testProject, "k2"); ok {
		t.Fatal("failed mission should not satisfy FindByIdempotencyKey")
	}

	list := m.List(mission.MissionFilter{Project: testProject})
	if len(list) != 2 || list[0].MissionID != "M2" || list[1].MissionID != "M1" {
		t.Fatalf("List order = %+v", list)
	}
}

// R11 (AQ5 A): a permission waits at once, an idle prompt after 60 s; any
// other state, and a mission that ended, waits for nothing.
func TestMissionInboxAt(t *testing.T) {
	t.Parallel()

	m := mission.NewMissions()
	t0 := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	id := "01M9Y214G4DYDY9KYJTMN4E51B"

	mustApplyMission(t, m, mission.EventMissionQueued, id, t0, map[string]string{keyMissionID: id, "project": testProject, "profile": testProfileAgy})

	cases := []struct {
		state string
		since time.Time
		want  *time.Time
	}{
		{activity.ActivityWorking, t0.Add(time.Second), nil},
		{activity.ActivityAwaitingPermission, t0.Add(2 * time.Second), at(t0.Add(2 * time.Second))},
		{activity.ActivityAwaitingPrompt, t0.Add(3 * time.Second), at(t0.Add(63 * time.Second))},
		{activity.ActivityEnded, t0.Add(4 * time.Second), nil},
		{activity.ActivityAwaitingPrompt, t0.Add(5 * time.Second), at(t0.Add(65 * time.Second))},
	}

	for _, c := range cases {
		mustApplyMission(t, m, activity.EventMissionStateChanged, id, c.since, activity.MissionStateChangedData{MissionID: id, State: c.state, Since: c.since})

		assertInboxAt(t, m, id, c.state, c.want)
	}

	mustApplyMission(t, m, mission.EventMissionStopped, id, t0.Add(6*time.Second), map[string]string{keyMissionID: id, "reason": "owner"})
	assertInboxAt(t, m, id, "stopped", nil)
}

func at(t time.Time) *time.Time { return &t }

func assertInboxAt(t *testing.T, m *mission.Missions, id, label string, want *time.Time) {
	t.Helper()

	v, _ := m.Get(id)
	if (want == nil) != (v.InboxAt == nil) || (want != nil && !v.InboxAt.Equal(*want)) {
		t.Fatalf("%s: inbox_at %v, want %v", label, v.InboxAt, want)
	}

	if listed := m.List(mission.MissionFilter{}); len(listed) != 1 || (listed[0].InboxAt == nil) != (want == nil) {
		t.Fatalf("%s: list disagrees with get: %+v", label, listed)
	}
}

// G14: a waiting entry leaves when the mission ends, and a replay after a hub
// restart rebuilds the same entry from the log alone.
func TestAwaitingClearedOnTerminalAndReplay(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	id := "01M9Y214G4DYDY9KYJTMN4E51C"
	since := t0.Add(time.Second)

	replay := func(withEnd bool) *mission.Missions {
		m := mission.NewMissions()
		mustApplyMission(t, m, mission.EventMissionQueued, id, t0, map[string]string{keyMissionID: id, "project": testProject, "profile": testProfileAgy})
		mustApplyMission(t, m, mission.EventMissionRunning, id, t0, map[string]any{keyMissionID: id, "handle": map[string]string{testKeyRexBlock: "b"}})
		mustApplyMission(t, m, activity.EventMissionStateChanged, id, since, activity.MissionStateChangedData{MissionID: id, State: activity.ActivityAwaitingPermission, Tool: "Bash", Since: since})

		if withEnd {
			mustApplyMission(t, m, mission.EventMissionFinished, id, t0.Add(2*time.Second), map[string]any{keyMissionID: id, "exit_code": 0})
		}

		return m
	}

	assertInboxAt(t, replay(false), id, "after replay", &since)
	assertInboxAt(t, replay(true), id, "after finish", nil)
}

func TestMissions_ReopenTransitionsTerminalBackToRunningAndIndexesSession(t *testing.T) {
	t.Parallel()

	m := mission.NewMissions()
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, mission.EventMissionQueued, "M1", t0, mission.MissionQueuedData{
		MissionID: "M1", Project: testProject, Profile: activity.AgentClaude, RuntimeKind: rex.RuntimeKindRex,
	})
	mustApplyMission(t, m, mission.EventMissionRunning, "M1", t0.Add(time.Second), mission.MissionRunningData{
		MissionID: "M1", RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{testKeyRexSession: "session:1", testKeyRexBlock: "block:1"},
	})
	mustApplyMission(t, m, activity.EventMissionStateChanged, "M1", t0.Add(2*time.Second), activity.MissionStateChangedData{
		MissionID: "M1", State: activity.ActivityWorking, AgentSessionID: "claude-sess-42", Since: t0.Add(2 * time.Second),
	})
	mustApplyMission(t, m, mission.EventMissionFinished, "M1", t0.Add(3*time.Second), mission.MissionFinishedData{
		MissionID: "M1", ExitCode: 0,
	})

	if m.ActiveCount() != 0 {
		t.Fatalf("ActiveCount after finish = %d, want 0", m.ActiveCount())
	}

	found, ok := m.FindByAgentSession(activity.AgentClaude, "claude-sess-42")
	if !ok || found.MissionID != "M1" || found.Status != mission.MissionStatusFinished {
		t.Fatalf("FindByAgentSession = (%+v, %v), want finished M1", found, ok)
	}

	mustApplyMission(t, m, mission.EventMissionReopened, "M1", t0.Add(4*time.Second), mission.MissionReopenedData{
		MissionID:      "M1",
		RuntimeKind:    rex.RuntimeKindRex,
		Handle:         map[string]string{testKeyRexSession: "session:2", testKeyRexBlock: "block:2"},
		AgentSessionID: "claude-sess-42",
		Model:          testModelOpus,
		Reason:         "resumed by owner",
	})

	assertReopenedMission(t, m)
}

// A mission stopped in the queue starts with its first reopen, and no later one moves
// that start: the hook of its agent may be written down before the hub's own word.
func TestMissions_FirstReopenOfOneThatNeverStarted(t *testing.T) {
	t.Parallel()

	m := mission.NewMissions()
	t0 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	reopened := func(sec int, commit string, dirty int) {
		mustApplyMission(t, m, mission.EventMissionReopened, "M1", t0.Add(time.Duration(sec)*time.Second), mission.MissionReopenedData{
			MissionID: "M1", StartCommit: commit, StartDirty: dirty,
		})
	}

	mustApplyMission(t, m, mission.EventMissionQueued, "M1", t0, mission.MissionQueuedData{MissionID: "M1", Project: testProject})
	mustApplyMission(t, m, mission.EventMissionStopped, "M1", t0.Add(time.Second), mission.MissionStoppedData{MissionID: "M1"})
	reopened(10, "", 0)
	reopened(11, "one", 2)
	reopened(20, "two", 0)

	got, _ := m.Get("M1")
	if got.StartedAt == nil || !got.StartedAt.Equal(t0.Add(10*time.Second)) || got.StartCommit != "one" || got.StartDirty != 2 {
		t.Errorf("start = %v at %q with %d, want the first reopen, at one with 2", got.StartedAt, got.StartCommit, got.StartDirty)
	}
}

// assertReopenedMission checks that M1 is running again with its exit, finish
// time and reason cleared and the new handle and model in place.
func assertReopenedMission(t *testing.T, m *mission.Missions) {
	t.Helper()

	got, ok := m.Get("M1")
	if !ok || got.Status != mission.MissionStatusRunning || got.ExitCode != nil || got.FinishedAt != nil || got.Reason != "" {
		t.Fatalf("after reopen = (%+v, %v), want running with cleared exit/finished/reason", got, ok)
	}

	if got.Handle[testKeyRexBlock] != "block:2" || got.Model != testModelOpus || m.ActiveCount() != 1 || m.RunningCount() != 1 {
		t.Fatalf("reopened handle/model/counts unexpected: %+v active=%d running=%d", got, m.ActiveCount(), m.RunningCount())
	}
}

// INK-19 §8 step 1: a branch belongs to the machine of the hub's last launch on
// it; a mission the hub only knows from a machine's list was not launched here.
func TestMissions_RemembersTheHubsLaunches(t *testing.T) {
	t.Parallel()

	m := mission.NewMissions()
	t0 := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	queued := func(id, host, spec string, _ time.Time) mission.MissionQueuedData {
		return mission.MissionQueuedData{MissionID: id, Project: testProject, SpecID: spec, Host: host, Origin: "panel", RuntimeKind: runtime.RuntimeKindHost}
	}

	mustApplyMission(t, m, mission.EventMissionQueued, "M1", t0, queued("M1", "vps-1", "INK-30", t0))
	mustApplyMission(t, m, mission.EventMissionQueued, "M2", t0.Add(time.Second), queued("M2", "vps-2", "INK-30", t0))
	mustApplyMission(t, m, mission.EventMissionQueued, "M3", t0.Add(2*time.Second), queued("M3", "vps-1", "", t0))

	// Listed by vps-1 after a restore: not a launch of the hub.
	listed := mission.DecideHostList("vps-1", nil, m.Get, []mission.HostListed{{MissionID: "M4", Status: mission.MissionStatusRunning, Granted: true, Queued: queued("M4", "", "INK-30", t0)}}, nil)
	if len(listed) != 1 || listed[0].Register == nil || !listed[0].Register.Listed {
		t.Fatalf("listed: %+v", listed)
	}

	mustApplyMission(t, m, mission.EventMissionQueued, "M4", t0.Add(3*time.Second), *listed[0].Register)

	if got := m.LastLaunch(testProject, "agentink/INK-30"); got != "vps-2" {
		t.Fatalf("INK-30 is on %q", got)
	}

	if got := m.LastLaunch(testProject, "agentink/M3"); got != "vps-1" {
		t.Fatalf("M3 is on %q", got)
	}

	if got := m.LastLaunch(testProject, "agentink/INK-31"); got != "" {
		t.Fatalf("INK-31 is on %q", got)
	}

	if !m.LaunchedHere("M1") || m.LaunchedHere("M4") || m.LaunchedHere("M9") {
		t.Fatal("launched here")
	}
}
