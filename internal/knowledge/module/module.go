// Package module wires the knowledge context: its HTTP routes and the
// background auto-enrichment reaction (ADR 0052). The context keeps its
// graph in a store, so it has no projection.
package module

import (
	"context"
	"net/http"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Handler is the manage slice as the module sees it: one method per route.
type Handler interface {
	HandleGetGraph(http.ResponseWriter, *http.Request)
	HandleListReports(http.ResponseWriter, *http.Request)
	HandleEnrich(http.ResponseWriter, *http.Request)
	HandleGenerateReport(http.ResponseWriter, *http.Request)
	HandleInstallDuckPGQ(http.ResponseWriter, *http.Request)
}

// AutoWorker is the bounded background enrichment worker. The composition
// root builds it because it decodes events of other contexts, which a module
// must not import.
type AutoWorker interface {
	Handle(context.Context, eventlog.Envelope) error
	// Close drains the worker; the module calls it once.
	Close()
}

// ReactionName is the bus name of the auto-enrichment reaction.
const ReactionName = "knowledge.autoenrich"

// Deps is what the knowledge context needs from the rest of the hub.
type Deps struct {
	Handler Handler
	// Guard protects the write routes on the loopback TCP surface (ADR 0013);
	// nil leaves them open.
	Guard func(http.Handler) http.Handler
	// Auto is the auto-enrichment worker; nil registers no reaction.
	Auto AutoWorker
	// AutoEvents are the event types Auto reacts to.
	AutoEvents []string
}

// Module is the knowledge context.
type Module struct {
	d         Deps
	closeOnce sync.Once
}

// New builds the module around the already built manage slice.
func New(d Deps) *Module { return &Module{d: d} }

// RegisterProjections is empty: the knowledge graph lives in a store.
func (m *Module) RegisterProjections(*bus.Bus) {}

// RegisterReactions attaches the auto-enrichment worker with bus.React, so it
// never replays on start.
func (m *Module) RegisterReactions(b *bus.Bus) {
	if m.d.Auto == nil {
		return
	}

	b.React(ReactionName, m.d.Auto.Handle, m.d.AutoEvents...)
}

// RegisterRoutes adds the knowledge routes without a guard (the Unix socket).
func (m *Module) RegisterRoutes(mux *http.ServeMux) { m.register(mux, false) }

// RegisterGuardedRoutes adds the knowledge routes with every write behind the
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

	mux.Handle("GET /v1/knowledge/graph", http.HandlerFunc(h.HandleGetGraph))
	mux.Handle("GET /v1/knowledge/reports", http.HandlerFunc(h.HandleListReports))
	mux.Handle("POST /v1/knowledge/enrich", wrap(h.HandleEnrich))
	mux.Handle("POST /v1/knowledge/report", wrap(h.HandleGenerateReport))
	mux.Handle("POST /v1/knowledge/duckpgq/install", wrap(h.HandleInstallDuckPGQ))
}

// Close drains the auto-enrichment worker once.
func (m *Module) Close() error {
	m.closeOnce.Do(func() {
		if m.d.Auto != nil {
			m.d.Auto.Close()
		}
	})

	return nil
}
