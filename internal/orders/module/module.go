// Package module wires the orders context: its HTTP routes (ADR 0052). The
// context has no projection or reaction; the owner's orders live in a store
// behind the manage slice.
package module

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/bus"
)

// Routes is the manage slice as the module sees it: it adds the /v1/orders*
// routes and passes every write route through wrapWrite when that is not nil.
type Routes interface {
	RegisterRoutes(mux *http.ServeMux, wrapWrite func(http.Handler) http.Handler)
}

// Deps is what the orders context needs from the rest of the hub.
type Deps struct {
	Handler Routes
	// Guard protects the write routes on the loopback TCP surface (ADR 0013);
	// nil leaves them open.
	Guard func(http.Handler) http.Handler
}

// Module is the orders context.
type Module struct {
	handler Routes
	guard   func(http.Handler) http.Handler
}

// New builds the module around the already built manage slice.
func New(d Deps) *Module { return &Module{handler: d.Handler, guard: d.Guard} }

// RegisterProjections is empty: orders keep their state in a store, not in a projection.
func (m *Module) RegisterProjections(*bus.Bus) {}

// RegisterReactions is empty: orders react to no event.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds the orders routes without a guard (the Unix socket).
func (m *Module) RegisterRoutes(mux *http.ServeMux) { m.handler.RegisterRoutes(mux, nil) }

// RegisterGuardedRoutes adds the orders routes with every write behind the
// launch guard (the loopback TCP surface).
func (m *Module) RegisterGuardedRoutes(mux *http.ServeMux) {
	if m.guard == nil {
		m.handler.RegisterRoutes(mux, nil)

		return
	}

	m.handler.RegisterRoutes(mux, m.guard)
}

// Close has nothing to release: the manage slice starts no worker.
func (m *Module) Close() error { return nil }
