package app

import (
	"context"
	"net/http"

	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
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
}

func (l hostLink) Join(ctx context.Context, req *hostpb.JoinRequest) (*hostpb.JoinReply, error) {
	return l.enroll.JoinRPC(ctx, req)
}

func (a *App) wireHosts() {
	a.bus.Subscribe("hosts.projection", func(_ context.Context, e eventlog.Envelope) error { return a.hosts.Apply(e) })

	known := func(slug string) bool {
		_, err := a.registry.Get(slug)

		return err == nil
	}
	a.enroll = enrollhost.New(a.bus, a.hosts, nil, known, nil, a.logger)
}

// hostRoutes registers machines on the socket only, as readers are: a page in the
// browser sees them and cannot add one.
func (a *App) hostRoutes() {
	list := listhosts.New(a.hosts)

	a.mux.Handle("GET /v1/hosts", list)
	a.mux.Handle("POST /v1/hosts", a.enroll.HandleAdd(func() string { return a.hostAddr }))
	a.mux.HandleFunc("POST /v1/hosts/{name}/projects/{slug}", a.enroll.HandleAllow)
	a.mux.HandleFunc("DELETE /v1/hosts/{name}", a.enroll.HandleRevoke)
	a.webMux.Handle("GET /v1/hosts", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, http.Handler(list)))
}

// HostServer is the server of the machines' port; the caller serves it and shuts
// it down before Close, since its calls write to the store.
func (a *App) HostServer() *grpcapi.Server {
	return grpcapi.NewServer(hostLink{enroll: a.enroll}, a.enroll, a.logger)
}

// SetHostAddr records the machines' port once it is bound.
func (a *App) SetHostAddr(addr string) { a.hostAddr = addr }
