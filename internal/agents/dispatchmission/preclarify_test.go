package dispatchmission_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type fakePrepQuestions struct {
	mu           sync.Mutex
	openByM      map[string]int
	confirmedByM map[string][]string
	withdrawn    []string
}

func newFakePrepQuestions() *fakePrepQuestions {
	return &fakePrepQuestions{
		openByM:      map[string]int{},
		confirmedByM: map[string][]string{},
	}
}

func (f *fakePrepQuestions) Ask(_ context.Context, _ dispatchmission.PrepAskRequest) (string, error) {
	return "Q-1", nil
}

func (f *fakePrepQuestions) OpenCount(missionID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.openByM[missionID]
}

func (f *fakePrepQuestions) ConfirmedIDs(missionID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := make([]string, len(f.confirmedByM[missionID]))
	copy(out, f.confirmedByM[missionID])

	return out
}

func (f *fakePrepQuestions) WithdrawRound(_ context.Context, _, roundID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.withdrawn = append(f.withdrawn, roundID)

	return nil
}

type fakePrepRunner struct {
	mu       sync.Mutex
	started  []string
	canceled []string
	onStart  func(order mission.QueuedData)
}

func (f *fakePrepRunner) Start(_ context.Context, order mission.QueuedData) error {
	f.mu.Lock()
	f.started = append(f.started, order.MissionID)
	cb := f.onStart
	f.mu.Unlock()

	if cb != nil {
		cb(order)
	}

	return nil
}

func (f *fakePrepRunner) Cancel(missionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.canceled = append(f.canceled, missionID)
}

func (f *fakePrepRunner) Close() {}

func TestPreClarify_Guardrail13RefsAndPromptBudget(t *testing.T) {
	t.Parallel()

	const secretOwnerAnswerText = "SECRET_OWNER_HANDWRITING_NEVER_IN_PROMPT"

	prepQs := newFakePrepQuestions()
	prepRunner := &fakePrepRunner{}

	f := newFolderHub(t, func(o *dispatchmission.Options) {
		o.PrepRunner = prepRunner
		o.PrepQuestions = prepQs
		o.Modules = func(context.Context, string) agentprofiles.ModuleContext {
			return agentprofiles.ModuleContext{
				Full:  "Modules full:\n" + strings.Repeat("x", 12000),
				Brief: "Modules brief:\n" + strings.Repeat("y", 4000),
			}
		}
	})

	// Launch mission with PreClarify=true.
	m, created, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Prompt:     "implement feature with answers " + strings.Repeat("z", 1000),
		PreClarify: true,
	})
	if err != nil || !created || m.Status != mission.MissionStatusQueued {
		t.Fatalf("Launch = (%+v, %v, %v), want queued", m, created, err)
	}

	if m.WaitsFor == nil || m.WaitsFor.Reason != mission.WaitsForPreClarifying {
		t.Fatalf("waits_for = %+v, want pre_clarifying", m.WaitsFor)
	}

	// Simulate prep finished with 25 questions, initially 2 open.
	ids := make([]string, 25)
	for i := range 25 {
		ids[i] = fmt.Sprintf("Q-%02d", i+1)
	}

	prepQs.mu.Lock()
	prepQs.openByM[m.MissionID] = 2
	prepQs.mu.Unlock()

	pubPrepFinished := func(roundID string, qids []string) {
		raw, _ := json.Marshal(mission.PrepFinishedData{MissionID: m.MissionID, RoundID: roundID, QuestionIDs: qids})
		_ = f.bus.Publish(t.Context(), eventlog.Envelope{
			ID: eventlog.NewID(time.Now()), Type: mission.EventMissionPrepFinished, At: time.Now().UTC(),
			Project: testProjectAgentInk, Subject: "mission/" + m.MissionID, Rev: 1, Data: raw,
		})
	}
	pubPrepFinished("prep-r1", ids)

	// Mission must remain queued with prep_questions while open > 0.
	assertWaits(t, "open prep questions", f.view(t, m.MissionID), mission.WaitsForPrepQuestions, "")

	// Owner answers all 25 questions -> 0 open, 25 confirmed.
	prepQs.mu.Lock()
	prepQs.openByM[m.MissionID] = 0
	prepQs.confirmedByM[m.MissionID] = ids
	prepQs.mu.Unlock()

	// Emit AnswerConfirmed wake event.
	_ = f.bus.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: "AnswerConfirmed", At: time.Now().UTC(),
		Project: testProjectAgentInk, Subject: "question/Q-01", Rev: 1,
		Data: json.RawMessage(`{"answer":"` + secretOwnerAnswerText + `"}`),
	})

	waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusRunning)
	assertGuardrail13Prompt(t, f.rt.lastReq.Command, m.MissionID, secretOwnerAnswerText)
}

