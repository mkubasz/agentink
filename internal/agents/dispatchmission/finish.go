package dispatchmission

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// finishTimeout bounds explicit mission completion after detaching from the
// caller's HTTP context so self-kill from inside the mission's Rex pane
// completes cleanly (ADR 0077).
var finishTimeout = 15 * time.Second

// Finish explicitly completes a running local mission cleanly (exit_code: 0),
// detaching from ctx before closing the Rex pane so `agentink-cli mission finish`
// invoked inside the mission's own pane finishes cleanly even when block.close
// drops the socket. Falls back to MissionStopped{EndUnconfirmed: true} if
// Runtime.Stop fails.
func (h *Handler) Finish(ctx context.Context, missionID string) (api.MissionView, error) {
	if _, _, err := h.decideFinish(missionID); err != nil {
		return api.MissionView{}, err
	}

	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()

	release, err := h.missions.Claim(finishCtx, missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	defer release()

	m, dec, err := h.decideFinish(missionID)
	if err != nil {
		return api.MissionView{}, err
	}

	var stopErr error
	if dec.CallRuntimeStop {
		stopErr = h.runtime.Stop(finishCtx, mission.HandleFromView(m))
	}

	end := gitrepo.ReadState(finishCtx, m.Cwd)
	endState := mission.EndState{EndCommit: end.Head, EndDirty: end.Dirty}

	streamProj := mission.StreamProject(m.Project)
	if stopErr != nil {
		stopped := mission.StoppedData{
			MissionID:      m.MissionID,
			Reason:         fmt.Sprintf("finish could not close runtime: %v", stopErr),
			EndUnconfirmed: true,
			EndState:       endState,
		}
		if err := h.publish(finishCtx, streamProj, m.MissionID, mission.EventMissionStopped, stopped); err != nil {
			return api.MissionView{}, err
		}

		h.signalDispatch()

		updated, _ := h.missions.Get(missionID)

		return updated, nil
	}

	dec.Finished.EndState = endState
	if err := h.publish(finishCtx, streamProj, m.MissionID, mission.EventMissionFinished, dec.Finished); err != nil {
		return api.MissionView{}, err
	}

	h.signalDispatch()

	updated, _ := h.missions.Get(missionID)

	return updated, nil
}

func (h *Handler) decideFinish(missionID string) (api.MissionView, mission.FinishDecision, error) {
	m, ok := h.missions.Get(missionID)
	dec, err := mission.DecideFinish(m, ok, h.enableLaunch, h.runtime != nil)

	return m, dec, err
}

// HandleFinish serves POST /v1/missions/{id}/finish.
func (h *Handler) HandleFinish(w http.ResponseWriter, r *http.Request) {
	view, err := h.Finish(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, view)
}
