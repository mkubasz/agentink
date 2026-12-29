package app

import (
	"strings"
	"time"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	ordersmodule "github.com/mkubasz/agentink/internal/orders/module"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

const (
	eventOrdersUpdated = "OrdersUpdated"
	// eventSpecChecksChanged tells the panel to read a spec's rows again.
	eventSpecChecksChanged = "spec_checks_changed"
)

func (a *App) initOrders() error {
	store, err := ordersdomain.OpenStore(a.profilePaths.Orders())
	if err != nil {
		return err
	}

	a.ordersStore = store
	a.ordersHandler = ordersmanage.New(ordersmanage.Options{
		Store:     store,
		OnChanged: a.notifyOrdersUpdated,
	})

	if err := a.initImprove(a.ordersMayUseModels()); err != nil {
		return err
	}

	a.ordersModule = ordersmodule.New(ordersmodule.Deps{
		Handler: a.ordersHandler,
		Improve: a.improveHandler,
		Guard:   a.launchGuard,
	})

	return nil
}

// SetOrdersCompleter swaps the model behind the improvement runs (used by tests
// to inject fake answers without invoking host CLIs).
func (a *App) SetOrdersCompleter(c ordersdomain.Completer) {
	if a.improveHandler != nil {
		a.improveHandler.SetCompleter(c, func() []api.ImproveModel { return improveModels(nil) })
	}
}

// ordersMayUseModels is false for the zero config and the offline Steward, so
// that a test never starts a host CLI. Normal Wails launches on web.sock count
// as an active web surface (ADR 0076).
func (a *App) ordersMayUseModels() bool {
	if a.cfg.StewardOffline {
		return false
	}

	return a.cfg.EnableAgentLaunch || a.cfg.WebSocketPath != "" || (a.cfg.HTTPListen != "" && a.cfg.HTTPListen != config.HTTPOff)
}

func (a *App) notifyOrdersUpdated(_, orderID string) {
	if a.sse == nil {
		return
	}

	now := time.Now().UTC()
	subject := "orders"

	if id := strings.TrimSpace(orderID); id != "" {
		subject = "order/" + id
	}

	a.sse.Publish(api.EventStreamMessage{
		ID:      eventlog.NewID(now),
		Type:    eventOrdersUpdated,
		Subject: subject,
		At:      now,
	})
}

func (a *App) notifySpecsRescanned(project string) {
	if a.sse == nil {
		return
	}

	now := time.Now()
	a.sse.Publish(api.EventStreamMessage{
		ID:      eventlog.NewID(now),
		Type:    watchspecs.EventSpecsRescanned,
		Project: project,
		At:      now.UTC(),
	})
}
