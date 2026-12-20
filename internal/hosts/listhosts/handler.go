// Package listhosts is the slice behind `ink host ls` and the panel's machines.
package listhosts

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Handler lists machines.
type Handler struct{ hosts *domain.Hosts }

// New wires the slice.
func New(hosts *domain.Hosts) *Handler { return &Handler{hosts: hosts} }

// ServeHTTP handles GET /v1/hosts.
func (h *Handler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, api.HostsResponse{Hosts: h.hosts.List()})
}
