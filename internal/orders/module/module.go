// Package module wires the orders context: its CRUD HTTP routes and the
// owner-only improvement runs slice (ADR 0052, ADR 0075, ADR 0076).
package module

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/bus"
)

// Routes is the manage slice as the module sees it: RegisterRoutes adds the
// /v1/orders* routes (wrapping writes with wrapWrite on the web surface), and
// RegisterSocketRoutes adds the Unix-socket surface where ord-improve-judge is
// read-only for agents (ADR 0075).
type Routes interface {
	RegisterRoutes(mux *http.ServeMux, wrapWrite func(http.Handler) http.Handler)
	RegisterSocketRoutes(mux *http.ServeMux)
}

// ImproveRoutes is the owner-only improvement runs slice (ADR 0075).
type ImproveRoutes interface {
	RegisterRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler)
	ActiveCount() int
	Close()
}

// Deps is what the orders context needs from the rest of the hub.
type Deps struct {
	Handler Routes
	// Improve serves /v1/improve/* on the web surface only; nil omits those routes.
	Improve ImproveRoutes
	// Guard protects the write and owner-only routes on the web surface (ADR 0013, ADR 0076);
	// nil leaves them open.
	Guard func(http.Handler) http.Handler
}

// Module is the orders context.
type Module struct {
	handler Routes
	improve ImproveRoutes
	guard   func(http.Handler) http.Handler
}

// New builds the module around the manage and optional improve slices.
func New(d Deps) *Module {
	return &Module{handler: d.Handler, improve: d.Improve, guard: d.Guard}
}

// RegisterProjections is empty: orders keep their state in stores, not in a projection.
func (m *Module) RegisterProjections(*bus.Bus) {}

// RegisterReactions is empty: orders react to no event.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds the Unix socket routes: orders CRUD with ord-improve-judge
// protected against agent writes. /v1/improve/* is omitted so agents receive 404.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	m.handler.RegisterSocketRoutes(mux)
}

// RegisterGuardedRoutes adds the web surface routes: orders CRUD with writes
// behind guard, plus all /v1/improve/* routes behind guard (ADR 0075, ADR 0076).
func (m *Module) RegisterGuardedRoutes(mux *http.ServeMux) {
	guard := m.guard
	if guard == nil {
		guard = func(next http.Handler) http.Handler { return next }
	}

	m.handler.RegisterRoutes(mux, m.guard)

	if m.improve != nil {
		m.improve.RegisterRoutes(mux, guard)
	}
}

// ImproveActiveCount reports how many improvement runs are currently executing
// so ProfileRuntime.busy() keeps the profile alive while a run is active.
func (m *Module) ImproveActiveCount() int {
	if m.improve == nil {
		return 0
	}

	return m.improve.ActiveCount()
}

// Close cancels and drains any in-flight improvement runs. It is idempotent.
func (m *Module) Close() error {
	if m.improve != nil {
		m.improve.Close()
	}

	return nil
}
