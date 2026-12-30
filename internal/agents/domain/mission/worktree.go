package mission

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

var (
	// ErrWorktreeForSpec refuses a directory of its own to a mission that leads a spec.
	ErrWorktreeForSpec = errors.New("agents: a mission that leads a spec works in the project's folder, not in a worktree")
	// ErrWorktreeOnMachine refuses the choice where there is none.
	ErrWorktreeOnMachine = errors.New("agents: a machine makes a directory for each mission itself")
	// ErrNoWorktree means that there is nothing to remove.
	ErrNoWorktree = errors.New("agents: the mission has no directory of its own")
	// ErrWorktreeMissing refuses to reopen a mission without its files: its directory was
	// removed, or never made to the end.
	ErrWorktreeMissing = errors.New("agents: the mission's own directory was removed or never finished: launch a new mission")
)

const specWorkflow = "spec-flow"

// specCommand is /spec or /spec-<actor> as a command; docs/specs/ is none.
var specCommand = regexp.MustCompile(`(^|\s)/spec(-|\s|$)`)

// Worktree is a mission's own directory and branch; From is the folder of the
// project that it is made from, and where its skills are.
type Worktree struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	From   string `json:"from"`
}

func (w *Worktree) view() *api.MissionWorktree {
	if w == nil {
		return nil
	}

	return &api.MissionWorktree{Dir: w.Dir, Branch: w.Branch}
}

// CheckWorktree says whether a mission may have a directory of its own. One that leads
// a spec may not: the panel reads specs from the project's folder (ADR 0033).
func CheckWorktree(order QueuedData) error {
	if strings.TrimSpace(order.SpecID) != "" || order.Workflow == specWorkflow || specCommand.MatchString(order.Prompt) {
		return ErrWorktreeForSpec
	}

	return nil
}

// Requeued is the order of a waiting mission with what the owner said about it since.
func (d QueuedData) Requeued(r RequeuedData) QueuedData {
	d.ShareFolder = d.ShareFolder || r.ShareFolder

	if r.Worktree != nil {
		d.Worktree, d.Cwd = r.Worktree, r.Cwd
	}

	switch {
	case r.ClearNotBefore:
		d.NotBefore = nil
	case r.NotBefore != nil:
		t := r.NotBefore.UTC()
		d.NotBefore = &t
	}

	return d
}

// Home is the folder of the project that the mission belongs to, also when it works in
// a directory of its own.
func (d QueuedData) Home() string {
	if d.Worktree != nil {
		return d.Worktree.From
	}

	return d.Cwd
}

// WorktreeRemovedData is the payload of MissionWorktreeRemoved.
type WorktreeRemovedData struct {
	MissionID string `json:"mission_id"`
	Dir       string `json:"dir"`
	Branch    string `json:"branch"`
	// BranchDeleted is false for a branch that holds commits of its own, and when the
	// directory could not be made.
	BranchDeleted bool `json:"branch_deleted"`
	// Commit is where the directory stood; the changes of the mission are shown from it.
	Commit string `json:"commit,omitempty"`
	// Leftovers says that files lie there still, which could not be deleted.
	Leftovers bool `json:"leftovers,omitempty"`
}

func (m *Missions) applyWorktreeRemoved(e eventlog.Envelope) error {
	var d WorktreeRemovedData
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	id := missionID(e.Subject)

	m.mu.Lock()
	defer m.mu.Unlock()

	if view, ok := m.byID[id]; ok && view.Worktree != nil {
		w := *view.Worktree
		w.Removed, w.Commit, w.Leftovers = true, d.Commit, d.Leftovers
		view.Worktree, view.UpdatedAt = &w, e.At
		m.byID[id] = view
	}

	return nil
}

// Why a mission's own directory is not removed.
const (
	KeptForLiveMission    = "live"
	KeptForUnconfirmedEnd = "end_unconfirmed"
	KeptForDependent      = "dependent"
	KeptForUncommitted    = "uncommitted"
	KeptForUntracked      = "untracked"
	KeptForUnmerged       = "unmerged"
	KeptByGit             = "git"
)

// WorktreeKeptError says why a mission's own directory stays.
type WorktreeKeptError struct{ api.WorktreeRefusal }

func (e *WorktreeKeptError) Error() string {
	return cmp.Or(e.WorktreeRefusal.Error, "agents: the mission's own directory was not removed")
}

// WorktreeContents is what would be lost with a mission's own directory.
type WorktreeContents struct {
	Working    []api.MissionView // the live missions in it, and those whose end nobody confirmed
	Dependents []string          // queued or launching missions that depend on this mission's branch

	Uncommitted, Untracked, Unmerged int

	Ignored []string
}

// DecideWorktreeRemoval refuses to remove a directory with work in it. Files that git
// ignores need the owner's word: confirmed are those that the owner has seen.
func DecideWorktreeRemoval(has WorktreeContents, confirmed []string) error {
	var kept WorktreeKeptError

	for _, m := range has.Working {
		reason := KeptForLiveMission
		if IsTerminalMissionStatus(m.Status) {
			reason = KeptForUnconfirmedEnd
		}

		kept.Reasons = append(kept.Reasons, api.WorktreeReason{Reason: reason, MissionID: m.MissionID})
	}

	for _, depID := range has.Dependents {
		kept.Reasons = append(kept.Reasons, api.WorktreeReason{Reason: KeptForDependent, MissionID: depID})
	}

	for _, work := range []api.WorktreeReason{
		{Reason: KeptForUncommitted, Count: has.Uncommitted},
		{Reason: KeptForUntracked, Count: has.Untracked},
		{Reason: KeptForUnmerged, Count: has.Unmerged},
	} {
		if work.Count > 0 {
			kept.Reasons = append(kept.Reasons, work)
		}
	}

	switch {
	case len(kept.Reasons) > 0:
		kept.WorktreeRefusal.Error = "agents: work in the mission's own directory would be lost"
	case slices.ContainsFunc(has.Ignored, func(path string) bool { return !slices.Contains(confirmed, path) }):
		kept.WorktreeRefusal.Error = "agents: the mission's own directory has files that git ignores"
		kept.Ignored = has.Ignored
	default:
		return nil
	}

	return &kept
}
