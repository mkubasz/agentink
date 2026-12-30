package dispatchmission

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Requeue changes what a waiting mission waits for. The mission keeps its id, its
// key and its place. The queue decides whether it still waits, not a page.
func (h *Handler) Requeue(ctx context.Context, missionID string, req api.RequeueMissionRequest) (api.MissionView, error) {
	if err := h.validateRequeue(req); err != nil {
		return api.MissionView{}, err
	}

	if _, err := h.requeueTarget(missionID, req, false); err != nil {
		return api.MissionView{}, err
	}

	if h.beforeClaimHook != nil {
		h.beforeClaimHook()
	}

	// Stop has the mission's claim before the queue passes the mission by.
	release, ok := h.missions.TryEnd(missionID)
	if !ok {
		return api.MissionView{}, runtime.ErrMissionNotWaiting
	}

	defer release()

	// Re-read and re-validate under Claim so concurrent RetryPrep / Stop cannot
	// operate on stale mission state.
	cur, err := h.requeueTarget(missionID, req, true)
	if err != nil {
		return api.MissionView{}, err
	}

	say, err := h.buildRequeuedData(ctx, missionID, cur, req)
	if err != nil {
		return api.MissionView{}, err
	}

	if err := h.changeWaiting(ctx, say); err != nil {
		return api.MissionView{}, err
	}

	if req.RetryPrep {
		if order, waits := h.waitingOrder(missionID); waits {
			h.startPrep(ctx, order)
		}
	}

	h.signalDispatch()

	return h.shown(missionID), nil
}

func (h *Handler) requeueTarget(missionID string, req api.RequeueMissionRequest, requireQueued bool) (api.MissionView, error) {
	cur, known := h.missions.Get(missionID)
	if !known {
		return api.MissionView{}, runtime.ErrMissionNotFound
	}

	if requireQueued && cur.Status != mission.MissionStatusQueued {
		return api.MissionView{}, runtime.ErrMissionNotWaiting
	}

	if req.RetryPrep && cur.PrepState != mission.PrepStateFailed {
		return api.MissionView{}, mission.ErrPrepNotFailed
	}

	return cur, nil
}

func (h *Handler) validateRequeue(req api.RequeueMissionRequest) error {
	if !h.enableLaunch {
		return runtime.ErrLaunchDisabled
	}

	if req.NotBefore != nil && req.ClearNotBefore {
		return mission.ErrBadSchedule
	}

	if req.ShareFolder && req.Worktree {
		return runtime.ErrEmptyRequeue
	}

	if !req.ShareFolder && !req.Worktree && req.NotBefore == nil && !req.ClearNotBefore && !req.RetryPrep {
		return runtime.ErrEmptyRequeue
	}

	return nil
}

func (h *Handler) buildRequeuedData(ctx context.Context, missionID string, cur api.MissionView, req api.RequeueMissionRequest) (mission.RequeuedData, error) {
	var notBefore *time.Time

	if req.NotBefore != nil {
		t := req.NotBefore.UTC()
		notBefore = &t
	}

	say := mission.RequeuedData{
		MissionID:      missionID,
		ShareFolder:    req.ShareFolder,
		NotBefore:      notBefore,
		ClearNotBefore: req.ClearNotBefore,
		RetryPrep:      req.RetryPrep,
	}

	if req.Worktree {
		order, waits := h.waitingOrder(missionID)
		if !waits {
			return mission.RequeuedData{}, runtime.ErrMissionNotWaiting
		}

		wt, err := h.planWorktree(ctx, order)
		if err != nil { // outside the queue's lock: git may take its time
			return mission.RequeuedData{}, err
		}

		say.Worktree, say.Cwd = wt.Worktree, wt.Cwd
	}

	if req.RetryPrep && cur.PrepRoundID != "" && h.prepQuestions != nil {
		if err := h.prepQuestions.WithdrawRound(ctx, mission.StreamProject(cur.Project), cur.PrepRoundID); err != nil {
			return mission.RequeuedData{}, err
		}
	}

	return say, nil
}

func (h *Handler) waitingOrder(missionID string) (mission.QueuedData, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	i := h.waitingLocked(missionID)
	if i < 0 {
		return mission.QueuedData{}, false
	}

	return h.queue[i].QueuedData, true
}

// waitingLocked is the mission's place in the queue; -1 when it does not wait.
func (h *Handler) waitingLocked(missionID string) int {
	if h.closed {
		return -1
	}

	return slices.IndexFunc(h.queue, func(q queuedMission) bool { return q.MissionID == missionID })
}

func (h *Handler) changeWaiting(ctx context.Context, say mission.RequeuedData) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	i := h.waitingLocked(say.MissionID)
	if i < 0 {
		return runtime.ErrMissionNotWaiting
	}

	changed := h.queue[i].Requeued(say)
	if changed.ShareFolder == h.queue[i].ShareFolder && changed.Cwd == h.queue[i].Cwd &&
		sameTimePtr(changed.NotBefore, h.queue[i].NotBefore) && !say.RetryPrep {
		return nil // a second press
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.publish(pubCtx, mission.StreamProject(changed.Project), say.MissionID, mission.EventMissionRequeued, say); err != nil {
		return err
	}

	h.queue[i].QueuedData = changed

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

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Equal(*b)
}
