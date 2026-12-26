package dispatchmission_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type stubProjects struct {
	items []api.Project
}

func (s stubProjects) Get(slug string) (api.Project, error) {
	for _, p := range s.items {
		if p.Slug == slug {
			return p, nil
		}
	}

	return api.Project{}, dispatchmission.ErrProjectNotFound
}

func (s stubProjects) List() []api.Project {
	return append([]api.Project(nil), s.items...)
}

type reconnectRuntime struct {
	launches []runtime.LaunchRequest
	resolved map[string]runtime.LaunchHandle
}

func (*reconnectRuntime) Kind() string { return rex.RuntimeKindRex }
func (*reconnectRuntime) Capabilities() runtime.RuntimeCapabilities {
	return runtime.RuntimeCapabilities{SupportsFocus: true, SupportsStop: true, SupportsSendInput: true, SupportsResume: true}
}

func (r *reconnectRuntime) Launch(_ context.Context, req runtime.LaunchRequest) (runtime.LaunchHandle, error) {
	r.launches = append(r.launches, req)

	return runtime.LaunchHandle{
		RuntimeKind: rex.RuntimeKindRex,
		Data: map[string]string{
			testKeyRexSession: "session:reopened",
			"rex_window":      "window:reopened",
			testKeyRexBlock:   "block:reopened",
		},
	}, nil
}

func (*reconnectRuntime) Inspect(context.Context, runtime.LaunchHandle) (runtime.InspectResult, error) {
	return runtime.InspectResult{State: runtime.InspectRunning}, nil
}

func (*reconnectRuntime) Focus(context.Context, runtime.LaunchHandle) (runtime.FocusResult, error) {
	return runtime.FocusResult{Focused: true}, nil
}

func (*reconnectRuntime) SendInput(context.Context, runtime.LaunchHandle, string) error { return nil }

func (*reconnectRuntime) Stop(context.Context, runtime.LaunchHandle) error { return nil }

func (r *reconnectRuntime) ResolveBlock(_ context.Context, _, _, blockID string) (runtime.LaunchHandle, error) {
	if h, ok := r.resolved[blockID]; ok {
		return h, nil
	}

	return runtime.LaunchHandle{}, runtime.ErrNoTarget
}

// reconnectFixture wires a dispatch handler and an activity recorder over one
// bus, mission projection and Rex-like runtime.
type reconnectFixture struct {
	h        *dispatchmission.Handler
	act      *recordactivity.Handler
	missions *mission.Missions
	rt       *reconnectRuntime
	projDir  string
	now      time.Time
}

func newReconnectFixture(t *testing.T) *reconnectFixture {
	t.Helper()

	dataDir := t.TempDir()

	projDir := filepath.Join(t.TempDir(), testProjectAgentInk)
	if err := os.MkdirAll(projDir, 0o750); err != nil {
		t.Fatal(err)
	}

	store, err := eventlog.OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	rt := &reconnectRuntime{
		resolved: map[string]runtime.LaunchHandle{
			"block:ext-1": {
				RuntimeKind: rex.RuntimeKindRex,
				Data:        map[string]string{testKeyRexSession: "session:ext-1", testKeyRexBlock: "block:ext-1"},
			},
			testBlockExt2: {
				RuntimeKind: rex.RuntimeKindRex,
				Data:        map[string]string{testKeyRexSession: "session:ext-2", testKeyRexBlock: testBlockExt2},
			},
		},
	}

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	h := dispatchmission.New(dispatchmission.Options{
		Bus:          b,
		Projects:     stubProjects{items: []api.Project{{Slug: testProjectAgentInk, Path: projDir}}},
		Missions:     missions,
		Runtime:      rt,
		EnableLaunch: true,
		DataDir:      dataDir,
		Now:          func() time.Time { return now },
	})

	act := recordactivity.New(activitylog.New(dataDir), recordactivity.Options{
		Bus:      b,
		Missions: missions,
		Now:      func() time.Time { return now },
	})

	return &reconnectFixture{h: h, act: act, missions: missions, rt: rt, projDir: projDir, now: now}
}

