// Package module wires the worlds context: the world selection projection and
// the GET and PUT /v1/world routes (ADR 0052).
package module

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/worlds/domain"
	"github.com/mkubasz/agentink/internal/worlds/selectworld"
)

// Deps is what worlds needs from the rest of the hub.
type Deps struct {
	Bus selectworld.Publisher
	// Guard wraps the PUT of the loopback TCP surface (ADR 0013); nil leaves it bare.
	Guard func(http.Handler) http.Handler
}

// Module is the worlds context.
type Module struct {
	selection *domain.Selection
	handler   *selectworld.Handler
	guard     func(http.Handler) http.Handler
}

// New builds the projection and the slice.
func New(d Deps) *Module {
	sel := domain.NewSelection()

	return &Module{selection: sel, handler: selectworld.New(d.Bus, sel, nil), guard: d.Guard}
}

// Seed gives the selection the profile's recorded world until the first selection event.
func (m *Module) Seed(world string) { m.selection.Seed(world) }

// RegisterProjections subscribes the selection, which only reads WorldSelected.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("worlds.selection", m.selection.Apply, domain.EventWorldSelected)
}

// RegisterReactions is empty: choosing a world has no side effect.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds GET and PUT /v1/world, the PUT bare (Unix socket).
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/world", http.HandlerFunc(m.handler.HandleGet))
	mux.Handle("PUT /v1/world", http.HandlerFunc(m.handler.HandlePut))
}

// RegisterWebRoutes adds GET /v1/world and the PUT behind the guard (loopback TCP).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/world", http.HandlerFunc(m.handler.HandleGet))

	put := http.Handler(http.HandlerFunc(m.handler.HandlePut))
	if m.guard != nil {
		put = m.guard(put)
	}

	mux.Handle("PUT /v1/world", put)
}

// Close has nothing to release.
func (m *Module) Close() error { return nil }
