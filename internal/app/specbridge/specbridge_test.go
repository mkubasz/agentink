package specbridge_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/app/specbridge"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testBridgeProject  = "demo"
	testBridgeProfile  = "agy"
	testBridgeSpecPrio = "INK-99"
)

func applyMission(t *testing.T, ms *mission.Missions, id, eventType string, at time.Time, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	if err := ms.Apply(eventlog.Envelope{
		ID: eventlog.NewID(at), Type: eventType, At: at,
		Project: testBridgeProject, Subject: "mission/" + id, Rev: 1, Data: raw,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMissions_OverlayPriorityAndActiveLimitIndependence(t *testing.T) {
	t.Parallel()

	ms := mission.NewMissions()
	qs := inboxdomain.NewQuestions()
	now := time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour)

	seedLimitIndependence(t, ms, now, future)

	bridge := specbridge.Missions{Missions: ms, Qs: qs, Now: func() time.Time { return now }}

	ov := bridge.OverlayFor(testBridgeProject, "INK-73")
	if ov == nil || ov.MissionID != "M-OLD-SCHED" || ov.State != "scheduled" || !ov.Prepared || ov.NotBefore == nil || !ov.NotBefore.Equal(future) {
		t.Fatalf("INK-73 overlay = %+v, want mission=M-OLD-SCHED state=scheduled prepared=true", ov)
	}

	assertOverlayPriorityLadder(t, ms, qs, bridge, now, future)
}

func seedLimitIndependence(t *testing.T, ms *mission.Missions, now, future time.Time) {
	t.Helper()

	applyMission(t, ms, "M-OLD-SCHED", mission.EventMissionQueued, now.Add(-10*time.Hour), mission.QueuedData{
		MissionID: "M-OLD-SCHED", Project: testBridgeProject, SpecID: "INK-73", Profile: testBridgeProfile,
		NotBefore: &future, PreClarify: true, Restorable: true,
	})
	applyMission(t, ms, "M-OLD-SCHED", mission.EventMissionPrepFinished, now.Add(-9*time.Hour), mission.PrepFinishedData{
		MissionID: "M-OLD-SCHED", RoundID: "prep-1", QuestionIDs: nil,
	})

	for i := range 550 {
		id := fmt.Sprintf("M-TERM-%03d", i)
		at := now.Add(-time.Duration(550-i) * time.Second)
		applyMission(t, ms, id, mission.EventMissionQueued, at, mission.QueuedData{
			MissionID: id, Project: testBridgeProject, Profile: testBridgeProfile,
		})
		applyMission(t, ms, id, mission.EventMissionFinished, at.Add(time.Millisecond), mission.FinishedData{
			MissionID: id, ExitCode: 0,
		})
	}
}

func assertOverlayPriorityLadder(t *testing.T, ms *mission.Missions, qs *inboxdomain.Questions, bridge specbridge.Missions, now, future time.Time) {
	t.Helper()

	wantState := func(want string, wantPrepared bool) {
		t.Helper()

		got := bridge.OverlayFor(testBridgeProject, testBridgeSpecPrio)
		if got == nil || got.State != want || got.Prepared != wantPrepared {
			t.Fatalf("overlay = %+v, want state=%q prepared=%v", got, want, wantPrepared)
		}
	}

	applyMission(t, ms, "M-FAIL-PARENT", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-FAIL-PARENT", Project: testBridgeProject, Profile: testBridgeProfile})
	applyMission(t, ms, "M-FAIL-PARENT", mission.EventMissionFailed, now, mission.FailedData{MissionID: "M-FAIL-PARENT", Reason: "boom"})

	applyMission(t, ms, "M-P-QUEUED", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-QUEUED", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile})
	wantState("queued", false)

	applyMission(t, ms, "M-P-SCHED", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-SCHED", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile, NotBefore: &future})
	wantState("scheduled", false)

	applyMission(t, ms, "M-P-PFAIL", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-PFAIL", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile, PreClarify: true})
	applyMission(t, ms, "M-P-PFAIL", mission.EventMissionPrepFailed, now, mission.PrepFailedData{MissionID: "M-P-PFAIL", Reason: "bad json"})
	wantState("prep_failed", false)

	applyMission(t, ms, "M-P-DEPBLK", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-DEPBLK", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile, DependsOn: []string{"M-FAIL-PARENT"}})
	wantState("dependency_blocked", false)

	applyMission(t, ms, "M-P-PREPQS", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-PREPQS", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile, PreClarify: true})
	applyMission(t, ms, "M-P-PREPQS", mission.EventMissionPrepFinished, now, mission.PrepFinishedData{MissionID: "M-P-PREPQS", RoundID: "r1", QuestionIDs: []string{"Q-OPEN-1"}})

	qRaw, _ := json.Marshal(inboxdomain.Asked{
		Question: json.RawMessage(`{"kind":"escalation","title":"Clarify?","mission_id":"M-P-PREPQS","spec_id":"INK-99","round_id":"r1","agent":{"orchestrator":"none"}}`),
	})
	if err := qs.Apply(eventlog.Envelope{
		ID: eventlog.NewID(now), Type: inboxdomain.EventAsked, At: now,
		Project: testBridgeProject, Subject: "question/Q-OPEN-1", Rev: 1, Data: qRaw,
	}); err != nil {
		t.Fatal(err)
	}

	wantState("prep_questions", false)

	applyMission(t, ms, "M-P-PREPING", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-PREPING", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile, PreClarify: true})
	applyMission(t, ms, "M-P-PREPING", mission.EventMissionPrepStarted, now, mission.PrepStartedData{MissionID: "M-P-PREPING", RoundID: "r2"})
	wantState("pre_clarifying", false)

	applyMission(t, ms, "M-P-RUN", mission.EventMissionQueued, now, mission.QueuedData{MissionID: "M-P-RUN", Project: testBridgeProject, SpecID: testBridgeSpecPrio, Profile: testBridgeProfile})
	applyMission(t, ms, "M-P-RUN", mission.EventMissionRunning, now, mission.RunningData{MissionID: "M-P-RUN", RuntimeKind: "rex"})
	wantState("running", false)
}