func assertGuardrail13Prompt(t *testing.T, cmd []string, missionID, secretText string) {
	t.Helper()

	launchedCmd := strings.Join(cmd, " ")
	if strings.Contains(launchedCmd, secretText) {
		t.Fatalf("Guardrail #13 violated: raw answer text leaked into prompt")
	}

	if !strings.Contains(launchedCmd, "agentink-cli answer <id> --json") {
		t.Fatalf("prompt missing Guardrail #13 answer ref instruction: %s", launchedCmd)
	}

	if !strings.Contains(launchedCmd, "Q-01") || !strings.Contains(launchedCmd, "Q-20") || strings.Contains(launchedCmd, "Q-21") {
		t.Fatalf("prompt inline question ID cap (20) violated")
	}

	if !strings.Contains(launchedCmd, "agentink-cli mission resume "+missionID) {
		t.Fatalf("prompt missing mission resume fallback for >20 question IDs")
	}

	if lastArg := cmd[len(cmd)-1]; len(lastArg) > agentprofiles.MaxPromptBytes {
		t.Fatalf("launched prompt length %d exceeds MaxPromptBytes (%d)", len(lastArg), agentprofiles.MaxPromptBytes)
	}
}

func TestRestore_DependenciesNotBeforeAndPrepSurviveRestart(t *testing.T) {
	t.Parallel()

	prepQs := newFakePrepQuestions()
	prepRunner := &fakePrepRunner{}

	var nowMu sync.Mutex

	curNow := time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()

		return curNow
	}

	opts := func(o *dispatchmission.Options) {
		o.PrepRunner = prepRunner
		o.PrepQuestions = prepQs
		o.Now = getNow
	}

	f := newFolderHub(t, opts)
	f.maxActive.Store(4)

	// 1. Running parent A.
	mA := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Prompt: "parent A"})

	// 2. Dependent + scheduled mission B.
	notBefore := curNow.Add(30 * time.Minute)

	mB, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Prompt:    "child B",
		DependsOn: []string{mA.MissionID},
		NotBefore: &notBefore,
	})
	if err != nil {
		t.Fatalf("Launch B: %v", err)
	}

	// 3. Mid-prep mission P (emits PrepStarted, interrupted before restart).
	mP, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Prompt:     "prep P",
		PreClarify: true,
	})
	if err != nil {
		t.Fatalf("Launch P: %v", err)
	}

	rawStart, _ := json.Marshal(mission.PrepStartedData{MissionID: mP.MissionID, RoundID: "prep-interrupted"})
	_ = f.bus.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(curNow), Type: mission.EventMissionPrepStarted, At: curNow,
		Project: testProjectAgentInk, Subject: "mission/" + mP.MissionID, Rev: 1, Data: rawStart,
	})

	// Record how many prep starts happened before restart.
	prepRunner.mu.Lock()
	startsBefore := len(prepRunner.started)
	prepRunner.mu.Unlock()

	// Restart the hub.
	f.restart(t, opts)

	// Interrupted mid-prep P MUST transition deterministically to prep_failed and NEVER auto-restart.
	viewP := f.view(t, mP.MissionID)
	if viewP.PrepState != mission.PrepStateFailed || !strings.Contains(viewP.PrepError, "hub restart") {
		t.Fatalf("P after restart = (prep_state=%q, err=%q), want failed with hub restart reason", viewP.PrepState, viewP.PrepError)
	}

	assertWaits(t, "P after restart", viewP, mission.WaitsForPrepFailed, "")

	prepRunner.mu.Lock()
	startsAfter := len(prepRunner.started)
	prepRunner.mu.Unlock()

	if startsAfter != startsBefore {
		t.Fatalf("prep auto-restarted on boot: starts went %d -> %d", startsBefore, startsAfter)
	}

	// RetryPrep withdraws previous failed round and starts a fresh prep run.
	if _, err := f.Requeue(t.Context(), mP.MissionID, api.RequeueMissionRequest{RetryPrep: true}); err != nil {
		t.Fatalf("RetryPrep: %v", err)
	}

	prepQs.mu.Lock()
	withdrawn := append([]string(nil), prepQs.withdrawn...)
	prepQs.mu.Unlock()

	if len(withdrawn) != 1 || withdrawn[0] != "prep-interrupted" {
		t.Fatalf("withdrawn rounds = %v, want [prep-interrupted]", withdrawn)
	}

	// B survives restart with DependsOn and NotBefore intact.
	viewB := f.view(t, mB.MissionID)
	if len(viewB.DependsOn) != 1 || viewB.DependsOn[0] != mA.MissionID || viewB.NotBefore == nil || !viewB.NotBefore.Equal(notBefore) {
		t.Fatalf("B after restart lost queue metadata: %+v", viewB)
	}

	assertWaits(t, "B waits on A after restart", viewB, mission.WaitsForDependency, mA.MissionID)
}

