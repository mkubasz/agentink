package mission_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	agentrex "github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The log is read project by project; the queue goes by age. What the owner changed
// on a waiting mission is part of it.
func TestMissions_Waiting(t *testing.T) {
	t.Parallel()

	const (
		shared = "shared"
		whole  = `{"prompt":"go","tags":["careful"],"skip_permissions":true,"restorable":true}`
	)

	m := agentmission.NewMissions()
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

	for i, e := range []struct {
		id, project, eventType, data string
		after                        time.Duration
	}{
		{"b", "aa", agentmission.EventMissionQueued, whole, 2 * time.Second},
		{"old", "aa", agentmission.EventMissionQueued, `{"prompt":"go"}`, 0},
		{shared, "aa", agentmission.EventMissionQueued, whole, 3 * time.Second},
		{shared, "aa", agentmission.EventMissionRequeued, `{"share_folder":true}`, 9 * time.Second},
		{"a", "zz", agentmission.EventMissionQueued, whole, time.Second},
		{"c", "zz", agentmission.EventMissionQueued, whole, 2 * time.Second},
		{"there", "zz", agentmission.EventMissionQueued, `{"host":"mini","restorable":true}`, 0},
		{"gone", "zz", agentmission.EventMissionQueued, whole, 0},
		{"gone", "zz", agentmission.EventMissionLaunching, `{}`, 4 * time.Second},
	} {
		if err := m.Apply(eventlog.Envelope{
			ID: eventlog.NewID(start.Add(time.Duration(i))), Type: e.eventType, At: start.Add(e.after),
			Project: e.project, Subject: "mission/" + e.id, Rev: 1, Data: []byte(e.data),
		}); err != nil {
			t.Fatal(err)
		}
	}

	var got []string

	for _, w := range m.Waiting() {
		got = append(got, w.MissionID)

		if w.Project == "" || w.Prompt != "go" || !slices.Equal(w.Tags, []string{"careful"}) || !w.SkipPermissions || w.ShareFolder != (w.MissionID == shared) {
			t.Errorf("%s waits with %+v", w.MissionID, w)
		}
	}

	if want := []string{"a", "b", "c", shared}; !slices.Equal(got, want) {
		t.Errorf("waiting = %v, want %v", got, want)
	}

	for _, mission := range m.List(agentmission.MissionFilter{}) {
		if id := mission.MissionID; m.IsWaiting(id) != slices.Contains(got, id) {
			t.Errorf("IsWaiting(%s) = %v", id, m.IsWaiting(id))
		}
	}
}

// Rex is there when it lists its sessions, through the observed runtime too.
func TestRuntime_Answers(t *testing.T) {
	t.Parallel()

	var silent error

	rex := agentrex.NewRexRuntime(agentrex.RexRuntimeOptions{Runner: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if !slices.Contains(args, "session.list") {
			t.Errorf("asked %v, want session.list", args)
		}

		return []byte(`{"sessions":[]}`), silent
	}})
	seen := observed.NewObservedRuntime(rex, observed.HookInjection{})

	for _, want := range []error{nil, errors.New("connection refused")} {
		silent = want

		if err := rex.Answers(t.Context()); (err != nil) != (want != nil) {
			t.Errorf("Rex says %v, want %v", err, want)
		}

		if err := seen.Answers(t.Context()); (err != nil) != (want != nil) {
			t.Errorf("seen from outside Rex says %v, want %v", err, want)
		}
	}
}
