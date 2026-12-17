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
	"github.com/mkubasz/agentink/internal/agents/domain"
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
	launches []domain.LaunchRequest
	resolved map[string]domain.LaunchHandle
}

func (*reconnectRuntime) Kind() string { return domain.RuntimeKindRex }
func (*reconnectRuntime) Capabilities() domain.RuntimeCapabilities {
	return domain.RuntimeCapabilities{SupportsFocus: true, SupportsStop: true, SupportsSendInput: true, SupportsResume: true}
}

func (r *reconnectRuntime) Launch(_ context.Context, req domain.LaunchRequest) (domain.LaunchHandle, error) {
	r.launches = append(r.launches, req)

	return domain.LaunchHandle{
		RuntimeKind: domain.RuntimeKindRex,
		Data: map[string]string{
			"rex_session": "session:reopened",
			"rex_window":  "window:reopened",
			"rex_block":   "block:reopened",
		},
	}, nil
}

func (*reconnectRuntime) Inspect(context.Context, domain.LaunchHandle) (domain.InspectResult, error) {
	return domain.InspectResult{State: domain.InspectRunning}, nil
}

func (*reconnectRuntime) Focus(context.Context, domain.LaunchHandle) (domain.FocusResult, error) {
	return domain.FocusResult{Focused: true}, nil
}

func (*reconnectRuntime) SendInput(context.Context, domain.LaunchHandle, string) error { return nil }
func (*reconnectRuntime) Stop(context.Context, domain.LaunchHandle) error              { return nil }

func (r *reconnectRuntime) ResolveBlock(_ context.Context, _, _, blockID string) (domain.LaunchHandle, error) {
	if h, ok := r.resolved[blockID]; ok {
		return h, nil
	}

	return domain.LaunchHandle{}, domain.ErrNoTarget
}

func TestDispatchMission_RegisterAdoptReattachAndReopen(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	projDir := filepath.Join(t.TempDir(), "agentink")
	if err := os.MkdirAll(projDir, 0o750); err != nil {
		t.Fatal(err)
	}

	store, err := eventlog.OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := domain.NewMissions()
	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	rt := &reconnectRuntime{
		resolved: map[string]domain.LaunchHandle{
			"block:ext-1": {
				RuntimeKind: domain.RuntimeKindRex,
				Data:        map[string]string{"rex_session": "session:ext-1", "rex_block": "block:ext-1"},
			},
			"block:ext-2": {
				RuntimeKind: domain.RuntimeKindRex,
				Data:        map[string]string{"rex_session": "session:ext-2", "rex_block": "block:ext-2"},
			},
		},
	}

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	h := dispatchmission.New(dispatchmission.Options{
		Bus:          b,
		Projects:     stubProjects{items: []api.Project{{Slug: "agentink", Path: projDir}}},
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

	// 1. Manually opened claude in Rex registers automatically with matched project and resolved Rex handle.
	reg, err := h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          "claude",
		AgentSessionID: "claude-uuid-1",
		Cwd:            projDir,
		Model:          "opus",
		Event:          api.ActivitySessionStart,
		RexBlock:       "block:ext-1",
	})
	if err != nil {
		t.Fatalf("Register new external session: %v", err)
	}

	if !reg.Created || reg.Project != "agentink" || reg.Mission.Status != domain.MissionStatusRunning || reg.Mission.Handle["rex_session"] != "session:ext-1" {
		t.Fatalf("unexpected register response: %+v", reg)
	}

	// 2. `/clear` SessionEnd does NOT finish the external mission.
	if _, err := act.Handle(t.Context(), recordactivity.Record{
		ID: reg.MissionID,
		Activity: api.MissionActivity{
			At: now.Add(time.Second), MissionID: reg.MissionID, Project: reg.Project,
			Agent: "claude", AgentSessionID: "claude-uuid-1", Kind: api.ActivitySessionEnd, Text: &api.ClippedText{Text: "clear"},
		},
	}); err != nil {
		t.Fatalf("Handle clear session_end: %v", err)
	}

	if cur, _ := missions.Get(reg.MissionID); cur.Status != domain.MissionStatusRunning {
		t.Fatalf("status after /clear = %q, want running", cur.Status)
	}

	// 3. Real SessionEnd finishes the external mission cleanly.
	if _, err := act.Handle(t.Context(), recordactivity.Record{
		ID: reg.MissionID,
		Activity: api.MissionActivity{
			At: now.Add(2 * time.Second), MissionID: reg.MissionID, Project: reg.Project,
			Agent: "claude", AgentSessionID: "claude-uuid-1", Kind: api.ActivitySessionEnd, Text: &api.ClippedText{Text: "prompt_input_exit"},
		},
	}); err != nil {
		t.Fatalf("Handle real session_end: %v", err)
	}

	if cur, _ := missions.Get(reg.MissionID); cur.Status != domain.MissionStatusFinished {
		t.Fatalf("status after exit = %q, want finished", cur.Status)
	}

	// 4. Stale PostToolUse must NOT resurrect a finished mission.
	stale, err := h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          "claude",
		AgentSessionID: "claude-uuid-1",
		Event:          api.ActivityToolEnd,
	})
	if err != nil || stale.Reopened || stale.Mission.Status != domain.MissionStatusFinished {
		t.Fatalf("stale hook should not reopen: %+v err=%v", stale, err)
	}

	// 5. Reopening claude with the same session_id on SessionStart reattaches the same mission with its new Rex block.
	reattached, err := h.Register(t.Context(), api.RegisterMissionRequest{
		Agent:          "claude",
		AgentSessionID: "claude-uuid-1",
		Cwd:            projDir,
		Event:          api.ActivitySessionStart,
		RexBlock:       "block:ext-2",
	})
	if err != nil {
		t.Fatalf("Register reattach: %v", err)
	}

	if !reattached.Reopened || reattached.MissionID != reg.MissionID || reattached.Mission.Status != domain.MissionStatusRunning || reattached.Mission.Handle["rex_block"] != "block:ext-2" {
		t.Fatalf("unexpected reattach response: %+v", reattached)
	}

	// 6. Stop mission, then Reopen from UI/CLI launches with --resume <agent_session_id> and returns it to running.
	if _, err := h.Stop(t.Context(), reg.MissionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	reopened, err := h.Reopen(t.Context(), reg.MissionID, api.ReopenMissionRequest{})
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	if reopened.Status != domain.MissionStatusRunning || reopened.Handle["rex_block"] != "block:reopened" {
		t.Fatalf("reopened view = %+v", reopened)
	}

	if len(rt.launches) != 1 || !slices.Contains(rt.launches[0].Command, "--resume") || !slices.Contains(rt.launches[0].Command, "claude-uuid-1") {
		t.Fatalf("reopen argv = %+v, want --resume claude-uuid-1", rt.launches)
	}
}
