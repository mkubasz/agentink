package cleanworktree

import (
	"errors"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// HandleRemove is DELETE /v1/missions/{id}/worktree; ?ignored=ok confirms the ignored
// files that the last answer listed.
func (h *Handler) HandleRemove(w http.ResponseWriter, r *http.Request) {
	// Git may take longer than the server gives an answer.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	view, err := h.Remove(r.Context(), Remove{MissionID: r.PathValue("id"), IgnoredSeen: r.URL.Query().Get("ignored") == "ok"})

	kept, refused := errors.AsType[*domain.WorktreeKeptError](err)

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, view)
	case refused:
		httpapi.WriteJSON(w, http.StatusConflict, kept.WorktreeRefusal)
	case errors.Is(err, domain.ErrMissionNotFound), errors.Is(err, domain.ErrNoWorktree):
		httpapi.WriteError(w, http.StatusNotFound, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
