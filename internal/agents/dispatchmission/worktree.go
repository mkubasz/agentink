package dispatchmission

import (
	"context"
	"errors"
	"os"
	"path/filepath"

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
func (h *Handler) planWorktree(ctx context.Context, order mission.MissionQueuedData) (mission.MissionRequeuedData, error) {
	if err := mission.CheckWorktree(order); err != nil {
		return mission.MissionRequeuedData{}, err
	}

	from := order.Home()

	base, err := gitworktree.ReadBase(ctx, from)
	if err != nil {
		return mission.MissionRequeuedData{}, err
	}

	w := gitworktree.At(h.folders.project(from), order.MissionID)

	return mission.MissionRequeuedData{
		MissionID: order.MissionID,
		Worktree:  &mission.MissionWorktree{Dir: w.Dir, Branch: w.Branch, From: from},
		Cwd:       filepath.Join(w.Dir, base.Prefix),
	}, nil
}

// canWorktree says whether a directory of its own would help a mission that waits for
// another one.
func canWorktree(m api.MissionView) bool {
	return m.Worktree == nil && gitworktree.InRepository(m.Cwd) && mission.CheckWorktree(mission.MissionQueuedData{
		SpecID: m.SpecID, Workflow: m.Workflow, Prompt: m.Prompt,
	}) == nil
}

// previewWorktree says whether the mission could have a directory of its own, and with
// asked how many files that nobody committed it would not have there.
func (h *Handler) previewWorktree(ctx context.Context, order mission.MissionQueuedData, asked bool) *api.WorktreePreview {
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
// has committed. A directory of its own starts from the project's commit, clean.
func startOf(ctx context.Context, order mission.MissionQueuedData) (gitrepo.State, error) {
	if order.Worktree == nil {
		return gitrepo.ReadState(ctx, order.Cwd), nil
	}

	base, err := gitworktree.ReadBase(ctx, order.Home())

	return gitrepo.State{Head: base.Commit}, err
}

// turn is a mission whose turn to start has come.
type turn struct {
	order  mission.MissionQueuedData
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

	_ = h.publish(ctx, t.launch.Project, t.order.MissionID, mission.EventMissionWorktreeRemoved, mission.MissionWorktreeRemovedData{
		MissionID: t.order.MissionID, Dir: w.Dir, Branch: w.Branch,
	})
}
