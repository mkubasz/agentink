package app

import (
	"context"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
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
	a.hostsModule.RegisterProjections(a.hostBus)

	if err := a.wireBranches(); err != nil {
		return err
	}

	var connected func(string)
	if a.branches != nil {
		connected = a.branches.Connected
	}

	link, err := hostlink.New(hostlink.Config{
		Hosts: a.hosts, Dir: filepath.Join(a.instancePaths.Hosts(), "links"), Sinks: a.hostSinks(), Settled: a.settleHostCommand, Listed: a.compareHost,
		Connected: connected, Logger: a.logger,
	})
	if err != nil {
		return err
	}

	a.hostLink = link
	a.hostsModule.SetLink(link)
	a.hostsModule.RegisterReactions(a.hostBus)

	return nil
}

// HostServer is the server of the machines' port; the caller serves it and shuts
// it down before Close, since its calls write to the store.
func (a *App) HostServer() *grpcapi.Server {
	return grpcapi.NewServer(hostLink{enroll: a.enroll, link: a.hostLink}, a.enroll, a.logger)
}

// SetHostAddr records the machines' port once it is bound.
func (a *App) SetHostAddr(addr string) { a.hostAddr = addr }

// answerHosts is the machine link of the answer courier: the default profile's; a composed profile has none.
func (a *App) answerHosts() deliveranswer.Hosts {
	if !a.isDefault() {
		return nil
	}

	return hostAnswers{a}
}

// dispatchHosts is what missions need to launch on registered machines: the default profile's, else nil (refused).
func (a *App) dispatchHosts() *dispatchmission.Hosts {
	if !a.isDefault() {
		return nil
	}

	return &dispatchmission.Hosts{
		Commander:  hostCommander{hosts: a.hosts, link: a.hostLink, missions: a.missions},
		Grant:      a.enroll.Allow,
		Branch:     a.branchHolder(),
		BranchView: a.branchView(),
	}
}
