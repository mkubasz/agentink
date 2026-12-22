// Package selectworld is the slice that reads and changes the active world over HTTP.
package selectworld

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/worlds/domain"
)

const maxBodyBytes = 1 << 10

// ErrUnknownWorld is returned for a world that is not defined.
var ErrUnknownWorld = errors.New("selectworld: unknown world")

// Publisher appends an event and fans it out.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// View is the body of GET and PUT /v1/world.
type View struct {
	World      string    `json:"world"`
	SelectedAt time.Time `json:"selected_at,omitzero"`
	Worlds     []string  `json:"worlds"`
}

// Request is the body of PUT /v1/world.
type Request struct {
	World string `json:"world"`
}

// Handler serves GET and PUT /v1/world.
type Handler struct {
	bus Publisher
	sel *domain.Selection
	now func() time.Time
}

// New returns a handler over the selection projection. A nil clock uses time.Now.
func New(bus Publisher, sel *domain.Selection, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, sel: sel, now: now}
}

func (h *Handler) view() View {
	cur := h.sel.Current()

	return View{World: cur.World, SelectedAt: cur.SelectedAt, Worlds: domain.Known()}
}

// HandleGet reports the active world and the defined worlds.
func (h *Handler) HandleGet(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.view())
}

// HandlePut makes one defined world active and emits WorldSelected when it changed.
func (h *Handler) HandlePut(w http.ResponseWriter, r *http.Request) {
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("selectworld: bad body: %w", err))

		return
	}

	id, ok := domain.Normalize(req.World)
	if !ok || req.World == "" {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: %q", ErrUnknownWorld, req.World))

		return
	}

	if h.sel.Current().World != id {
		data, err := json.Marshal(map[string]string{"world": id})
		if err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)

			return
		}

		now := h.now().UTC()
		if err := h.bus.Publish(r.Context(), eventlog.Envelope{
			ID: eventlog.NewID(now), Type: domain.EventWorldSelected, At: now, Project: domain.HubProject, Subject: "world", Rev: 1, Data: data,
		}); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)

			return
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, h.view())
}
