package dispatchmission

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const testClaimProject = "demo"

type stubProjects struct{ proj api.Project }

func (s stubProjects) Get(slug string) (api.Project, error) {
	if slug == s.proj.Slug {
		return s.proj, nil
	}

	return api.Project{}, errors.New("not found")
}

func (s stubProjects) List() []api.Project { return []api.Project{s.proj} }

type stubPrepQuestions struct{ withdrawn []string }

func (s *stubPrepQuestions) Ask(_ context.Context, _ PrepAskRequest) (string, error) { return "", nil }
func (s *stubPrepQuestions) OpenCount(string) int                                    { return 0 }
func (s *stubPrepQuestions) ConfirmedIDs(string) []string                            { return nil }
func (s *stubPrepQuestions) WithdrawRound(_ context.Context, _, roundID string) error {
	s.withdrawn = append(s.withdrawn, roundID)

	return nil
}

type stubPrepRunner struct{}

func (stubPrepRunner) Start(context.Context, mission.QueuedData) error { return nil }
func (stubPrepRunner) Cancel(string)                                   {}
func (stubPrepRunner) Close()                                          {}

func TestRequeue_PostClaimRevalidationBlocksStaleRetryPrep(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("missions", func(_ context.Context, e eventlog.Envelope) error {
		return missions.Apply(e)
	},
		mission.EventMissionQueued,
		mission.EventMissionStopped,
		mission.EventMissionRequeued,
		mission.EventMissionPrepStarted,
		mission.EventMissionPrepFinished,
		mission.EventMissionPrepFailed,
	)

	repo := t.TempDir()
	proj := api.Project{Slug: testClaimProject, Name: "Demo", Path: repo}
	prepQs := &stubPrepQuestions{}

	h := New(Options{
		Bus:           b,
		Projects:      stubProjects{proj: proj},
		Missions:      missions,
		Profiles:      agentprofiles.DefaultProfilesCatalog(),
		EnableLaunch:  true,
		PrepRunner:    stubPrepRunner{},
		PrepQuestions: prepQs,
	})
	defer h.Close()

	// Seed a queued mission whose prep failed.
	order := mission.QueuedData{
		MissionID: "M-STALE", Project: testClaimProject, Cwd: repo, Profile: "claude",
		Prompt: "work", PreClarify: true, Restorable: true,
	}
	rawQ, _ := json.Marshal(order)
	_ = b.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionQueued, At: time.Now().UTC(),
		Project: testClaimProject, Subject: "mission/M-STALE", Rev: 1, Data: rawQ,
	})

	rawFail, _ := json.Marshal(mission.PrepFailedData{MissionID: "M-STALE", RoundID: "prep-old", Reason: "bad"})
	_ = b.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionPrepFailed, At: time.Now().UTC(),
		Project: testClaimProject, Subject: "mission/M-STALE", Rev: 1, Data: rawFail,
	})

	// Deterministically transition M-STALE to a NON-terminal state (prep_running)
	// AFTER the pre-claim read and BEFORE TryEnd so TryEnd succeeds and only the
	// post-claim revalidation inside requeueTarget catches the stale RetryPrep.
	h.beforeClaimHook = func() {
		rawStart, _ := json.Marshal(mission.PrepStartedData{MissionID: "M-STALE", RoundID: "prep-concurrent"})
		_ = b.Publish(t.Context(), eventlog.Envelope{
			ID: eventlog.NewID(time.Now()), Type: mission.EventMissionPrepStarted, At: time.Now().UTC(),
			Project: testClaimProject, Subject: "mission/M-STALE", Rev: 1, Data: rawStart,
		})
	}

	_, err = h.Requeue(t.Context(), "M-STALE", api.RequeueMissionRequest{RetryPrep: true})
	if !errors.Is(err, mission.ErrPrepNotFailed) {
		t.Fatalf("Requeue after concurrent PrepStarted = %v, want ErrPrepNotFailed", err)
	}

	if len(prepQs.withdrawn) != 0 {
		t.Fatalf("WithdrawRound must NOT be called after concurrent PrepStarted, got %v", prepQs.withdrawn)
	}
}

func TestFinalizePromptBudget_NonObservedCompactFallback(t *testing.T) {
	t.Parallel()

	// Exercise composePrompt with a non-observed profile (AgentOf == "") where inline
	// 20 IDs exceed MaxPromptBytes and compact resume fallback must fit.
	ids := make([]string, 20)
	for i := range ids {
		ids[i] = "01MB3000000000000000000001"
	}

	compact := formatPrepRefs("M-NONOBS", ids, 0)
	// Prompt fits with compact fallback, exceeds MaxPromptBytes with full inline IDs.
	prompt := strings.Repeat("x", agentprofiles.MaxPromptBytes-len(compact)-10)
	nonObsProf := agentprofiles.ProfileConfig{ID: "shell", Binary: "/bin/sh"}

	h := New(Options{})
	_, got, _ := h.composePrompt(t.Context(), nonObsProf, "", agentprofiles.MissionProtocolContext{
		ProjectSlug: testClaimProject,
	}, prompt, "M-NONOBS", false, ids)

	if len(got) > agentprofiles.MaxPromptBytes {
		t.Fatalf("non-observed compact fallback len = %d, want <= %d", len(got), agentprofiles.MaxPromptBytes)
	}

	if !strings.Contains(got, "agentink-cli mission resume M-NONOBS") {
		t.Fatalf("non-observed compact fallback missing compact resume pointer:\n%s", got)
	}
}
