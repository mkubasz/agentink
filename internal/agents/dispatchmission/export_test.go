package dispatchmission

import (
	"context"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// TakeLaunchable is the dispatcher's second look at the queue, for a mission that was
// next at its first one.
func (h *Handler) TakeLaunchable(ctx context.Context, missionID string) (ok, again bool, err error) {
	return h.takeLaunchable(ctx, missionID, gitrepo.State{}, nil)
}
