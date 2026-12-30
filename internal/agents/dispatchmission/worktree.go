package dispatchmission

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

var errEndedMeanwhile = errors.New("agents: the mission ended before its agent was started")

// Why the preview says that a mission cannot have a directory of its own.
const (
	refusedForSpec         = "spec"
	refusedForNoRepository = "no_repository"
)

// planWorktree is the directory of its own that a mission is given, or why it can have
// none. It is made when the mission's turn comes, from the project's commit of then.
func (h *Handler) planWorktree(ctx context.Context, order mission.QueuedData) (mission.RequeuedData, error) {
	if err := mission.CheckWorktree(order); err != nil {
		return mission.RequeuedData{}, err
	}

	from := order.Home()

	base, err := gitworktree.ReadBase(ctx, from)
	if err != nil {
		return mission.RequeuedData{}, err
	}

	w := gitworktree.At(h.folders.Project(from), order.MissionID)

	return mission.RequeuedData{
		MissionID: order.MissionID,
		Worktree:  &mission.Worktree{Dir: w.Dir, Branch: w.Branch, From: from},
		Cwd:       filepath.Join(w.Dir, base.Prefix),
	}, nil
}

// canWorktree says whether a directory of its own would help a mission that waits for
// another one.
func canWorktree(m api.MissionView) bool {
	return m.Worktree == nil && gitworktree.InRepository(m.Cwd) && mission.CheckWorktree(mission.QueuedData{
		SpecID: m.SpecID, Workflow: m.Workflow, Prompt: m.Prompt,
	}) == nil
}

// previewWorktree says whether the mission could have a directory of its own, and with
// asked how many files that nobody committed it would not have there.
func (h *Handler) previewWorktree(ctx context.Context, order mission.QueuedData, asked bool) *api.WorktreePreview {
	_, err := h.planWorktree(ctx, order)

	switch {
	case errors.Is(err, mission.ErrWorktreeForSpec):
		return &api.WorktreePreview{Refused: refusedForSpec}
	case err != nil:
		return &api.WorktreePreview{Refused: refusedForNoRepository}
	case !asked:
		return &api.WorktreePreview{}
	}

	return &api.WorktreePreview{Uncommitted: gitrepo.ReadState(ctx, order.Cwd).Dirty}
}

// startOf is the commit that the mission starts from, and how much of its folder nobody
// has committed. A directory of its own starts from the project's commit, clean — or,
// when the mission depends on a single worktree parent, from that parent's clean
// EndCommit on refs/heads/agentink/<parent> (ADR 0077).
func (h *Handler) startOf(ctx context.Context, order mission.QueuedData, forDispatch bool) (gitrepo.State, error) {
	if order.Worktree == nil {
		return gitrepo.ReadState(ctx, order.Cwd), nil
	}

	if parent, ok := mission.WorktreeParent(order.DependsOn, h.missions.Get); ok {
		if !forDispatch && !mission.IsTerminalMissionStatus(parent.Status) {
			return gitrepo.State{}, nil
		}

		if !mission.IsCleanlyFinished(parent) || parent.EndCommit == "" {
			return gitrepo.State{}, fmt.Errorf("dispatchmission: worktree parent %s is not cleanly finished", parent.MissionID)
		}

		got, err := gitrepo.Output(ctx, order.Home(), "rev-parse", "--verify", "--quiet", "refs/heads/"+parent.Worktree.Branch+"^{commit}")
		if err != nil {
			return gitrepo.State{}, fmt.Errorf("dispatchmission: parent worktree branch %s missing: %w", parent.Worktree.Branch, err)
		}

		if head := strings.TrimSpace(string(got)); head != parent.EndCommit {
			return gitrepo.State{}, fmt.Errorf("dispatchmission: parent worktree branch %s moved (%s != %s)", parent.Worktree.Branch, head, parent.EndCommit)
		}

		return gitrepo.State{Head: parent.EndCommit}, nil
	}

	base, err := gitworktree.ReadBase(ctx, order.Home())

	return gitrepo.State{Head: base.Commit}, err
}

// turn is a mission whose turn to start has come.
type turn struct {
	order  mission.QueuedData
	launch runtime.LaunchRequest
	start  gitrepo.State
}

// open makes the mission its directory, when it has one of its own, and starts its agent.
func (h *Handler) open(ctx context.Context, t turn) (runtime.LaunchHandle, error) {
	if w := t.order.Worktree; w != nil {
		if err := gitworktree.Create(ctx, w.From, gitworktree.Worktree{Dir: w.Dir, Branch: w.Branch}, t.start.Head); err != nil {
			return runtime.LaunchHandle{}, err
		}

		// Git may have needed minutes for it.
		if m, _ := h.missions.Get(t.order.MissionID); mission.IsTerminalMissionStatus(m.Status) {
			return runtime.LaunchHandle{}, errEndedMeanwhile
		}
	}

	return h.runtime.Launch(ctx, t.launch) //nolint:wrapcheck // runtime errors are already named
}

// neverMade writes down that a mission whose start has failed has no directory of its
// own, so that nobody is offered to reopen it there or to remove it.
func (h *Handler) neverMade(ctx context.Context, t turn) {
	w := t.order.Worktree
	if w == nil {
		return
	}

	if _, err := os.Lstat(w.Dir); err == nil {
		return
	}

	_ = h.publish(ctx, t.launch.Project, t.order.MissionID, mission.EventMissionWorktreeRemoved, mission.WorktreeRemovedData{
		MissionID: t.order.MissionID, Dir: w.Dir, Branch: w.Branch,
	})
}
