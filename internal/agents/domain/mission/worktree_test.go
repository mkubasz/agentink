package mission_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// A spec lives in the project's own files, so a mission that leads one works there.
func TestWorktreeRule_MissionThatLeadsASpec(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		order mission.MissionQueuedData
		leads bool
	}{
		"plain prompt":                {mission.MissionQueuedData{Prompt: "fix the badge"}, false},
		"another workflow":            {mission.MissionQueuedData{Prompt: "look", Workflow: "scout"}, false},
		"a path":                      {mission.MissionQueuedData{Prompt: "read docs/specs/INK-27.md and /specs"}, false},
		"a path from the root":        {mission.MissionQueuedData{Prompt: "read /spec/readme and /spec.md"}, false},
		"a word before the slash":     {mission.MissionQueuedData{Prompt: "the api/spec command"}, false},
		"a spec named in plain words": {mission.MissionQueuedData{Prompt: "write a spec for this"}, false},
		"spec id":                     {mission.MissionQueuedData{Prompt: testPromptGoOn, SpecID: "INK-27"}, true},
		"spec id with spaces":         {mission.MissionQueuedData{Prompt: testPromptGoOn, SpecID: "  "}, false},
		"the workflow":                {mission.MissionQueuedData{Prompt: testPromptGoOn, Workflow: "spec-flow"}, true},
		"the command alone":           {mission.MissionQueuedData{Prompt: "/spec"}, true},
		"the command and its spec":    {mission.MissionQueuedData{Prompt: "/spec INK-27"}, true},
		"a command of one actor":      {mission.MissionQueuedData{Prompt: "please run /spec-qa INK-27"}, true},
		"on a line of its own":        {mission.MissionQueuedData{Prompt: "first tests\n/spec\nthen docs"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := mission.CheckWorktree(tc.order)
			if got := errors.Is(err, mission.ErrWorktreeForSpec); got != tc.leads || (err != nil) != tc.leads {
				t.Errorf("CheckWorktree = %v, want refused %v", err, tc.leads)
			}
		})
	}
}

// Without its files the agent would go on in a folder that is not there.
func TestWorktreeRule_ReopenNeedsTheDirectory(t *testing.T) {
	t.Parallel()

	started := time.Now()

	m := api.MissionView{MissionID: "M1", Status: mission.MissionStatusFinished, StartedAt: &started, Worktree: &api.MissionWorktree{Dir: "/p/.agentink/worktrees/M1"}}
	if err := mission.DecideReopen(m, true, true, true); err != nil {
		t.Errorf("reopen = %v, want it allowed", err)
	}

	m.Worktree.Removed = true
	if err := mission.DecideReopen(m, true, true, true); !errors.Is(err, mission.ErrWorktreeMissing) {
		t.Errorf("reopen = %v, want %v", err, mission.ErrWorktreeMissing)
	}
}
