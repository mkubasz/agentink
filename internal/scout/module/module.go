// Package module wires the scout context: the expeditions projection and the
// equipment, expedition, sandbox and report routes (ADR 0052). The slice
// handler stays unaware of the hub.
package module

import (
	"context"
	"net/http"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
	"github.com/mkubasz/agentink/internal/scout/manage"
)

// Deps is what scout needs from the rest of the hub.
type Deps struct {
	Bus      manage.Publisher
	Projects manage.Projects
	Vault    *domain.EquipmentVault
	Launcher domain.Launcher
	// SandboxRunner is nil when neither agent launch nor the web surface is on.
	SandboxRunner domain.SandboxRunner
	DataDir       string
	SocketPath    string
	// Guard wraps the writes of the loopback TCP surface (the local launch
	// guard of ADR 0013); nil leaves them bare.
	Guard func(http.Handler) http.Handler
}

// Module is the scout context.
type Module struct {
	expeditions *domain.Expeditions
	handler     *manage.Handler
	guard       func(http.Handler) http.Handler
	closeOnce   sync.Once
}

// New builds the projection and the slice handler.
func New(d Deps) *Module {
	m := &Module{expeditions: domain.NewExpeditions(), guard: d.Guard}
	m.handler = manage.New(manage.Options{
		Bus:           d.Bus,
		Projects:      d.Projects,
		Expeditions:   m.expeditions,
		Vault:         d.Vault,
		Reports:       domain.NewReportStore(d.DataDir),
		Launcher:      d.Launcher,
		SandboxRunner: d.SandboxRunner,
		DataDir:       d.DataDir,
		SocketPath:    d.SocketPath,
	})

	return m
}

// Expeditions is the read model of every expedition.
func (m *Module) Expeditions() *domain.Expeditions { return m.expeditions }

// RegisterProjections subscribes the expeditions read model.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("scout.expeditions", func(_ context.Context, e eventlog.Envelope) error { return m.expeditions.Apply(e) })
}

// RegisterReactions is empty: launches are commands, not reactions.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds the reads and the bare writes (the Unix socket surface).
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	m.registerReads(mux)
	m.registerWrites(mux, func(h http.HandlerFunc) http.Handler { return h })
}

// RegisterWebRoutes adds the reads and the writes behind the guard (the
// loopback TCP surface).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux) {
	m.registerReads(mux)
	m.registerWrites(mux, func(h http.HandlerFunc) http.Handler {
		if m.guard == nil {
			return h
		}

		return m.guard(h)
	})
}

func (m *Module) registerReads(mux *http.ServeMux) {
	h := m.handler

	mux.Handle("GET /v1/scout/equipment", http.HandlerFunc(h.HandleListEquipment))
	mux.Handle("GET /v1/scout/expeditions", http.HandlerFunc(h.HandleListExpeditions))
	mux.Handle("GET /v1/scout/expeditions/{id}", http.HandlerFunc(h.HandleGetExpedition))
	mux.Handle("GET /v1/scout/expeditions/{id}/preview", http.HandlerFunc(h.HandlePreviewExpedition))
	mux.Handle("GET /v1/scout/expeditions/{id}/sandbox", http.HandlerFunc(h.HandleGetSandbox))
}

func (m *Module) registerWrites(mux *http.ServeMux, wrap func(http.HandlerFunc) http.Handler) {
	h := m.handler

	mux.Handle("PUT /v1/scout/equipment/{id}", wrap(h.HandleUpsertEquipment))
	mux.Handle("DELETE /v1/scout/equipment/{id}", wrap(h.HandleDeleteEquipment))
	mux.Handle("POST /v1/scout/expeditions", wrap(h.HandleCreateExpedition))
	mux.Handle("PUT /v1/scout/expeditions/{id}/plan", wrap(h.HandleUpdatePlan))
	mux.Handle("POST /v1/scout/expeditions/{id}/launch", wrap(h.HandleLaunchExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/waypoints/{wpId}", wrap(h.HandleUpdateWaypoint))
	mux.Handle("POST /v1/scout/expeditions/{id}/notes", wrap(h.HandleAppendNote))
	mux.Handle("POST /v1/scout/expeditions/{id}/report", wrap(h.HandleSaveReport))
	mux.Handle("POST /v1/scout/expeditions/{id}/export", wrap(h.HandleExportReport))
	mux.Handle("POST /v1/scout/expeditions/{id}/focus", wrap(h.HandleFocusExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/input", wrap(h.HandleSendInputExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/stop", wrap(h.HandleStopExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/init", wrap(h.HandleInitSandbox))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/start", wrap(h.HandleStartSandbox))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/stop", wrap(h.HandleStopSandbox))
	mux.Handle("PUT /v1/scout/expeditions/{id}/sandbox/file", wrap(h.HandleSaveSandboxFile))
}

// Close stops the sandbox runner. It is idempotent.
func (m *Module) Close() error {
	m.closeOnce.Do(m.handler.Close)

	return nil
}
