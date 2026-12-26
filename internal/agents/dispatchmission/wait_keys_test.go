package dispatchmission_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The keys an agent's wait takes come from its profile: agy's ctrl+k approves
// a subagent's command, while a digit lands in the prompt box and the mission
// still waits (INK-23, 2026-12-21: working at 11:50:42 while agy still asked).
func TestDispatchMission_SendInputUsesProfileWaitKeys(t *testing.T) {
	t.Parallel()

	var missions *mission.Missions

	h, rt, _ := setupDispatchWith(t, true, 4, func(o *dispatchmission.Options) {
		missions = o.Missions
		missions.UseProfiles(profiles.DefaultProfilesCatalog())
	})
	mux := newGlobalMissionMux(h)

	agy := launchGlobalMissionForTest(t, mux, `{"prompt":"spec","profile":"agy","idempotency_key":"wk-agy"}`)
	pi := launchGlobalMissionForTest(t, mux, `{"prompt":"spec","profile":"pi","idempotency_key":"wk-pi"}`)

	data, _ := json.Marshal(activity.MissionStateChangedData{
		MissionID: agy.MissionID, State: activity.ActivityAwaitingPermission, Tool: "run_command",
		SubagentID: "s1", Since: time.Date(2026, 12, 21, 11, 50, 39, 0, time.UTC),
	})
	if err := missions.Apply(eventlog.Envelope{Type: activity.EventMissionStateChanged, Subject: "mission/" + agy.MissionID, Data: data}); err != nil {
		t.Fatal(err)
	}

	path := "/v1/missions/" + agy.MissionID + "/input"

	if rec := postMissionJSON(mux, path, `{"key":"1"}`); rec.Code != http.StatusOK {
		t.Fatalf("key 1 code=%d body=%s", rec.Code, rec.Body.String())
	}

	if m, _ := missions.Get(agy.MissionID); m.ActivityState != activity.ActivityAwaitingPermission || len(m.WaitKeys) != 2 {
		t.Fatalf("after a digit: state=%q keys=%+v, want still awaiting_permission with ctrl+k/alt+j", m.ActivityState, m.WaitKeys)
	}

	if rec := postMissionJSON(mux, path, `{"key":"ctrl+k"}`); rec.Code != http.StatusOK || rt.lastSentKey != "ctrl+k" {
		t.Fatalf("ctrl+k code=%d sent=%q body=%s", rec.Code, rt.lastSentKey, rec.Body.String())
	}

	if m, _ := missions.Get(agy.MissionID); m.ActivityState != activity.ActivityWorking {
		t.Fatalf("after ctrl+k: state=%q, want working", m.ActivityState)
	}

	if rec := postMissionJSON(mux, "/v1/missions/"+pi.MissionID+"/input", `{"key":"ctrl+k"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("pi ctrl+k code=%d, want 400: its profile names no such key", rec.Code)
	}
}
