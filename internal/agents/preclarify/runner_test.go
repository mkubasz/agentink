package preclarify_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/preclarify"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type fakeAskSink struct {
	mu      sync.Mutex
	reqs    []preclarify.AskRequest
	failAt  int
	nextSeq int
}

func (f *fakeAskSink) Ask(_ context.Context, req preclarify.AskRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.nextSeq++
	if f.failAt > 0 && f.nextSeq == f.failAt {
		return "", errors.New("simulated ask failure")
	}

	if err := contracts.CheckQuestion(req.Question); err != nil {
		return "", err
	}

	f.reqs = append(f.reqs, req)

	return fmt.Sprintf("Q-%d", f.nextSeq), nil
}

func (f *fakeAskSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.reqs)
}

func TestRunner_IsolationStrictJSONAndAgyNoOutputFails(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:leaked")
	t.Setenv("REX_SESSION", "session:leaked")
	t.Setenv("REX_SERVER", "srv:leaked")
	t.Setenv("HERDR_PANE_ID", "pane:leaked")
	t.Setenv("AGENTINK_MISSION_ID", "M-LEAKED")

	repo := t.TempDir()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	var (
		capturedEnv, capturedArgv []string
		stubStdout                string
	)

	sink := &fakeAskSink{}
	runner := preclarify.New(preclarify.Options{
		Bus:       b,
		Profiles:  profiles.DefaultProfilesCatalog(),
		Questions: sink,
		Exec: func(_ context.Context, _ string, argv, env []string) ([]byte, []byte, error) {
			capturedArgv = slices.Clone(argv)
			capturedEnv = slices.Clone(env)

			return []byte(stubStdout), nil, nil
		},
	})
	t.Cleanup(runner.Close)

	stubStdout = "```json\n" + `{
		"ready": false,
		"summary": "Need two clarifications",
		"questions": [
			{"title": "Which storage backend?", "body": "Pick one.", "options": [{"key": "A", "label": "SQLite"}, {"key": "B", "label": "JSONL"}], "recommended": "A", "critical": true},
			{"title": "Any rollout constraints?", "body": "Describe if any.", "options": []}
		]
	}` + "\n```"

	order1 := seedQueuedPrepMission(t, b, repo, "M-PREP-1", "agy")
	if err := runner.Start(t.Context(), order1); err != nil {
		t.Fatalf("Start 1: %v", err)
	}

	waitForPrepState(t, missions, "M-PREP-1", mission.PrepStateReady)
	assertPrepIsolation(t, repo, capturedArgv, capturedEnv)
	assertTranslatedPrepQuestions(t, sink)

	// agy: no output produced (even on exit 0) MUST fail with MissionPrepFailed.
	stubStdout = "agy: no output produced\n"

	order2 := seedQueuedPrepMission(t, b, repo, "M-PREP-2", "agy")
	if err := runner.Start(t.Context(), order2); err != nil {
		t.Fatalf("Start 2: %v", err)
	}

	waitForPrepState(t, missions, "M-PREP-2", mission.PrepStateFailed)

	// Pre-validation atomicity: invalid 2nd question posts ZERO questions and emits MissionPrepFailed.
	beforeCount := sink.count()
	stubStdout = `{"ready":false,"summary":"bad","questions":[{"title":"Good","options":[{"key":"A","label":"Yes"},{"key":"B","label":"No"}]},{"title":"Bad","options":[{"key":"A","label":"Only one"}]}]}`

	order3 := seedQueuedPrepMission(t, b, repo, "M-PREP-3", "claude")
	if err := runner.Start(t.Context(), order3); err != nil {
		t.Fatalf("Start 3: %v", err)
	}

	waitForPrepState(t, missions, "M-PREP-3", mission.PrepStateFailed)

	if sink.count() != beforeCount {
		t.Fatalf("invalid batch posted %d questions before failing, want 0", sink.count()-beforeCount)
	}
}

func seedQueuedPrepMission(t *testing.T, b *bus.Bus, repo, id, prof string) mission.QueuedData {
	t.Helper()

	order := mission.QueuedData{
		MissionID: id, Project: "demo", Cwd: repo, Profile: prof,
		Prompt: "implement queue", PreClarify: true, Restorable: true,
	}
	raw, _ := json.Marshal(order)
	_ = b.Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionQueued, At: time.Now().UTC(),
		Project: "demo", Subject: "mission/" + id, Rev: 1, Data: raw,
	})

	return order
}

func waitForPrepState(t *testing.T, missions *mission.Missions, id, want string) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m, ok := missions.Get(id); ok && m.PrepState == want {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	m, _ := missions.Get(id)
	t.Fatalf("mission %s prep_state=%q (err=%q), want %q", id, m.PrepState, m.PrepError, want)
}

