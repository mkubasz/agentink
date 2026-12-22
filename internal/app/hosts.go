package app

import (
	"context"
	"net/http"
	"path/filepath"

	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/listhosts"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// hostLink is the service that registered machines call (ADR 0022).
type hostLink struct {
	hostpb.UnimplementedHostLinkServer

	enroll *enrollhost.Handler
	link   *hostlink.Handler
}

func (l hostLink) Join(ctx context.Context, req *hostpb.JoinRequest) (*hostpb.JoinReply, error) {
	return l.enroll.JoinRPC(ctx, req)
}

func (l hostLink) Push(ctx context.Context, req *hostpb.PushRequest) (*hostpb.PushReply, error) {
	return l.link.Push(ctx, req)
}

func (l hostLink) Commands(req *hostpb.CommandsRequest, out hostpb.HostLink_CommandsServer) error {
	return l.link.Commands(req, out)
}

func (a *App) wireHosts() error {
	a.bus.Subscribe("hosts.projection", func(_ context.Context, e eventlog.Envelope) error { return a.hosts.Apply(e) })

	known := func(slug string) bool {
		_, err := a.registry.Get(slug)

		return err == nil
	}
	a.enroll = enrollhost.New(a.bus, a.hosts, nil, known, hostMissions{a}, a.logger)

	if err := a.wireBranches(); err != nil {
		return err
	}

	var connected func(string)
	if a.branches != nil {
		connected = a.branches.Connected
	}

	link, err := hostlink.New(hostlink.Config{
		Hosts: a.hosts, Dir: filepath.Join(a.cfg.DataDir, "hosts", "links"), Sinks: a.hostSinks(), Settled: a.settleHostCommand, Listed: a.compareHost,
		Connected: connected, Logger: a.logger,
	})
	if err != nil {
		return err
	}

	a.hostLink = link
	a.bus.React("hosts.hostlink", link.HandleEvent, hostsdomain.EventHostProjectsSet, hostsdomain.EventHostJoined, hostsdomain.EventHostRevoked)

	return nil
}

// hostRoutes registers machines on the socket only, as readers are: a page in the
// browser sees them and cannot add one.
func (a *App) hostRoutes() {
	list := listhosts.New(a.hosts, a.hostLink)

	a.mux.Handle("GET /v1/hosts", list)
	a.mux.Handle("POST /v1/hosts", a.enroll.HandleAdd(func() string { return a.hostAddr }))
	a.mux.HandleFunc("POST /v1/hosts/{name}/projects/{slug}", a.enroll.HandleAllow)
	a.mux.HandleFunc("POST /v1/hosts/{name}/ssh", a.enroll.HandleAddress)
	a.mux.HandleFunc("DELETE /v1/hosts/{name}", a.enroll.HandleRevoke)
	a.mux.HandleFunc("DELETE /v1/hosts/{name}/attention/{id}", a.hostLink.HandleDismiss)
	a.webMux.Handle("DELETE /v1/hosts/{name}/attention/{id}", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, http.HandlerFunc(a.hostLink.HandleDismiss)))
	a.webMux.Handle("GET /v1/hosts", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, http.Handler(list)))
}

// HostServer is the server of the machines' port; the caller serves it and shuts
// it down before Close, since its calls write to the store.
func (a *App) HostServer() *grpcapi.Server {
	return grpcapi.NewServer(hostLink{enroll: a.enroll, link: a.hostLink}, a.enroll, a.logger)
}

// SetHostAddr records the machines' port once it is bound.
func (a *App) SetHostAddr(addr string) { a.hostAddr = addr }
