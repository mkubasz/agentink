package dispatchmission_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testToolRunCommand = "run_command"
	testCallOne        = "call-1"
	testCallTwo        = "call-2"
)

func applyMissionStateForTest(t *testing.T, missions *mission.Missions, d activity.MissionStateChangedData) {
	t.Helper()

	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}

	if err := missions.Apply(eventlog.Envelope{
		Type:    activity.EventMissionStateChanged,
		Subject: "mission/" + d.MissionID,
		Data:    data,
	}); err != nil {
		t.Fatal(err)
	}
}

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

	applyMissionStateForTest(t, missions, activity.MissionStateChangedData{
		MissionID: agy.MissionID, State: activity.ActivityAwaitingPermission, Tool: testToolRunCommand,
		SubagentID: "s1", Since: time.Date(2026, 12, 21, 11, 50, 39, 0, time.UTC),
	})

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

// Tool-backed permissions (with ToolCallID) stay recoverable across parallel
// calls and premature SendInput clicks until PostToolUse confirms completion.
func TestDispatchMission_SendInputToolBackedPermissionStaysRecoverableAndRotates(t *testing.T) {
	t.Parallel()

	var missions *mission.Missions

	now := time.Date(2026, 12, 25, 15, 31, 45, 0, time.UTC)

	h, rt, _ := setupDispatchWith(t, true, 4, func(o *dispatchmission.Options) {
		missions = o.Missions
		missions.UseProfiles(profiles.DefaultProfilesCatalog())

		o.Now = func() time.Time { return now }
	})
	mux := newGlobalMissionMux(h)

	agy := launchGlobalMissionForTest(t, mux, `{"prompt":"spec UB-52","profile":"agy","idempotency_key":"wk-parallel"}`)
	t1 := time.Date(2026, 12, 25, 15, 31, 32, 108_000_000, time.UTC)
	t2 := time.Date(2026, 12, 25, 15, 31, 32, 126_000_000, time.UTC)

	applyMissionStateForTest(t, missions, activity.MissionStateChangedData{
		MissionID:  agy.MissionID,
		State:      activity.ActivityAwaitingPermission,
		Tool:       testToolRunCommand,
		Detail:     "agentink-cli spec move UB-52 researcher",
		ToolCallID: testCallOne,
		PendingPermissions: []api.PendingPermission{
			{Tool: testToolRunCommand, Detail: "agentink-cli spec move UB-52 researcher", ToolCallID: testCallOne, Since: t1},
			{Tool: testToolRunCommand, Detail: "flow.sh && move_card Researcher", ToolCallID: testCallTwo, Since: t2},
		},
		Since: t1,
	})

	path := "/v1/missions/" + agy.MissionID + "/input"

	if rec := postMissionJSON(mux, path, `{"key":"1"}`); rec.Code != http.StatusOK || rt.lastSentKey != "1" {
		t.Fatalf("first key 1 code=%d sent=%q body=%s", rec.Code, rt.lastSentKey, rec.Body.String())
	}

	assertPermissionWait(t, missions, agy.MissionID, testCallTwo, 2, t2.Add(mission.AgyCommandPermissionDelay))

	// Simulate call-1 finishing via PostToolUse; only call-2 remains.
	applyMissionStateForTest(t, missions, activity.MissionStateChangedData{
		MissionID:          agy.MissionID,
		State:              activity.ActivityAwaitingPermission,
		Tool:               testToolRunCommand,
		Detail:             "flow.sh && move_card Researcher",
		ToolCallID:         testCallTwo,
		PendingPermissions: []api.PendingPermission{{Tool: testToolRunCommand, Detail: "flow.sh && move_card Researcher", ToolCallID: testCallTwo, Since: t2}},
		Since:              t2,
	})

	if rec := postMissionJSON(mux, path, `{"key":"1"}`); rec.Code != http.StatusOK {
		t.Fatalf("second key 1 code=%d body=%s", rec.Code, rec.Body.String())
	}

	m := assertPermissionWait(t, missions, agy.MissionID, testCallTwo, 1, now.Add(mission.PermissionAnswerCooldown))
	if m.PendingPermissions[0].LastKeySent != "1" || len(m.WaitKeys) == 0 {
		t.Fatalf("after single click: pending=%+v waitKeys=%+v", m.PendingPermissions, m.WaitKeys)
	}
}

func assertPermissionWait(t *testing.T, missions *mission.Missions, missionID, wantCall string, wantLen int, wantInbox time.Time) api.MissionView {
	t.Helper()

	m, ok := missions.Get(missionID)
	if !ok || m.ActivityState != activity.ActivityAwaitingPermission || m.ActivityToolCallID != wantCall || len(m.PendingPermissions) != wantLen {
		t.Fatalf("mission state = (%+v, %v), want awaiting_permission call=%q len=%d", m, ok, wantCall, wantLen)
	}

	if m.InboxAt == nil || !m.InboxAt.Equal(wantInbox) {
		t.Fatalf("InboxAt = %v, want %v", m.InboxAt, wantInbox)
	}

	return m
}

type latchRuntime struct {
	*fakeRuntime

	inSendKey      chan struct{}
	releaseSendKey chan struct{}
}

func (l *latchRuntime) SendKey(ctx context.Context, h runtime.LaunchHandle, key string) error {
	if err := l.fakeRuntime.SendKey(ctx, h, key); err != nil {
		return err
	}

	if l.inSendKey != nil {
		close(l.inSendKey)
	}

	if l.releaseSendKey != nil {
		<-l.releaseSendKey
	}

	return nil
}

