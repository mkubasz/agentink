// Package hostlaunch holds the rules of a launch on a registered machine that need
// no handler state: which refusals the owner can fix, and which requests never go out.
package hostlaunch

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/githost"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Conflict is true for what the owner can change and then try again.
func Conflict(err error) bool {
	for _, e := range []error{
		runtime.ErrHostPending, runtime.ErrHostOffline, runtime.ErrHostLimit, runtime.ErrHostSpecBusy, runtime.ErrHostBranch,
		runtime.ErrHostIncompatible, runtime.ErrHostRefused, runtime.ErrHostMission, githost.ErrNoGitHubOrigin,
	} {
		if errors.Is(err, e) {
			return true
		}
	}

	return false
}

// Validate checks a launch request for a registered machine before it goes out.
func Validate(req api.LaunchMissionRequest) error {
	if strings.TrimSpace(req.Prompt) == "" {
		return runtime.ErrEmptyPrompt
	}

	if len(req.Prompt) > profiles.MaxPromptBytes {
		return runtime.ErrPromptTooLarge
	}

	if strings.TrimSpace(req.Cwd) != "" {
		return fmt.Errorf("%w: a machine has its own folder for the project", runtime.ErrInvalidCwd)
	}

	if req.Worktree {
		return mission.ErrWorktreeOnMachine
	}

	if len(req.DependsOn) > 0 || req.NotBefore != nil || req.PreClarify || req.AutoExit {
		return mission.ErrHostQueueUnsupported
	}

	return mission.ValidateIdempotencyKey(req.IdempotencyKey)
}
