// Package listhosts is the slice behind `agentink-cli host ls` and the panel's machines.
package listhosts

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Links adds what a machine's link knows of it.
type Links interface{ Fill(h *api.Host) }

// Handler lists machines.
type Handler struct {
	hosts *domain.Hosts
	links Links
}

// New wires the slice.
func New(hosts *domain.Hosts, links Links) *Handler { return &Handler{hosts: hosts, links: links} }

// ServeHTTP handles GET /v1/hosts.
func (h *Handler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	list := h.hosts.List()
	for i := range list {
		h.links.Fill(&list[i])
	}

	httpapi.WriteJSON(w, http.StatusOK, api.HostsResponse{Hosts: list})
}
