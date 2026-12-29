// Package module wires the projects context: the registry and module-map
// projections, the project, village and module-map routes (ADR 0052). It is the
// only package of the context that knows which slices exist.
package module

import (
	"context"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/projects/listprojects"
	"github.com/mkubasz/agentink/internal/projects/modulemap"
	"github.com/mkubasz/agentink/internal/projects/registerproject"
	"github.com/mkubasz/agentink/internal/projects/village"
)

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Deps is what the projects context needs from the rest of the hub.
type Deps struct {
	Bus Publisher
	// WorkflowLookup gives the village the project's own workflow stages; nil
	// leaves every village on the default.
	WorkflowLookup func(slug string) (api.WorkflowDefinition, bool)
	// Shipped serves GET /v1/projects/{slug}/modules/shipped, which reads the
	// project's git repository and so stays with the hub.
	Shipped http.HandlerFunc
}

// Module is the projects context.
type Module struct {
	registry *domain.Registry
	maps     *domain.ModuleMaps
	village  *village.Handler
	modules  *modulemap.Handler
	list     http.Handler
	register http.Handler
	shipped  http.HandlerFunc
}

// New builds the projections and the slices.
func New(d Deps) *Module {
	m := &Module{registry: domain.NewRegistry(), maps: domain.NewModuleMaps(), shipped: d.Shipped}

	m.list = listprojects.New(m.registry)
	m.register = registerproject.New(d.Bus, m.registry, nil)
	m.village = village.NewHandler(m.registry, d.Bus, nil).WithWorkflowLookup(d.WorkflowLookup)
	m.modules = modulemap.New(d.Bus, m.registry, m.maps, nil)

	return m
}

// Registry is the read model of the registered projects.
func (m *Module) Registry() *domain.Registry { return m.registry }

// Modules is the read model of every project's module map.
func (m *Module) Modules() *domain.ModuleMaps { return m.maps }

// RegisterProjections subscribes both read models.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("projects.registry", func(_ context.Context, e eventlog.Envelope) error { return m.registry.Apply(e) })
	b.Subscribe("projects.modules", func(_ context.Context, e eventlog.Envelope) error { return m.maps.Apply(e) })
}

// RegisterReactions is empty: the projects context has no live side effect.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds what the socket and the web surface serve alike: reads.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/projects", m.list)
	mux.Handle("GET /v1/villages", http.HandlerFunc(m.village.HandleList))
	mux.Handle("GET /v1/village-styles", http.HandlerFunc(m.village.HandleStyles))
	mux.Handle("GET /v1/projects/{slug}/village", http.HandlerFunc(m.village.HandleGet))
	mux.Handle("GET /v1/projects/{slug}/modules", http.HandlerFunc(m.modules.HandleGet))

	if m.shipped != nil {
		mux.Handle("GET /v1/projects/{slug}/modules/shipped", m.shipped)
	}
}

// RegisterSocketRoutes adds the writes of the Unix socket. The module map is
// written from the panel only (ADR 0021), so it has no route here.
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/projects", m.register)
	mux.Handle("PUT /v1/projects/{slug}/village", http.HandlerFunc(m.village.HandlePut))
	mux.Handle("DELETE /v1/projects/{slug}/village", http.HandlerFunc(m.village.HandleDelete))
	mux.Handle("POST /v1/projects/{slug}/village/generate", http.HandlerFunc(m.village.HandleGenerate))
}

// RegisterWebRoutes adds the writes of the web surface behind guard (ADR 0013, ADR 0076).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	mux.Handle("POST /v1/projects", guard(m.register))
	mux.Handle("PUT /v1/projects/{slug}/village", guard(http.HandlerFunc(m.village.HandlePut)))
	mux.Handle("DELETE /v1/projects/{slug}/village", guard(http.HandlerFunc(m.village.HandleDelete)))
	mux.Handle("POST /v1/projects/{slug}/village/generate", guard(http.HandlerFunc(m.village.HandleGenerate)))
	mux.Handle("PUT /v1/projects/{slug}/modules", guard(http.HandlerFunc(m.modules.HandlePut)))
}

// Close has nothing to release: the projects context starts no worker.
func (m *Module) Close() error { return nil }
