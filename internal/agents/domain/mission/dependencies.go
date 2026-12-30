package mission

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Dependency, scheduling, and unattended-mode validation errors (ADR 0077).
var (
	ErrInvalidDependency               = errors.New("agents: invalid mission dependency")
	ErrDependentRequiresWorktree       = errors.New("agents: dependent of a worktree mission must also run in a worktree")
	ErrHostQueueUnsupported            = errors.New("agents: dependency queue, schedule, pre-clarification, auto-exit, and finish are unsupported for remote host missions")
	ErrBadSchedule                     = errors.New("agents: not_before and clear_not_before cannot both be set")
	ErrAutoExitRequiresSkipPermissions = runtime.ErrAutoExitRequiresSkipPermissions
	ErrPrepNotFailed                   = errors.New("agents: pre-clarification can only be retried from prep_failed state")
)

// DependencyCheckInput holds the immutable facts needed by DecideDependencies.
type DependencyCheckInput struct {
	MissionID  string
	Project    string
	Host       string
	Worktree   bool
	DependsOn  []string
	NotBefore  *time.Time
	PreClarify bool
	AutoExit   bool
	Lookup     func(id string) (api.MissionView, bool)
}

// NormalizeDependsOn trims and deduplicates parent mission IDs while preserving
// order. An empty entry returns ErrInvalidDependency.
func NormalizeDependsOn(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))

	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("%w: empty mission id", ErrInvalidDependency)
		}

		if _, dup := seen[id]; dup {
			continue
		}

		seen[id] = struct{}{}
		out = append(out, id)
	}

	return out, nil
}

// IsCleanlyFinished reports whether a mission ended cleanly (finished,
// confirmed, and clean git working tree with zero dirty paths).
func IsCleanlyFinished(m api.MissionView) bool {
	return m.Status == MissionStatusFinished && !m.EndUnconfirmed && m.EndDirty == 0
}

// IsDependencyBlocked reports whether an upstream mission is in a terminal or
// dirty/unconfirmed state that blocks dependents until resolved.
func IsDependencyBlocked(m api.MissionView) bool {
	switch m.Status {
	case MissionStatusFailed, MissionStatusStopped:
		return true
	case MissionStatusFinished:
		return m.EndUnconfirmed || m.EndDirty > 0
	default:
		return false
	}
}

// DecideDependencies validates creation-time dependency DAG, worktree parent,
// and remote-host queue invariants (ADR 0077).
func DecideDependencies(in DependencyCheckInput) error {
	if in.Host != "" {
		return checkHostQueueUnsupported(in)
	}

	deps, err := NormalizeDependsOn(in.DependsOn)
	if err != nil || len(deps) == 0 {
		return err
	}

	if in.Lookup == nil {
		return fmt.Errorf("%w: no mission lookup available", ErrInvalidDependency)
	}

	projKey := StreamProject(in.Project)
	worktreeParents := 0

	for _, depID := range deps {
		hasWT, err := validateOneParent(depID, projKey, in)
		if err != nil {
			return err
		}

		if hasWT {
			worktreeParents++
		}
	}

	return checkWorktreeParentCount(worktreeParents, in.Worktree)
}

func checkHostQueueUnsupported(in DependencyCheckInput) error {
	if len(in.DependsOn) > 0 || in.NotBefore != nil || in.PreClarify || in.AutoExit {
		return ErrHostQueueUnsupported
	}

	return nil
}

func checkWorktreeParentCount(worktreeParents int, childWorktree bool) error {
	if worktreeParents > 1 {
		return fmt.Errorf("%w: at most one worktree parent is supported (got %d)", ErrInvalidDependency, worktreeParents)
	}

	if worktreeParents == 1 && !childWorktree {
		return ErrDependentRequiresWorktree
	}

	return nil
}

func validateOneParent(depID, projKey string, in DependencyCheckInput) (bool, error) {
	if depID == in.MissionID && in.MissionID != "" {
		return false, fmt.Errorf("%w: mission cannot depend on itself (%s)", ErrInvalidDependency, depID)
	}

	parent, ok := in.Lookup(depID)
	if !ok {
		return false, fmt.Errorf("%w: unknown parent mission %s", ErrInvalidDependency, depID)
	}

	if parent.Host != "" {
		return false, fmt.Errorf("%w: remote host mission %s cannot be a dependency", ErrInvalidDependency, depID)
	}

	if StreamProject(parent.Project) != projKey {
		return false, fmt.Errorf("%w: parent mission %s belongs to another project", ErrInvalidDependency, depID)
	}

	if IsDependencyBlocked(parent) {
		return false, fmt.Errorf("%w: parent mission %s is %s (dirty=%d, unconfirmed=%v)", ErrInvalidDependency, depID, parent.Status, parent.EndDirty, parent.EndUnconfirmed)
	}

	if in.MissionID != "" && reachesMission(depID, in.MissionID, in.Lookup) {
		return false, fmt.Errorf("%w: dependency cycle through %s", ErrInvalidDependency, depID)
	}

	if parent.Worktree != nil {
		if parent.Worktree.Removed {
			return false, fmt.Errorf("%w: parent mission %s worktree was already removed", ErrInvalidDependency, depID)
		}

		return true, nil
	}

	return false, nil
}

// reachesMission reports whether target is reachable by following DependsOn edges from start.
func reachesMission(start, target string, lookup func(string) (api.MissionView, bool)) bool {
	visited := map[string]bool{}
	stack := []string{start}

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if cur == target {
			return true
		}

		if visited[cur] {
			continue
		}

		visited[cur] = true

		if m, ok := lookup(cur); ok {
			stack = append(stack, m.DependsOn...)
		}
	}

	return false
}

// WorktreeParent returns the unique parent mission that has a worktree, if any.
func WorktreeParent(dependsOn []string, lookup func(string) (api.MissionView, bool)) (api.MissionView, bool) {
	if lookup == nil {
		return api.MissionView{}, false
	}

	for _, id := range dependsOn {
		if m, ok := lookup(id); ok && m.Worktree != nil {
			return m, true
		}
	}

	return api.MissionView{}, false
}