func TestPreClarify_ReservesCompactBudgetAtLaunch(t *testing.T) {
	t.Parallel()

	f := newFolderHub(t, func(o *dispatchmission.Options) {
		o.PrepRunner = &fakePrepRunner{}
		o.PrepQuestions = newFakePrepQuestions()
	})

	// Measure exact baseline prompt length via Preview so the test prompt fits
	// cleanly with PreClarify=false and fails ONLY because PreClarify=true
	// reserves the Guardrail #13 compact ref budget.
	prev, err := f.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{
		Profile: testProfileClaude,
		Prompt:  "x",
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	overhead := len(prev.BriefPreview) - 1
	// Leave 30 bytes under MaxPromptBytes: fits plain launch, too tight for prep reserve.
	nearLimit := strings.Repeat("a", agentprofiles.MaxPromptBytes-overhead-30)

	if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Profile:    testProfileClaude,
		Prompt:     nearLimit,
		PreClarify: false,
	}); err != nil {
		t.Fatalf("plain Launch near MaxPromptBytes should succeed: %v", err)
	}

	if _, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Profile:    testProfileClaude,
		Prompt:     nearLimit,
		PreClarify: true,
	}); err == nil {
		t.Fatal("expected Launch with PreClarify leaving no room for Guardrail #13 refs to fail")
	}
}

func TestRequeue_RetryPrepRevalidatesUnderClaim(t *testing.T) {
	t.Parallel()

	prepQs := newFakePrepQuestions()
	prepRunner := &fakePrepRunner{}

	f := newFolderHub(t, func(o *dispatchmission.Options) {
		o.PrepRunner = prepRunner
		o.PrepQuestions = prepQs
	})

	m, _, err := f.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{
		Prompt:     "retry race check",
		PreClarify: true,
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	// Mark mission prep failed.
	rawFail, _ := json.Marshal(mission.PrepFailedData{
		MissionID: m.MissionID, RoundID: "prep-old", Reason: "invalid json",
	})
	_ = f.bus.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionPrepFailed, At: time.Now().UTC(),
		Project: testProjectAgentInk, Subject: "mission/" + m.MissionID, Rev: 1, Data: rawFail,
	})

	// Hold the mission claim, stop/transition it, then let concurrent RetryPrep proceed.
	var wg sync.WaitGroup

	errs := make(chan error, 2)

	for range 2 {
		wg.Go(func() {
			_, reqErr := f.Requeue(t.Context(), m.MissionID, api.RequeueMissionRequest{RetryPrep: true})
			errs <- reqErr
		})
	}

	wg.Wait()
	close(errs)

	succeeded := 0

	for e := range errs {
		if e == nil {
			succeeded++
		}
	}

	if succeeded != 1 {
		t.Fatalf("concurrent RetryPrep succeeded %d times, want exactly 1", succeeded)
	}
}
