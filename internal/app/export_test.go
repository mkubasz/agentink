package app

import (
	"context"
	"log/slog"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/config"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
)

// EnsureAgyHooks exposes the agy workspace writer to the external tests.
var EnsureAgyHooks = ensureAgyHooks

// ObservedScoutLauncher is the Scout launcher the hub builds, over rt wrapped
// as app.New wraps the Rex runtime (G8).
func ObservedScoutLauncher(cfg config.Config, logger *slog.Logger, rt agentsdomain.Runtime) scoutdomain.Launcher {
	a := &App{cfg: cfg, logger: logger}

	return scoutLauncherAdapter{enabled: true, profiles: agentsdomain.DefaultProfilesCatalog(), runtime: a.observe(rt)}
}

// SetSupplierClock replaces the clock that ages the cached commits of other
// projects; call it before the first preview.
func SetSupplierClock(a *App, now func() time.Time) { a.suppliers.now = now }

// HostLink lets a test queue a command as a launch does.
func (a *App) HostLink() *hostlink.Handler { return a.hostLink }

// TakeHostItem gives an item to the hub as the link does, past its checks of the host.
func (a *App) TakeHostItem(ctx context.Context, host string, it hostlink.Item) (hostlink.Outcome, error) {
	return a.hostSinks()[it.Kind].Apply(ctx, host, it)
}
