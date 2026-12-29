package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/app/scoutlauncher"
	"github.com/mkubasz/agentink/internal/app/workspace"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/layout"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// The limits of git are for a person who waits. A test waits for the answer.
func init() {
	workspace.SetTimeouts(time.Minute)

	for _, limit := range []*time.Duration{&gitrepo.StateTimeout, &recordchanges.LookTimeout} {
		*limit = time.Minute
	}
}

// EnsureAgyHooks exposes the agy workspace writer to the external tests.
var EnsureAgyHooks = observed.EnsureAgyHooks

// ObservedScoutLauncher is the Scout launcher the hub builds, over rt wrapped
// as app.New wraps the Rex runtime (G8).
func ObservedScoutLauncher(cfg config.Config, logger *slog.Logger, rt runtime.Runtime) scoutdomain.Launcher {
	a := &App{HostRuntime: &HostRuntime{cfg: cfg, logger: logger, instancePaths: layout.NewInstance(cfg.DataDir)}}

	return scoutlauncher.New(true, profiles.DefaultProfilesCatalog(), a.observe(rt))
}

// SetSupplierClock replaces the clock that ages the cached commits of other
// projects; call it before the first preview.
func SetSupplierClock(a *App, now func() time.Time) { a.workspace.SetSupplierClock(now) }

// SetSupplierLimit replaces the time that a reading of other projects' commits may
// take; call it before the first preview.
func SetSupplierLimit(a *App, d time.Duration) { a.workspace.SetSupplierLimit(d) }

// BranchesOn says whether the hub runs the worker that takes machines' branches
// to GitHub.
func BranchesOn(a *App) bool { return a.branches != nil }

// SpecClosedIn is what the branch worker hears of a spec of store: closed or not.
func SpecClosedIn(store *specdomain.Store, slug, spec string) bool {
	return branchProjects{&App{ProfileRuntime: &ProfileRuntime{specstore: store}}}.SpecClosed(slug, spec)
}

// ApplyOld takes an event of a mission from before this hub was started, or from
// before it kept what a mission changes: no worker hears of it.
func (a *App) ApplyOld(e eventlog.Envelope) error {
	return errors.Join(a.store.Append(e), a.missions.Apply(e))
}

// LookAgain has the worker look at a mission's folder as the event made it do.
func (a *App) LookAgain(ctx context.Context, e eventlog.Envelope) error {
	return a.recordChanges.HandleEvent(ctx, e)
}

// LastLook is the look before a mission's directory is removed.
func (a *App) LastLook(ctx context.Context, missionID string) {
	view, _ := a.missions.Get(missionID)
	a.workspace.LastLookAtChanges(ctx, view)
}

// HostLink lets a test queue a command as a launch does.
func (a *App) HostLink() *hostlink.Handler { return a.hostLink }

// TakeHostItem gives an item to the hub as the link does, past its checks of the host.
func (a *App) TakeHostItem(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	return a.hostSinks()[it.Kind].Apply(ctx, host, it)
}

// AgentTextRoutes are the routes whose text is cleaned for the panel.
var AgentTextRoutes = agentTextRoutes

// WebPattern is the route of the panel's side that serves r.
func (a *App) WebPattern(r *http.Request) string {
	_, pattern := a.webMux.Handler(r)

	return pattern
}

func timeNow() time.Time { return time.Now() }
