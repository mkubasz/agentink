package modulemap

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/projects/domain"
)

// HandleGet serves GET /v1/projects/{slug}/modules.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	resp, err := h.Get(r.PathValue("slug"))
	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandlePut serves PUT /v1/projects/{slug}/modules. Only the panel's listener
// routes it (ADR 0021).
func (h *Handler) HandlePut(w http.ResponseWriter, r *http.Request) {
	var cmd Command
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.Set(r.Context(), r.PathValue("slug"), cmd)
	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrStale):
		httpapi.WriteError(w, http.StatusConflict, err)
	case domain.IsModuleError(err):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
