package dispatchmission

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	defaultAskEvery = 30 * time.Second
	askTimeout      = 5 * time.Second
)

// Release is the owner's word that the agent of an ended mission is gone: its folder
// is free, and the mission can be reopened.
func (h *Handler) Release(ctx context.Context, missionID string) (api.MissionView, error) {
	release, err := h.missions.Claim(ctx, missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	defer release()

	m, ok := h.missions.Get(missionID)
	if err := mission.DecideRelease(m, ok, h.enableLaunch); err != nil {
		return api.MissionView{}, err
	}

	h.mu.Lock()
	_, opening := h.opening[missionID]
	h.mu.Unlock()

	if opening {
		return api.MissionView{}, runtime.ErrLaunchUnanswered
	}

	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancel()

	if err := h.confirmEnd(pubCtx, missionID, mission.EndConfirmedByOwner); err != nil {
		return api.MissionView{}, err
	}

	return h.shown(missionID), nil
}

// HandleRelease serves POST /v1/missions/{id}/release.
func (h *Handler) HandleRelease(w http.ResponseWriter, r *http.Request) {
	view, err := h.Release(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, view)
}

// confirmEnd says that the agent of an ended mission is gone. The caller holds the
// mission's claim, or Rex still opens its pane: nobody reopens it meanwhile.
func (h *Handler) confirmEnd(ctx context.Context, missionID, by string) error {
	m, _ := h.missions.Get(missionID)
	if !m.EndUnconfirmed {
		return nil
	}

	if err := h.publish(ctx, mission.StreamProject(m.Project), missionID, mission.EventMissionEndConfirmed, mission.MissionEndConfirmedData{
		MissionID: missionID, By: by,
	}); err != nil {
		return err
	}

	h.signalDispatch()

	return nil
}

// closeLate closes the pane of a mission that ended while Rex opened it. A pane that
// stays is written down, so that Rex can be asked about it.
func (h *Handler) closeLate(ctx context.Context, project, missionID string, handle runtime.LaunchHandle) {
	h.lateEnd(ctx, project, missionID, handle, h.runtime.Stop(ctx, handle))
}

// lateEnd writes down what Rex said when it was asked to close that pane.
func (h *Handler) lateEnd(ctx context.Context, project, missionID string, handle runtime.LaunchHandle, stopErr error) {
	if stopErr == nil {
		_ = h.confirmEnd(ctx, missionID, mission.EndConfirmedByRex)

		return
	}

	if m, _ := h.missions.Get(missionID); len(m.Handle) == 0 {
		_ = h.publish(ctx, project, missionID, mission.EventMissionRunning, mission.MissionRunningData{
			MissionID: missionID, RuntimeKind: handle.RuntimeKind, Handle: handle.Clone().Data,
		})
	}
}

// askLoop asks Rex again while a mission waits for its word: whether it is there at
// all after a restart of the hub, and whether an agent still keeps a folder.
func (h *Handler) askLoop(ctx context.Context) {
	ticker := time.NewTicker(h.askEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-h.askNotify:
		}

		h.askForLife(ctx)

		for _, id := range h.unsureHolders() {
			h.askAbout(ctx, id)
		}
	}
}

// unsureHolders are the ended missions that somebody waits for.
func (h *Handler) unsureHolders() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.queue) == 0 {
		return nil
	}

	holders := map[string]struct{}{}

	for _, wait := range h.waitsLocked() {
		if wait.Reason == mission.WaitsForUnsureFolder {
			holders[wait.MissionID] = struct{}{}
		}
	}

	return slices.Sorted(maps.Keys(holders))
}

// askAbout asks Rex whether the pane of an ended mission still has its agent. Without
// a handle there is nothing to ask about: the hub does not guess.
func (h *Handler) askAbout(ctx context.Context, missionID string) {
	asked, _ := h.missions.Get(missionID)
	if len(asked.Handle) == 0 {
		return
	}

	askCtx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	res, err := h.runtime.Inspect(askCtx, mission.HandleFromView(asked))
	if err != nil || !runtime.InspectSaysOver(res) {
		return
	}

	release, err := h.missions.Claim(ctx, missionID)
	if err != nil {
		return
	}

	defer release()

	if now, _ := h.missions.Get(missionID); !maps.Equal(now.Handle, asked.Handle) {
		return // it has got another pane since
	}

	pubCtx, cancelPub := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
	defer cancelPub()

	_ = h.confirmEnd(pubCtx, missionID, mission.EndConfirmedByRex)
}
