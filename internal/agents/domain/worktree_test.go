package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// A spec lives in the project's own files, so a mission that leads one works there.
func TestWorktreeRule_MissionThatLeadsASpec(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		order domain.MissionQueuedData
		leads bool
	}{
		"plain prompt":                {domain.MissionQueuedData{Prompt: "fix the badge"}, false},
		"another workflow":            {domain.MissionQueuedData{Prompt: "look", Workflow: "scout"}, false},
		"a path":                      {domain.MissionQueuedData{Prompt: "read docs/specs/INK-27.md and /specs"}, false},
		"a path from the root":        {domain.MissionQueuedData{Prompt: "read /spec/readme and /spec.md"}, false},
		"a word before the slash":     {domain.MissionQueuedData{Prompt: "the api/spec command"}, false},
		"a spec named in plain words": {domain.MissionQueuedData{Prompt: "write a spec for this"}, false},
		"spec id":                     {domain.MissionQueuedData{Prompt: "go on", SpecID: "INK-27"}, true},
		"spec id with spaces":         {domain.MissionQueuedData{Prompt: "go on", SpecID: "  "}, false},
		"the workflow":                {domain.MissionQueuedData{Prompt: "go on", Workflow: "spec-flow"}, true},
		"the command alone":           {domain.MissionQueuedData{Prompt: "/spec"}, true},
		"the command and its spec":    {domain.MissionQueuedData{Prompt: "/spec INK-27"}, true},
		"a command of one actor":      {domain.MissionQueuedData{Prompt: "please run /spec-qa INK-27"}, true},
		"on a line of its own":        {domain.MissionQueuedData{Prompt: "first tests\n/spec\nthen docs"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := domain.CheckWorktree(tc.order)
			if got := errors.Is(err, domain.ErrWorktreeForSpec); got != tc.leads || (err != nil) != tc.leads {
				t.Errorf("CheckWorktree = %v, want refused %v", err, tc.leads)
			}
		})
	}
}

// Without its files the agent would go on in a folder that is not there.
func TestWorktreeRule_ReopenNeedsTheDirectory(t *testing.T) {
	t.Parallel()

	started := time.Now()

	m := api.MissionView{MissionID: "M1", Status: domain.MissionStatusFinished, StartedAt: &started, Worktree: &api.MissionWorktree{Dir: "/p/.agentink/worktrees/M1"}}
	if err := domain.DecideReopen(m, true, true, true); err != nil {
		t.Errorf("reopen = %v, want it allowed", err)
	}

	m.Worktree.Removed = true
	if err := domain.DecideReopen(m, true, true, true); !errors.Is(err, domain.ErrWorktreeMissing) {
		t.Errorf("reopen = %v, want %v", err, domain.ErrWorktreeMissing)
	}
}