type sendInputRaceHarness struct {
	h          *dispatchmission.Handler
	recHandler *recordactivity.Handler
	missions   *mission.Missions
	lrt        *latchRuntime
	m          api.MissionView
	t0         time.Time
}

func newSendInputRaceHarness(t *testing.T) sendInputRaceHarness {
	t.Helper()

	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	var (
		missions *mission.Missions
		evBus    *bus.Bus
	)

	lrt := &latchRuntime{
		fakeRuntime:    &fakeRuntime{},
		inSendKey:      make(chan struct{}),
		releaseSendKey: make(chan struct{}),
	}

	h, _, _ := setupDispatchWith(t, true, 4, func(o *dispatchmission.Options) {
		missions = o.Missions
		missions.UseProfiles(profiles.DefaultProfilesCatalog())

		o.Runtime = lrt
		o.Now = func() time.Time { return t0.Add(10 * time.Second) }

		if b, ok := o.Bus.(*bus.Bus); ok {
			evBus = b
		}
	})

	recHandler := recordactivity.New(activitylog.New(t.TempDir()), recordactivity.Options{
		Bus:      evBus,
		Missions: missions,
		Now:      func() time.Time { return t0.Add(5 * time.Second) },
	})

	m := launchGlobalMissionForTest(t, newGlobalMissionMux(h), `{"prompt":"race test","profile":"agy","idempotency_key":"wk-race"}`)

	return sendInputRaceHarness{h: h, recHandler: recHandler, missions: missions, lrt: lrt, m: m, t0: t0}
}

func (rh sendInputRaceHarness) record(t *testing.T, act api.MissionActivity) {
	t.Helper()

	act.MissionID = rh.m.MissionID
	if _, err := rh.recHandler.Handle(t.Context(), recordactivity.Record{ID: rh.m.MissionID, Activity: act}); err != nil {
		t.Fatal(err)
	}
}

func (rh sendInputRaceHarness) startSendKeyOne(t *testing.T) <-chan error {
	t.Helper()

	errCh := make(chan error, 1)

	go func() {
		_, err := rh.h.SendInput(t.Context(), rh.m.MissionID, api.SendMissionInputRequest{Key: "1"})
		errCh <- err
	}()

	<-rh.lrt.inSendKey

	return errCh
}

// SendInput and recordactivity.publishState share the per-mission LockState
// mutex and re-read current state inside the lock: a concurrent PostToolUse
// finishing call-1 while SendKey runs is never resurrected, and a concurrent
// parallel PreToolUse (call-2) arriving while SendKey runs is never lost.
func TestSendInput_SerializesWithRecordActivity(t *testing.T) {
	t.Parallel()

	t.Run("PostToolUse during SendKey is never resurrected", func(t *testing.T) {
		t.Parallel()

		rh := newSendInputRaceHarness(t)
		rh.record(t, api.MissionActivity{
			At: rh.t0.Add(time.Second), Agent: activity.AgentAgy, Kind: api.ActivityToolStart,
			Tool: testToolRunCommand, ToolCallID: testCallOne,
			Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"echo 1"}`},
		})

		errCh := rh.startSendKeyOne(t)

		// While SendKey is paused in flight, PostToolUse finishes call-1.
		rh.record(t, api.MissionActivity{
			At: rh.t0.Add(2 * time.Second), Agent: activity.AgentAgy, Kind: api.ActivityToolEnd,
			Tool: testToolRunCommand, ToolCallID: testCallOne,
		})

		close(rh.lrt.releaseSendKey)

		if err := <-errCh; err != nil {
			t.Fatalf("SendInput: %v", err)
		}

		got, _ := rh.missions.Get(rh.m.MissionID)
		if got.ActivityState != activity.ActivityWorking || len(got.PendingPermissions) != 0 {
			t.Fatalf("after PostToolUse during SendKey: state=%q pending=%+v, want working with 0 pending", got.ActivityState, got.PendingPermissions)
		}
	})

	t.Run("parallel PreToolUse during SendKey is never lost", func(t *testing.T) {
		t.Parallel()

		rh := newSendInputRaceHarness(t)
		rh.record(t, api.MissionActivity{
			At: rh.t0.Add(time.Second), Agent: activity.AgentAgy, Kind: api.ActivityToolStart,
			Tool: testToolRunCommand, ToolCallID: testCallOne,
			Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"echo 1"}`},
		})

		errCh := rh.startSendKeyOne(t)

		// While SendKey is paused, call-2 arrives concurrently.
		rh.record(t, api.MissionActivity{
			At: rh.t0.Add(2 * time.Second), Agent: activity.AgentAgy, Kind: api.ActivityToolStart,
			Tool: testToolRunCommand, ToolCallID: testCallTwo,
			Input: &api.ClippedText{Text: `{"BypassSandbox":true,"CommandLine":"echo 2"}`},
		})

		close(rh.lrt.releaseSendKey)

		if err := <-errCh; err != nil {
			t.Fatalf("SendInput: %v", err)
		}

		got, _ := rh.missions.Get(rh.m.MissionID)
		if got.ActivityState != activity.ActivityAwaitingPermission || len(got.PendingPermissions) != 2 {
			t.Fatalf("state=%q pending=%+v, want awaiting_permission with 2 pending", got.ActivityState, got.PendingPermissions)
		}

		if got.PendingPermissions[0].ToolCallID != testCallTwo || got.PendingPermissions[1].ToolCallID != testCallOne || got.PendingPermissions[1].LastKeySent != "1" {
			t.Fatalf("queue order/metadata lost concurrent call-2: %+v", got.PendingPermissions)
		}
	})
}
