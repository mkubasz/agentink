// Package module wires the ink context: the device and page projections, the
// publish-page reaction and the device routes (ADR 0052).
package module

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mkubasz/agentink/internal/ink/adddevice"
	"github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/ink/ingestink"
	"github.com/mkubasz/agentink/internal/ink/listdevices"
	"github.com/mkubasz/agentink/internal/ink/publishpage"
	"github.com/mkubasz/agentink/internal/ink/revokedevice"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Deps is what ink needs from the rest of the hub.
type Deps struct {
	Bus    Publisher
	Logger *slog.Logger
	// Share returns where the readers' tree lives. It is called when the
	// reactions are registered, because the share is built after the module.
	Share func() publishpage.Share
	// ShareURL returns the address readers use, for the add-device reply.
	ShareURL func() string
}

// Module is the ink context.
type Module struct {
	devices *domain.Devices
	pages   *domain.Pages
	ingest  *ingestink.Handler
	share   func() publishpage.Share
	bus     Publisher

	list   http.Handler
	add    http.Handler
	revoke http.Handler
}

// New builds the projections and the slices.
func New(d Deps) *Module {
	m := &Module{devices: domain.NewDevices(), pages: domain.NewPages(), share: d.Share, bus: d.Bus}
	m.ingest = ingestink.New(d.Bus, m.pages, d.Logger, nil)
	m.list = listdevices.New(m.devices)
	m.add = adddevice.New(d.Bus, m.devices, nil, d.ShareURL)
	m.revoke = revokedevice.New(d.Bus, m.devices, nil)

	return m
}

// Devices is the read model of the registered devices, also the share's login.
func (m *Module) Devices() *domain.Devices { return m.devices }

// Ingest is the slice the share's upload hook and the folder watcher call.
func (m *Module) Ingest() *ingestink.Handler { return m.ingest }

// RegisterProjections subscribes the devices and pages read models.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("ink.devices", func(_ context.Context, e eventlog.Envelope) error { return m.devices.Apply(e) })
	b.Subscribe("ink.pages", func(_ context.Context, e eventlog.Envelope) error { return m.pages.Apply(e) })
}

// RegisterReactions publishes a rendered page into the share.
func (m *Module) RegisterReactions(b *bus.Bus) {
	b.React("ink.publishpage", publishpage.New(m.bus, m.share(), nil).Handle, publishpage.EventRendered)
}

// RegisterRoutes adds nothing: the devices are the Unix socket's alone, so the
// loopback TCP surface never serves them (security.md #20).
func (m *Module) RegisterRoutes(*http.ServeMux) {}

// RegisterSocketRoutes adds the device routes of the Unix socket surface.
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/devices", m.list)
	mux.Handle("POST /v1/devices", m.add)
	mux.Handle("DELETE /v1/devices/{name}", m.revoke)
}

// Close has nothing to release: the folder watcher is the daemon's.
func (m *Module) Close() error { return nil }
