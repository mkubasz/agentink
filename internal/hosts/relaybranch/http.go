package relaybranch

import (
	"context"
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// HandleRelease serves POST /v1/missions/{id}/push/release: exactly the findings
// the panel showed, or none to try a failed branch again.
func (h *Handler) HandleRelease(w http.ResponseWriter, r *http.Request) {
	var req api.PushReleaseRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	id := r.PathValue("id")
	h.answer(r.Context(), w, id, h.Release(r.Context(), Release{MissionID: id, Findings: req.Findings}))
}

// HandleDrop serves POST /v1/missions/{id}/push/drop: the owner does not want
// the commit shown out.
func (h *Handler) HandleDrop(w http.ResponseWriter, r *http.Request) {
	var req api.PushDropRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	id := r.PathValue("id")
	h.answer(r.Context(), w, id, h.Drop(r.Context(), Drop{MissionID: id, Commit: req.Commit}))
}

func (h *Handler) answer(ctx context.Context, w http.ResponseWriter, id string, err error) {
	switch {
	case errors.Is(err, ErrNoBranch):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrChanged), errors.Is(err, ErrSpecFile):
		httpapi.WriteError(w, http.StatusConflict, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		m, merr := h.missions.Mission(ctx, id)
		if merr != nil {
			httpapi.WriteError(w, http.StatusNotFound, merr)

			return
		}

		httpapi.WriteJSON(w, http.StatusAccepted, h.View(m.Project, m.SpecID, id))
	}
}
