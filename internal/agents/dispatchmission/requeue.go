package dispatchmission

import (
	"context"
	"net/http"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Requeue changes what a waiting mission waits for. The mission keeps its id, its
// key and its place. The queue decides whether it still waits, not a page.
func (h *Handler) Requeue(ctx context.Context, missionID string, req api.RequeueMissionRequest) (api.MissionView, error) {
	if !h.enableLaunch {
		return api.MissionView{}, domain.ErrLaunchDisabled
	}

	if !req.ShareFolder {
		return api.MissionView{}, domain.ErrEmptyRequeue
	}

	if _, known := h.missions.Get(missionID); !known {
		return api.MissionView{}, domain.ErrMissionNotFound
	}

	// Stop has the mission's claim before the queue passes the mission by.
	release, ok := h.missions.TryEnd(missionID)
	if !ok {
		return api.MissionView{}, domain.ErrMissionNotWaiting
	}

	defer release()

	if err := h.shareFolder(ctx, missionID); err != nil {
		return api.MissionView{}, err
	}

	h.signalDispatch()

	return h.shown(missionID), nil
}

func (h *Handler) shareFolder(ctx context.Context, missionID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	i := slices.IndexFunc(h.queue, func(q queuedMission) bool { return q.MissionID == missionID })
	if i < 0 || h.closed {
		return domain.ErrMissionNotWaiting
	}

	if h.queue[i].ShareFolder {
		return nil
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, domain.StreamProject(h.queue[i].Project), missionID, domain.EventMissionRequeued, domain.MissionRequeuedData{
		MissionID: missionID, ShareFolder: true,
	}); err != nil {
		return err
	}

	h.queue[i].ShareFolder = true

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
