package withdrawquestion

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// ServeHTTP handles POST /v1/questions/{id}/withdraw. The body is optional.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !idRe.MatchString(id) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("withdrawquestion: a question id is a 26-character ULID"))

		return
	}

	var req api.WithdrawQuestionRequest
	if r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	}

	q, err := h.Handle(r.Context(), id, req)

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, q)
	case errors.Is(err, ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrNotPending):
		httpapi.WriteError(w, http.StatusConflict, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
