// Package module wires the steward context: its HTTP routes and the resident
// chat sessions it must drain on shutdown (ADR 0052). The vault is a file
// store, so the context has no projection or reaction.
package module

import (
	"net/http"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/bus"
)

// Handler is the chat slice as the module sees it: one method per route, and
// Close to drain the resident CLI sessions.
type Handler interface {
	HandleGetConfig(http.ResponseWriter, *http.Request)
	HandleUpdateConfig(http.ResponseWriter, *http.Request)
	HandleUpsertProvider(http.ResponseWriter, *http.Request)
	HandleDeleteProvider(http.ResponseWriter, *http.Request)
	HandleTestProvider(http.ResponseWriter, *http.Request)
	HandleChat(http.ResponseWriter, *http.Request)
	HandleCloseSession(http.ResponseWriter, *http.Request)
	Close() error
}

// Deps is what the steward context needs from the rest of the hub.
type Deps struct {
	Handler Handler
	// Guard protects the write routes on the loopback TCP surface (ADR 0013);
	// nil leaves them open.
	Guard func(http.Handler) http.Handler
}

// Module is the steward context.
type Module struct {
	d         Deps
	closeOnce sync.Once
	closeErr  error
}

// New builds the module around the already built chat slice.
func New(d Deps) *Module { return &Module{d: d} }

// RegisterProjections is empty: the steward keeps its state in a vault file.
func (m *Module) RegisterProjections(*bus.Bus) {}

// RegisterReactions is empty: the steward reacts to no event.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds the steward routes without a guard (the Unix socket).
func (m *Module) RegisterRoutes(mux *http.ServeMux) { m.register(mux, false) }

// RegisterGuardedRoutes adds the steward routes with every write behind the
// launch guard (the loopback TCP surface).
func (m *Module) RegisterGuardedRoutes(mux *http.ServeMux) { m.register(mux, true) }

func (m *Module) register(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard && m.d.Guard != nil {
			return m.d.Guard(h)
		}

		return h
	}

	h := m.d.Handler

	mux.Handle("GET /v1/steward/config", http.HandlerFunc(h.HandleGetConfig))
	mux.Handle("PUT /v1/steward/config", wrap(h.HandleUpdateConfig))
	mux.Handle("PUT /v1/steward/providers/{id}", wrap(h.HandleUpsertProvider))
	mux.Handle("DELETE /v1/steward/providers/{id}", wrap(h.HandleDeleteProvider))
	mux.Handle("POST /v1/steward/test", wrap(h.HandleTestProvider))
	mux.Handle("POST /v1/steward/chat", wrap(h.HandleChat))
	mux.Handle("POST /v1/steward/sessions/{id}/close", wrap(h.HandleCloseSession))
}

// Close drains the resident sessions once; later calls return the same error.
func (m *Module) Close() error {
	m.closeOnce.Do(func() { m.closeErr = m.d.Handler.Close() })

	return m.closeErr
}
