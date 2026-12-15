package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject    = "agentink"
	testProfileAgy = "agy"
)

func mustApplyMission(t *testing.T, m *domain.Missions, evType, id string, at time.Time, payload any) {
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

	m := domain.NewMissions()
	t0 := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)

	mustApplyMission(t, m, domain.EventMissionQueued, "M1", t0, domain.MissionQueuedData{
		MissionID: "M1", Project: testProject, Profile: testProfileAgy, RuntimeKind: domain.RuntimeKindRex, IdempotencyKey: "k1",
	})
	mustApplyMission(t, m, domain.EventMissionLaunching, "M1", t0.Add(time.Second), domain.MissionLaunchingData{MissionID: "M1", RuntimeKind: domain.RuntimeKindRex})
	mustApplyMission(t, m, domain.EventMissionRunning, "M1", t0.Add(2*time.Second), domain.MissionRunningData{
		MissionID: "M1", RuntimeKind: domain.RuntimeKindRex, Handle: map[string]string{"rex_session": "session:1", "rex_block": "block:1"},
	})

	if m.ActiveCount() != 1 {
		t.Fatalf("ActiveCount = %d, want 1", m.ActiveCount())
	}

	if dup, ok := m.FindByIdempotencyKey(testProject, "k1"); !ok || dup.MissionID != "M1" {
		t.Fatalf("FindByIdempotencyKey k1 = (%+v, %v)", dup, ok)
	}

	// Stop transitions M1 to sticky terminal state.
	mustApplyMission(t, m, domain.EventMissionStopped, "M1", t0.Add(3*time.Second), domain.MissionStoppedData{MissionID: "M1", Reason: "owner stop"})

	// Late MissionFinished / MissionRunning must NOT overwrite sticky stopped state.
	mustApplyMission(t, m, domain.EventMissionFinished, "M1", t0.Add(4*time.Second), domain.MissionFinishedData{MissionID: "M1", ExitCode: 0})
	mustApplyMission(t, m, domain.EventMissionRunning, "M1", t0.Add(5*time.Second), domain.MissionRunningData{MissionID: "M1", RuntimeKind: domain.RuntimeKindRex})

	got, ok := m.Get("M1")
	if !ok || got.Status != domain.MissionStatusStopped || got.ExitCode != nil || got.FinishedAt == nil {
		t.Fatalf("sticky stopped violated: %+v", got)
	}

	if m.ActiveCount() != 0 {
		t.Fatalf("ActiveCount after stop = %d, want 0", m.ActiveCount())
	}

	assertFailedMissionAndOrder(t, m, t0)
}

func assertFailedMissionAndOrder(t *testing.T, m *domain.Missions, t0 time.Time) {
	t.Helper()

	// Failed mission is excluded from FindByIdempotencyKey so retries can proceed.
	mustApplyMission(t, m, domain.EventMissionQueued, "M2", t0.Add(10*time.Second), domain.MissionQueuedData{
		MissionID: "M2", Project: testProject, Profile: testProfileAgy, RuntimeKind: domain.RuntimeKindRex, IdempotencyKey: "k2",
	})
	mustApplyMission(t, m, domain.EventMissionFailed, "M2", t0.Add(11*time.Second), domain.MissionFailedData{MissionID: "M2", Reason: "rex offline"})

	if _, ok := m.FindByIdempotencyKey(testProject, "k2"); ok {
		t.Fatal("failed mission should not satisfy FindByIdempotencyKey")
	}

	list := m.List(domain.MissionFilter{Project: testProject})
	if len(list) != 2 || list[0].MissionID != "M2" || list[1].MissionID != "M1" {
		t.Fatalf("List order = %+v", list)
	}
}
