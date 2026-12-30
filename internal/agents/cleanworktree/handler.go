package cleanworktree

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// publishTimeout is for the event of a directory that is gone already.
const publishTimeout = 5 * time.Second

// Publisher appends an event to a project's log and its projections.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Options wires the slice.
type Options struct {
	Bus      Publisher
	Missions *mission.Missions
	// LastLook keeps the record of what the mission changed, while its files are there.
	LastLook func(context.Context, api.MissionView)
	Now      func() time.Time
}

// Handler removes the directories.
type Handler struct {
	bus      Publisher
	missions *mission.Missions
	lastLook func(context.Context, api.MissionView)
	now      func() time.Time

	mu   sync.Mutex
	seen map[string][]string // by mission: the ignored files that the owner was shown
}

// New wires the slice.
func New(opts Options) *Handler {
	h := &Handler{bus: opts.Bus, missions: opts.Missions, lastLook: opts.LastLook, now: opts.Now, seen: map[string][]string{}}
	if h.now == nil {
		h.now = time.Now
	}

	return h
}

// Remove takes the mission's directory away, and its branch when that is merged. It is
// a *domain.WorktreeKeptError when the directory stays.
func (h *Handler) Remove(ctx context.Context, cmd Remove) (api.MissionView, error) {
	// Nobody reopens the mission while its files go.
	release, err := h.missions.Claim(ctx, cmd.MissionID)
	if err != nil {
		return api.MissionView{}, err
	}

	defer release()

	m, ok := h.missions.Get(cmd.MissionID)

	switch {
	case !ok:
		return api.MissionView{}, runtime.ErrMissionNotFound
	case m.Worktree == nil:
		return api.MissionView{}, mission.ErrNoWorktree
	case m.Worktree.Removed:
		return m, nil // a second press
	}

	w := gitworktree.Worktree{Dir: m.Worktree.Dir, Branch: m.Worktree.Branch}

	if err := h.check(ctx, m, w, cmd.IgnoredSeen); err != nil {
		return api.MissionView{}, err
	}

	if h.lastLook != nil {
		h.lastLook(ctx, m)
	}

	removed, err := gitworktree.Remove(ctx, w)
	if err != nil {
		return api.MissionView{}, keptByGit(err)
	}

	if err := h.publish(ctx, m, mission.WorktreeRemovedData{
		MissionID: m.MissionID, Dir: w.Dir, Branch: w.Branch, BranchDeleted: removed.BranchDeleted, Commit: removed.Commit,
		Leftovers: removed.Leftovers,
	}); err != nil {
		return api.MissionView{}, err
	}

	view, _ := h.missions.Get(m.MissionID)

	return view, nil
}

func keptByGit(err error) error {
	return &mission.WorktreeKeptError{WorktreeRefusal: api.WorktreeRefusal{
		Error:   err.Error(),
		Reasons: []api.WorktreeReason{{Reason: mission.KeptByGit, Detail: err.Error()}},
	}}
}

// check refuses when work would be lost, and remembers which ignored files it named.
func (h *Handler) check(ctx context.Context, m api.MissionView, w gitworktree.Worktree, ignoredSeen bool) error {
	left, err := gitworktree.Inspect(ctx, w)
	if err != nil {
		return keptByGit(err)
	}

	has := mission.WorktreeContents{
		Working: h.working(w), Dependents: h.dependents(m.MissionID), Uncommitted: left.Uncommitted, Untracked: left.Untracked, Unmerged: left.Unmerged,
		Ignored: slices.DeleteFunc(left.Ignored, func(name string) bool { return isHubsOwn(w.Dir, name) }),
	}

	var confirmed []string

	if ignoredSeen {
		h.mu.Lock()
		confirmed = h.seen[m.MissionID]
		h.mu.Unlock()
	}

	err = mission.DecideWorktreeRemoval(has, confirmed)
	if kept, ok := errors.AsType[*mission.WorktreeKeptError](err); ok {
		h.showed(m.MissionID, kept.Ignored)
	}

	return err
}

func (h *Handler) showed(missionID string, ignored []string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.seen[missionID] = ignored
}

// working are the missions with an agent in the directory: the mission itself, and any
// that was started or opened by hand in it.
func (h *Handler) working(w gitworktree.Worktree) []api.MissionView {
	inside := func(other api.MissionView) bool {
		root, ok := gitworktree.Around(other.Cwd)

		// The directory has the mission's id for a name, whichever way its path is spelled.
		return ok && filepath.Base(root) == filepath.Base(w.Dir)
	}

	var in []api.MissionView

	for _, other := range slices.Concat(h.missions.Active(), h.missions.UnsureInFolders()) {
		if inside(other) {
			in = append(in, other)
		}
	}

	return in
}

// dependents are active queued or launching missions that depend on missionID and
// therefore still need its branch intact before their own worktree is created (ADR 0077).
func (h *Handler) dependents(missionID string) []string {
	var deps []string

	for _, other := range h.missions.Active() {
		if other.Status != mission.MissionStatusQueued && other.Status != mission.MissionStatusLaunching {
			continue
		}

		if slices.Contains(other.DependsOn, missionID) {
			deps = append(deps, other.MissionID)
		}
	}

	slices.Sort(deps)

	return deps
}

// isHubsOwn reports the hooks file that the hub wrote for the agent.
func isHubsOwn(dir, name string) bool {
	if path.Base(name) != "hooks.json" || path.Base(path.Dir(name)) != ".agents" {
		return false
	}

	have, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))) //nolint:gosec // a file that git listed in the mission's own directory

	return err == nil && observed.IsHubManagedAgyHooksFile(have)
}

func (h *Handler) publish(ctx context.Context, m api.MissionView, data mission.WorktreeRemovedData) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("cleanworktree: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()

	now := h.now().UTC()

	if err := h.bus.Publish(ctx, eventlog.Envelope{
		ID: eventlog.NewID(now), Type: mission.EventMissionWorktreeRemoved, At: now,
		Project: mission.StreamProject(m.Project), Subject: "mission/" + m.MissionID, Rev: 1, CorrelationID: m.MissionID, Data: raw,
	}); err != nil {
		return fmt.Errorf("cleanworktree: %w", err)
	}

	return nil
}
