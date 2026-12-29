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
	Bus Publisher
	// DeviceBus is the instance's bus that carries the device events (INK-69 H2c); the
	// devices are shared by every profile. Nil means Bus, as before the split.
	DeviceBus Publisher
	Logger    *slog.Logger
	// Share returns where the readers' tree lives. It is called when the
	// reactions are registered, because the share is built after the module.
	Share func() publishpage.Share
	// ShareURL returns the address readers use, for the add-device reply.
	ShareURL func() string
	// ProfileExists says whether a client token may be bound to the profile (INK-69 H6); nil only
	// checks the scope's shape.
	ProfileExists func(user, profile string) bool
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

	deviceBus := d.DeviceBus
	if deviceBus == nil {
		deviceBus = d.Bus
	}

	add := adddevice.New(deviceBus, m.devices, nil, d.ShareURL)
	if d.ProfileExists != nil {
		add.RequireProfile(d.ProfileExists)
	}

	m.add = add
	m.revoke = revokedevice.New(deviceBus, m.devices, nil)

	return m
}

// Devices is the read model of the registered devices, also the share's login.
func (m *Module) Devices() *domain.Devices { return m.devices }

// Ingest is the slice the share's upload hook and the folder watcher call.
func (m *Module) Ingest() *ingestink.Handler { return m.ingest }

// RegisterProjections subscribes the devices and pages read models to one bus.
func (m *Module) RegisterProjections(b *bus.Bus) {
	m.RegisterDeviceProjection(b)
	m.RegisterPageProjection(b)
}

// RegisterDeviceProjection subscribes the devices read model; the hub gives it the
// instance's bus (INK-69 H2c).
func (m *Module) RegisterDeviceProjection(b *bus.Bus) {
	b.Subscribe("ink.devices", func(_ context.Context, e eventlog.Envelope) error { return m.devices.Apply(e) })
}

// RegisterPageProjection subscribes the pages read model; the hub gives it the profile's bus.
func (m *Module) RegisterPageProjection(b *bus.Bus) {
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
