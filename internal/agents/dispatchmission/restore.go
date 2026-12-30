package dispatchmission

import (
	"context"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
)

// Restore puts the missions that waited when the hub went down back in the queue. The
// hub calls it once its listeners are bound and before it serves them: a second hub
// on the same data folder does not get that far, and starts nothing.
// While launching is off they stay as they are, for a start with it on.
// Any pre-clarification run interrupted by a hub restart transitions deterministically
// to prep_failed and is never auto-restarted on boot (ADR 0077).
func (h *Handler) Restore() {
	if h.dispatchNotify == nil {
		return
	}

	type interrupted struct {
		project, missionID, roundID string
	}

	var failedPrep []interrupted

	h.mu.Lock()

	h.queue = nil
	for _, order := range h.missions.Waiting() {
		h.queue = append(h.queue, queuedMission{QueuedData: order, restored: true})

		if order.PreClarify {
			if cur, ok := h.missions.Get(order.MissionID); ok && (cur.PrepState == mission.PrepStatePreClarifying || cur.PrepState == "") {
				failedPrep = append(failedPrep, interrupted{
					project:   mission.StreamProject(order.Project),
					missionID: order.MissionID,
					roundID:   cur.PrepRoundID,
				})
			}
		}
	}

	h.mu.Unlock()

	if len(failedPrep) > 0 {
		pubCtx, cancel := context.WithTimeout(context.Background(), postLaunchTimeout)
		defer cancel()

		for _, it := range failedPrep {
			_ = h.publish(pubCtx, it.project, it.missionID, mission.EventMissionPrepFailed, mission.PrepFailedData{
				MissionID: it.missionID,
				RoundID:   it.roundID,
				Reason:    "interrupted during hub restart",
			})
		}
	}

	select {
	case h.askNotify <- struct{}{}:
	default:
	}

	h.signalDispatch()
}

// askForLife asks Rex for a sign of life for the restored missions; its first answer
// lets the queue start them.
func (h *Handler) askForLife(ctx context.Context) {
	h.mu.Lock()
	waits := !h.answered && slices.ContainsFunc(h.queue, func(q queuedMission) bool { return q.restored })
	h.mu.Unlock()

	if !waits {
		return
	}

	if rt, ok := h.runtime.(runtime.Answerer); ok {
		askCtx, cancel := context.WithTimeout(ctx, askTimeout)
		defer cancel()

		if rt.Answers(askCtx) != nil {
			return
		}
	}

	h.mu.Lock()
	h.answered = true
	h.mu.Unlock()

	h.signalDispatch()
}
