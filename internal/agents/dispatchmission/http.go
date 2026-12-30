package dispatchmission

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mkubasz/agentink/internal/agents/domain/hostlaunch"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// HandlePreview serves POST /v1/projects/{slug}/missions/preview and POST /v1/missions/preview.
func (h *Handler) HandlePreview(w http.ResponseWriter, r *http.Request) {
	var req api.MissionPreviewRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.Preview(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleLaunch serves POST /v1/projects/{slug}/missions and POST /v1/missions.
func (h *Handler) HandleLaunch(w http.ResponseWriter, r *http.Request) {
	var req api.LaunchMissionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	view, created, err := h.Launch(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}

	httpapi.WriteJSON(w, status, view)
}

// HandleList serves GET /v1/missions (?project=&status=&limit=).
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0

	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			httpapi.WriteError(w, http.StatusBadRequest, errors.New("dispatchmission: limit must be a positive integer"))

			return
		}

		limit = n
	}

	rows := h.List(mission.Filter{
		Project: q.Get("project"),
		Status:  q.Get("status"),
		Limit:   limit,
	})

	httpapi.WriteJSON(w, http.StatusOK, rows)
}

// HandleFocus serves POST /v1/missions/{id}/focus.
func (h *Handler) HandleFocus(w http.ResponseWriter, r *http.Request) {
	resp, err := h.Focus(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleSendInput serves POST /v1/missions/{id}/input.
func (h *Handler) HandleSendInput(w http.ResponseWriter, r *http.Request) {
	var req api.SendMissionInputRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.SendInput(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleStop serves POST /v1/missions/{id}/stop.
func (h *Handler) HandleStop(w http.ResponseWriter, r *http.Request) {
	view, err := h.Stop(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, view)
}

// HandleRegister serves POST /v1/missions/register (Unix socket only).
func (h *Handler) HandleRegister(w http.ResponseWriter, r *http.Request) {
	var req api.RegisterMissionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.Register(r.Context(), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	status := http.StatusOK
	if resp.Created {
		status = http.StatusCreated
	}

	httpapi.WriteJSON(w, status, resp)
}

// HandleReopen serves POST /v1/missions/{id}/reopen.
func (h *Handler) HandleReopen(w http.ResponseWriter, r *http.Request) {
	var req api.ReopenMissionRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	}

	view, err := h.Reopen(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeMissionError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, view)
}

func writeMissionError(w http.ResponseWriter, err error) {
	var held *mission.FolderHeldError

	switch {
	case errors.As(err, &held):
		httpapi.WriteJSON(w, http.StatusConflict, api.Error{Error: err.Error(), MissionID: held.MissionID})
	case errors.Is(err, runtime.ErrLaunchDisabled):
		httpapi.WriteError(w, http.StatusForbidden, err)
	case errors.Is(err, ErrProjectNotFound), errors.Is(err, runtime.ErrMissionNotFound), errors.Is(err, runtime.ErrUnknownHost):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, runtime.ErrMaxActiveMissions), errors.Is(err, runtime.ErrMissionNotActive),
		errors.Is(err, runtime.ErrMissionAlreadyActive), errors.Is(err, runtime.ErrMissionTerminal),
		errors.Is(err, runtime.ErrMissionNotWaiting), errors.Is(err, runtime.ErrEndUnconfirmed),
		errors.Is(err, runtime.ErrEndConfirmed), errors.Is(err, runtime.ErrLaunchUnanswered),
		errors.Is(err, mission.ErrWorktreeMissing), errors.Is(err, mission.ErrPrepNotFailed), hostlaunch.Conflict(err):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, mission.ErrWorktreeForSpec), errors.Is(err, mission.ErrWorktreeOnMachine),
		errors.Is(err, mission.ErrDependentRequiresWorktree), errors.Is(err, mission.ErrHostQueueUnsupported),
		errors.Is(err, gitworktree.ErrNotARepository), errors.Is(err, gitworktree.ErrNoCommit):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, runtime.ErrRuntimeUnavailable):
		httpapi.WriteError(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, runtime.ErrEmptyPrompt), errors.Is(err, runtime.ErrPromptTooLarge),
		errors.Is(err, runtime.ErrBadIdempotencyKey), errors.Is(err, runtime.ErrUnknownProfile),
		errors.Is(err, runtime.ErrForbiddenFlag), errors.Is(err, runtime.ErrInvalidCwd),
		errors.Is(err, runtime.ErrBadTarget), errors.Is(err, runtime.ErrNoTarget),
		errors.Is(err, runtime.ErrEmptyRequeue), errors.Is(err, mission.ErrInvalidDependency),
		errors.Is(err, mission.ErrBadSchedule), errors.Is(err, mission.ErrAutoExitRequiresSkipPermissions):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
