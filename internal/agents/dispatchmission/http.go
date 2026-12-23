package dispatchmission

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mkubasz/agentink/internal/agents/domain"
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

	rows := h.List(domain.MissionFilter{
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
	var held *domain.FolderHeldError

	switch {
	case errors.As(err, &held):
		httpapi.WriteJSON(w, http.StatusConflict, api.Error{Error: err.Error(), MissionID: held.MissionID})
	case errors.Is(err, domain.ErrLaunchDisabled):
		httpapi.WriteError(w, http.StatusForbidden, err)
	case errors.Is(err, ErrProjectNotFound), errors.Is(err, domain.ErrMissionNotFound), errors.Is(err, domain.ErrUnknownHost):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrMaxActiveMissions), errors.Is(err, domain.ErrMissionNotActive),
		errors.Is(err, domain.ErrMissionAlreadyActive), errors.Is(err, domain.ErrMissionTerminal),
		errors.Is(err, domain.ErrMissionNotWaiting), errors.Is(err, domain.ErrEndUnconfirmed),
		errors.Is(err, domain.ErrEndConfirmed), errors.Is(err, domain.ErrLaunchUnanswered),
		errors.Is(err, domain.ErrWorktreeMissing), hostConflict(err):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrWorktreeForSpec), errors.Is(err, domain.ErrWorktreeOnMachine),
		errors.Is(err, gitworktree.ErrNotARepository), errors.Is(err, gitworktree.ErrNoCommit):
		httpapi.WriteError(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, domain.ErrRuntimeUnavailable):
		httpapi.WriteError(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, domain.ErrEmptyPrompt), errors.Is(err, domain.ErrPromptTooLarge),
		errors.Is(err, domain.ErrBadIdempotencyKey), errors.Is(err, domain.ErrUnknownProfile),
		errors.Is(err, domain.ErrForbiddenFlag), errors.Is(err, domain.ErrInvalidCwd),
		errors.Is(err, domain.ErrBadTarget), errors.Is(err, domain.ErrNoTarget),
		errors.Is(err, domain.ErrEmptyRequeue):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
