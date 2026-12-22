package enrollhost

import (
	"errors"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// HandleAdd serves POST /v1/hosts; listen returns the hub's port for machines.
func (h *Handler) HandleAdd(listen func() string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req api.AddHostRequest
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}

		code, err := h.Add(r.Context(), Add{Name: req.Name, SSH: req.SSH, Projects: req.Projects})
		if err != nil {
			writeError(w, err)

			return
		}

		httpapi.WriteJSON(w, http.StatusCreated, api.AddHostResponse{
			Host: h.hosts.View(req.Name), Code: code.Secret,
			ExpiresAt: code.ExpiresAt.UTC().Format(time.RFC3339), Listen: listen(),
		})
	}
}

// HandleAllow serves POST /v1/hosts/{name}/projects/{slug}.
func (h *Handler) HandleAllow(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := h.Allow(r.Context(), name, r.PathValue("slug")); err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, h.hosts.View(name))
}

// HandleAddress serves POST /v1/hosts/{name}/ssh.
func (h *Handler) HandleAddress(w http.ResponseWriter, r *http.Request) {
	var req api.HostAddressRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	name := r.PathValue("name")
	if err := h.SetAddress(r.Context(), name, req.SSH); err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, h.hosts.View(name))
}

// HandleRevoke serves DELETE /v1/hosts/{name}; ?stop=true ends its missions first.
func (h *Handler) HandleRevoke(w http.ResponseWriter, r *http.Request) {
	if err := h.Revoke(r.Context(), r.PathValue("name"), r.URL.Query().Get("stop") == "true"); err != nil {
		writeError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError

	switch {
	case errors.Is(err, domain.ErrBadName), errors.Is(err, domain.ErrBadAddress):
		code = http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrNoProject):
		code = http.StatusNotFound
	case errors.Is(err, domain.ErrLive):
		code = http.StatusConflict
	}

	httpapi.WriteError(w, code, err)
}
