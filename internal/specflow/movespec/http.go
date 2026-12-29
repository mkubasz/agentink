package movespec

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// ServeHTTP handles POST /v1/projects/{slug}/specs/{id}/move.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req api.MoveSpecRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	detail, err := h.Handle(r.Context(), r.PathValue("slug"), r.PathValue("id"), req)

	var refused *domain.CheckRefusedError

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, detail)
	case errors.As(err, &refused):
		httpapi.WriteJSON(w, http.StatusConflict, refused.Refusal)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrGuardOpenCriticalQuestions), errors.Is(err, domain.ErrInvalidWorkflow):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrBadColumn), errors.Is(err, domain.ErrBadStatus),
		errors.Is(err, domain.ErrDisallowedTransition), errors.Is(err, domain.ErrGuardNoteRequired),
		errors.Is(err, domain.ErrMultilineLog), errors.Is(err, domain.ErrEmptyLogMessage),
		errors.Is(err, domain.ErrPathEscape), errors.Is(err, domain.ErrBadOrigin), errors.Is(err, domain.ErrNotACheckout):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
