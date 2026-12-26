// Package module wires the hosts context: the machines projection, the
// enrolment handler and the machines' routes (ADR 0052). The link and the
// branch relay need the mission and answer seams of the hub, so internal/app
// builds them and hands the link over with SetLink.
package module

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/listhosts"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Missions is what revoking a machine needs to know about its missions.
type Missions interface {
	Live(host string) int
	End(ctx context.Context, host string) error
}

// Deps is what the hosts context needs from the rest of the hub.
type Deps struct {
	Bus Publisher
	// Known says whether a project is registered.
	Known    func(slug string) bool
	Missions Missions
	// Addr is the machines' port, empty while it is off.
	Addr   func() string
	Logger *slog.Logger
}

// Module is the hosts context.
type Module struct {
	hosts  *domain.Hosts
	enroll *enrollhost.Handler
	addr   func() string
	link   *hostlink.Handler
}

// New builds the machines projection and the enrolment slice.
func New(d Deps) *Module {
	m := &Module{hosts: domain.NewHosts(), addr: d.Addr}
	m.enroll = enrollhost.New(d.Bus, m.hosts, nil, d.Known, d.Missions, d.Logger)

	if m.addr == nil {
		m.addr = func() string { return "" }
	}

	return m
}

// Hosts is the read model of the registered machines.
func (m *Module) Hosts() *domain.Hosts { return m.hosts }

// Enroll is the slice the machines' port also calls to join.
func (m *Module) Enroll() *enrollhost.Handler { return m.enroll }

// SetLink hands over the machines' link once the hub has built it.
func (m *Module) SetLink(l *hostlink.Handler) { m.link = l }

// RegisterProjections subscribes the machines read model.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("hosts.projection", func(_ context.Context, e eventlog.Envelope) error { return m.hosts.Apply(e) })
}

// RegisterReactions attaches the link to the events that change what a machine
// may do. It needs SetLink first and registers nothing without it.
func (m *Module) RegisterReactions(b *bus.Bus) {
	if m.link == nil {
		return
	}

	b.React("hosts.hostlink", m.link.HandleEvent, domain.EventHostProjectsSet, domain.EventHostJoined, domain.EventHostRevoked)
}

// RegisterRoutes is empty: the machines are on the socket and, in part, behind
// the guard on the loopback listener, never alike on both.
func (m *Module) RegisterRoutes(*http.ServeMux) {}

// RegisterSocketRoutes registers machines on the socket only, as readers are: a
// page in the browser sees them and cannot add one.
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/hosts", listhosts.New(m.hosts, m.link))
	mux.Handle("POST /v1/hosts", m.enroll.HandleAdd(m.addr))
	mux.HandleFunc("POST /v1/hosts/{name}/projects/{slug}", m.enroll.HandleAllow)
	mux.HandleFunc("POST /v1/hosts/{name}/ssh", m.enroll.HandleAddress)
	mux.HandleFunc("DELETE /v1/hosts/{name}", m.enroll.HandleRevoke)
	mux.HandleFunc("DELETE /v1/hosts/{name}/attention/{id}", m.link.HandleDismiss)
}

// RegisterWebRoutes lets the panel read the machines and dismiss what needs
// attention, behind guard (ADR 0013).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	mux.Handle("DELETE /v1/hosts/{name}/attention/{id}", guard(http.HandlerFunc(m.link.HandleDismiss)))
	mux.Handle("GET /v1/hosts", guard(listhosts.New(m.hosts, m.link)))
}

// Close has nothing to release: the link's stores close with the hub's data.
func (m *Module) Close() error { return nil }
