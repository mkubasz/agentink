// Package module is the shape every bounded context's wiring takes (ADR 0052):
// it registers the context's projections, reactions and HTTP routes and
// releases what it owns. It holds no context logic.
package module

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/bus"
)

// Module is one context's wiring. internal/app builds modules in dependency
// order, calls the Register methods, and closes them in reverse order.
type Module interface {
	// RegisterProjections subscribes the context's read models. They replay
	// every stored event on start (bus.Subscribe).
	RegisterProjections(b *bus.Bus)
	// RegisterReactions attaches live side effects with bus.React. They do not
	// replay; a context without side effects registers nothing.
	RegisterReactions(b *bus.Bus)
	// RegisterRoutes adds the context's HTTP routes to a mux. The hub calls it
	// once per surface (Unix socket and loopback TCP).
	RegisterRoutes(mux *http.ServeMux)
	// Close releases workers and files the module started. It is idempotent.
	Close() error
}
