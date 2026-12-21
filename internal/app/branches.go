package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// wireBranches builds the worker that takes a machine's branch to GitHub
// (INK-19 §8). It is off without the machines' port, so a hub in a test never
// runs git or ssh for one.
func (a *App) wireBranches() error {
	if !a.cfg.HostLinkOn() {
		return nil
	}

	relay, err := relaybranch.New(relaybranch.Config{
		Dir: filepath.Join(a.cfg.DataDir, "hosts"), Hosts: a.hosts, Missions: branchMissions{a}, Projects: branchProjects{a},
		Commands: branchCommands{a}, Bus: a.bus, Git: &relaybranch.Git{GH: "gh"}, Logger: a.logger,
	})
	if err != nil {
		return err
	}

	a.branches = relay
	a.enroll.SetBranches(relay)
	a.bus.React("hosts.relaybranch", relay.HandleEvent, hostsdomain.EventHostAddressSet)

	return nil
}

// branchRoutes are the panel's buttons of a held or failed branch, on the socket
// and behind the guard on TCP.
func (a *App) branchRoutes() {
	if a.branches == nil {
		return
	}

	release, drop := http.HandlerFunc(a.branches.HandleRelease), http.HandlerFunc(a.branches.HandleDrop)

	a.mux.Handle("POST /v1/missions/{id}/push/release", release)
	a.mux.Handle("POST /v1/missions/{id}/push/drop", drop)
	a.webMux.Handle("POST /v1/missions/{id}/push/release", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, release))
	a.webMux.Handle("POST /v1/missions/{id}/push/drop", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, drop))
}

// branchHolder and branchView are what a launch and the list know of branches.
func (a *App) branchHolder() func(project, branch string) string {
	if a.branches == nil {
		return nil
	}

	return a.branches.Holder
}

func (a *App) branchView() func(project, specID, missionID string) api.MissionBranch {
	if a.branches == nil {
		return nil
	}

	return a.branches.View
}

func (a *App) takeHostBranch(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	if a.branches == nil {
		return refusedItem("this hub takes no branch: its machines' port is off")
	}

	taken, err := a.branches.Take(ctx, host, it.MissionID, it.Project, it.Payload)

	switch {
	case err != nil:
		return hostlink.Outcome{}, err
	case taken.Refused != "":
		return refusedItem(taken.Refused)
	case taken.Duplicate:
		return hostlink.Outcome{State: hostlink.Duplicate}, nil
	default:
		return hostlink.Outcome{State: hostlink.Accepted}, nil
	}
}

// branchMissions is what the worker knows of missions.
type branchMissions struct{ a *App }

func (m branchMissions) Mission(_ context.Context, id string) (relaybranch.Mission, error) {
	v, ok := m.a.missions.Get(id)
	if !ok {
		return relaybranch.Mission{}, fmt.Errorf("%w: %s", relaybranch.ErrUnknownMission, id)
	}

	return relaybranch.Mission{
		Host: v.Host, Project: v.Project, SpecID: v.SpecID, Origin: v.Origin, Launched: m.a.missions.LaunchedHere(id),
	}, nil
}

func (m branchMissions) LastLaunch(_ context.Context, project, branch string) string {
	return m.a.missions.LastLaunch(project, branch)
}

// branchProjects is what the worker knows of the projects here.
type branchProjects struct{ a *App }

func (p branchProjects) Checkout(_ context.Context, slug string) (string, error) {
	proj, err := p.a.registry.Get(slug)
	if err != nil {
		return "", err
	}

	return proj.Path, nil
}

func (p branchProjects) SpecsDir(slug string) string {
	proj, err := p.a.registry.Get(slug)
	if err != nil || proj.SpecsDir == "" {
		return "docs/specs"
	}

	return proj.SpecsDir
}

// SpecClosed is true for an archived spec and for one at its workflow's
// terminal stage, whatever the workflow calls it (INK-6).
func (p branchProjects) SpecClosed(slug, spec string) bool {
	sp, ok := p.a.specstore.GetSpec(slug, spec)
	if !ok {
		return false
	}

	wf := specdomain.DefaultSpecFlowWorkflow()
	if pw := p.a.specstore.Workflow(slug); pw.Error == "" && len(pw.Definition.Stages) > 0 {
		wf = pw.Definition
	}

	return sp.Summary.Archived || specdomain.IsTerminal(wf, sp.Summary.Column, sp.Summary.Status)
}

// branchCommands tells a machine what became of its branch.
type branchCommands struct{ a *App }

func (c branchCommands) BranchSettled(ctx context.Context, host, missionID, commit string, dropped bool) error {
	_, err := c.a.hostLink.Enqueue(ctx, host, &hostpb.Command{Body: &hostpb.Command_BranchSettled{
		BranchSettled: &hostpb.BranchSettled{MissionId: missionID, Commit: commit, Dropped: dropped},
	}})
	if errors.Is(err, hostlink.ErrNoHost) {
		return fmt.Errorf("%w: %s", agentsdomain.ErrUnknownHost, host)
	}

	return err
}
