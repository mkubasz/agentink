package dispatchmission

import (
	"context"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/githost"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// The limits of git are for a launch that waits. A test waits for the answer.
func init() {
	githost.ReadTimeout, gitrepo.StateTimeout = time.Minute, time.Minute
}

// TakeLaunchable is the dispatcher's second look at the queue, for a mission that was
// next at its first one.
func (h *Handler) TakeLaunchable(ctx context.Context, missionID string) (ok, again bool, err error) {
	return h.takeLaunchable(ctx, turn{order: mission.QueuedData{MissionID: missionID}}, nil)
}