// registerExternal covers step 1: a manually opened claude in Rex registers
// automatically with the matched project and the resolved Rex handle.
func (f *reconnectFixture) registerExternal(t *testing.T) api.RegisterMissionResponse {
	t.Helper()

	reg, err := f.h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          testProfileClaude,
		AgentSessionID: testClaudeSessionID,
		Cwd:            f.projDir,
		Model:          "opus",
		Event:          api.ActivitySessionStart,
		RexBlock:       "block:ext-1",
	})
	if err != nil {
		t.Fatalf("Register new external session: %v", err)
	}

	if !reg.Created || reg.Project != testProjectAgentInk || reg.Mission.Status != mission.MissionStatusRunning || reg.Mission.Handle[testKeyRexSession] != "session:ext-1" {
		t.Fatalf("unexpected register response: %+v", reg)
	}

	return reg
}

// endSession records a SessionEnd with text and checks the mission's status
// afterwards; kind names the kind of end in the failure messages.
func (f *reconnectFixture) endSession(t *testing.T, reg api.RegisterMissionResponse, kind string, after time.Duration, text, afterLabel, wantStatus string) {
	t.Helper()

	if _, err := f.act.Handle(t.Context(), recordactivity.Record{
		ID: reg.MissionID,
		Activity: api.MissionActivity{
			At: f.now.Add(after), MissionID: reg.MissionID, Project: reg.Project,
			Agent: testProfileClaude, AgentSessionID: testClaudeSessionID, Kind: api.ActivitySessionEnd, Text: &api.ClippedText{Text: text},
		},
	}); err != nil {
		t.Fatalf("Handle %s session_end: %v", kind, err)
	}

	if cur, _ := f.missions.Get(reg.MissionID); cur.Status != wantStatus {
		t.Fatalf("status after %s = %q, want %s", afterLabel, cur.Status, wantStatus)
	}
}

// reattach covers step 5: reopening claude with the same session id on
// SessionStart reattaches the same mission with its new Rex block.
func (f *reconnectFixture) reattach(t *testing.T, reg api.RegisterMissionResponse) {
	t.Helper()

	reattached, err := f.h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          testProfileClaude,
		AgentSessionID: testClaudeSessionID,
		Cwd:            f.projDir,
		Event:          api.ActivitySessionStart,
		RexBlock:       testBlockExt2,
	})
	if err != nil {
		t.Fatalf("Register reattach: %v", err)
	}

	if !reattached.Reopened || reattached.MissionID != reg.MissionID || reattached.Mission.Status != mission.MissionStatusRunning || reattached.Mission.Handle[testKeyRexBlock] != testBlockExt2 {
		t.Fatalf("unexpected reattach response: %+v", reattached)
	}
}

// stopAndReopen covers step 6: after Stop, Reopen launches with
// --resume <agent_session_id> and returns the mission to running.
func (f *reconnectFixture) stopAndReopen(t *testing.T, reg api.RegisterMissionResponse) {
	t.Helper()

	if _, err := f.h.Stop(t.Context(), reg.MissionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	reopened, err := f.h.Reopen(t.Context(), reg.MissionID, api.ReopenMissionRequest{})
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	if reopened.Status != mission.MissionStatusRunning || reopened.Handle[testKeyRexBlock] != "block:reopened" {
		t.Fatalf("reopened view = %+v", reopened)
	}

	if len(f.rt.launches) != 1 || !slices.Contains(f.rt.launches[0].Command, "--resume") || !slices.Contains(f.rt.launches[0].Command, testClaudeSessionID) {
		t.Fatalf("reopen argv = %+v, want --resume claude-uuid-1", f.rt.launches)
	}
}

func TestDispatchMission_RegisterAdoptReattachAndReopen(t *testing.T) {
	t.Parallel()

	f := newReconnectFixture(t)

	reg := f.registerExternal(t)

	// 2. `/clear` SessionEnd does NOT finish the external mission.
	f.endSession(t, reg, "clear", time.Second, "clear", "/clear", mission.MissionStatusRunning)

	// 3. Real SessionEnd finishes the external mission cleanly.
	f.endSession(t, reg, "real", 2*time.Second, "prompt_input_exit", "exit", mission.MissionStatusFinished)

	// 4. Stale PostToolUse must NOT resurrect a finished mission.
	stale, err := f.h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          testProfileClaude,
		AgentSessionID: testClaudeSessionID,
		Event:          api.ActivityToolEnd,
	})
	if err != nil || stale.Reopened || stale.Mission.Status != mission.MissionStatusFinished {
		t.Fatalf("stale hook should not reopen: %+v err=%v", stale, err)
	}

	f.reattach(t, reg)
	f.stopAndReopen(t, reg)
}