func assertPrepIsolation(t *testing.T, repo string, argv, env []string) {
	t.Helper()

	if !slices.Contains(env, "AGENTINK_HOOK_DISABLE=1") {
		t.Fatalf("prep env missing AGENTINK_HOOK_DISABLE=1")
	}

	for _, kv := range env {
		for _, forbidden := range []string{"REX_BLOCK=", "REX_SESSION=", "REX_SERVER=", "HERDR_PANE_ID=", "AGENTINK_MISSION_ID="} {
			if strings.HasPrefix(kv, forbidden) {
				t.Fatalf("prep env leaked %q", kv)
			}
		}
	}

	if _, err := os.Stat(filepath.Join(repo, ".agents", "hooks.json")); !os.IsNotExist(err) {
		t.Fatalf("prep unexpectedly wrote .agents/hooks.json (EnsureAgyHooks must not run)")
	}

	if !slices.Contains(argv, "--mode") || !slices.Contains(argv, "plan") {
		t.Fatalf("agy prep argv missing read-only plan flags: %v", argv)
	}
}

func assertTranslatedPrepQuestions(t *testing.T, sink *fakeAskSink) {
	t.Helper()

	if sink.count() != 2 {
		t.Fatalf("posted %d questions, want 2", sink.count())
	}

	var q1, q2 map[string]any

	_ = json.Unmarshal(sink.reqs[0].Question, &q1)
	_ = json.Unmarshal(sink.reqs[1].Question, &q2)

	if q1["kind"] != "decision" || q2["kind"] != "escalation" {
		t.Fatalf("kinds = (%v, %v), want (decision, escalation)", q1["kind"], q2["kind"])
	}

	if _, hasTopRec := q1["recommended"]; hasTopRec {
		t.Fatalf("q1 must not have top-level recommended field: %s", sink.reqs[0].Question)
	}

	agentObj, _ := q1["agent"].(map[string]any)
	if agentObj["orchestrator"] != "none" {
		t.Fatalf("q1 agent = %v, want {orchestrator: none}", q1["agent"])
	}
}

func TestParseAndTranslate_RejectsReadyFalseWithNoQuestions(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{`{}`, `{"ready": false, "summary": "cannot read", "questions": []}`} {
		if _, _, err := preclarify.ParseAndTranslate([]byte(raw), "M1", "", "prep-1"); err == nil {
			t.Fatalf("expected error for %s, got nil", raw)
		}
	}
}

func TestRunner_FinishInflightDoesNotClobberRetryCancel(t *testing.T) {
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
		mission.EventMissionPrepStarted,
		mission.EventMissionPrepFinished,
		mission.EventMissionPrepFailed,
	)

	repo := t.TempDir()
	order := seedQueuedPrepMission(t, b, repo, "M-RACE", "agy")

	var mu sync.Mutex

	call := 0
	run2Started := make(chan struct{})
	run2Canceled := make(chan struct{})

	runner := preclarify.New(preclarify.Options{
		Bus:       b,
		Profiles:  profiles.DefaultProfilesCatalog(),
		Questions: &fakeAskSink{},
		Timeout:   30 * time.Second,
		Exec: func(ctx context.Context, _ string, _, _ []string) ([]byte, []byte, error) {
			mu.Lock()
			call++
			n := call
			mu.Unlock()

			if n == 1 {
				// Fail immediately; runner publishes PrepFailed before finishInflight runs.
				return nil, nil, errors.New("boom")
			}

			close(run2Started)
			<-ctx.Done()
			close(run2Canceled)

			return nil, nil, ctx.Err()
		},
	})

	// Wait deterministically until goroutine 1 has run finishInflight, then Cancel must still cancel run 2.
	run1Finished := make(chan struct{}, 1)

	runner.SetAfterFinishHook(func(_ string) {
		select {
		case run1Finished <- struct{}{}:
		default:
		}
	})

	// Subscribe to PrepFailed to trigger retry immediately while goroutine 1 is still unwinding.
	retryDone := make(chan error, 1)

	b.React("trigger-retry", func(ctx context.Context, _ eventlog.Envelope) error {
		retryDone <- runner.Start(ctx, order)

		return nil
	}, mission.EventMissionPrepFailed)

	if err := runner.Start(t.Context(), order); err != nil {
		t.Fatalf("Start 1: %v", err)
	}

	if err := <-retryDone; err != nil {
		t.Fatalf("Start 2 (retry): %v", err)
	}

	<-run2Started
	<-run1Finished
	runner.Cancel(order.MissionID)

	select {
	case <-run2Canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("retry run was NOT canceled after goroutine 1 ran finishInflight")
	}

	runner.Close()
}
