package dispatchmission

import (
	"context"
	"net/http"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Requeue changes what a waiting mission waits for. The mission keeps its id, its
// key and its place. The queue decides whether it still waits, not a page.
func (h *Handler) Requeue(ctx context.Context, missionID string, req api.RequeueMissionRequest) (api.MissionView, error) {
	if !h.enableLaunch {
		return api.MissionView{}, runtime.ErrLaunchDisabled
	}

	if req.ShareFolder == req.Worktree {
		return api.MissionView{}, runtime.ErrEmptyRequeue
	}

	if _, known := h.missions.Get(missionID); !known {
		return api.MissionView{}, runtime.ErrMissionNotFound
	}

	// Stop has the mission's claim before the queue passes the mission by.
	release, ok := h.missions.TryEnd(missionID)
	if !ok {
		return api.MissionView{}, runtime.ErrMissionNotWaiting
	}

	defer release()

	say := mission.MissionRequeuedData{MissionID: missionID, ShareFolder: req.ShareFolder}

	if req.Worktree {
		order, waits := h.waitingOrder(missionID)
		if !waits {
			return api.MissionView{}, runtime.ErrMissionNotWaiting
		}

		var err error
		if say, err = h.planWorktree(ctx, order); err != nil { // outside the queue's lock: git may take its time
			return api.MissionView{}, err
		}
	}

	if err := h.changeWaiting(ctx, say); err != nil {
		return api.MissionView{}, err
	}

	h.signalDispatch()

	return h.shown(missionID), nil
}

func (h *Handler) waitingOrder(missionID string) (mission.MissionQueuedData, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	i := h.waitingLocked(missionID)
	if i < 0 {
		return mission.MissionQueuedData{}, false
	}

	return h.queue[i].MissionQueuedData, true
}

// waitingLocked is the mission's place in the queue; -1 when it does not wait.
func (h *Handler) waitingLocked(missionID string) int {
	if h.closed {
		return -1
	}

	return slices.IndexFunc(h.queue, func(q queuedMission) bool { return q.MissionID == missionID })
}

func (h *Handler) changeWaiting(ctx context.Context, say mission.MissionRequeuedData) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	i := h.waitingLocked(say.MissionID)
	if i < 0 {
		return runtime.ErrMissionNotWaiting
	}

	changed := h.queue[i].Requeued(say)
	if changed.ShareFolder == h.queue[i].ShareFolder && changed.Cwd == h.queue[i].Cwd {
		return nil // a second press
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, mission.StreamProject(changed.Project), say.MissionID, mission.EventMissionRequeued, say); err != nil {
		return err
	}

	h.queue[i].MissionQueuedData = changed

	return nil
}

// HandleRequeue serves POST /v1/missions/{id}/requeue.
func (h *Handler) HandleRequeue(w http.ResponseWriter, r *http.Request) {
	var req api.RequeueMissionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	view, err := h.Requeue(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, view)
}
