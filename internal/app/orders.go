package app

import (
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/app/knowledgebridge"
	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	ordersmodule "github.com/mkubasz/agentink/internal/orders/module"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

const eventOrdersUpdated = "OrdersUpdated"

func (a *App) initOrders() error {
	store, err := ordersdomain.OpenStore(a.profilePaths.Orders())
	if err != nil {
		return err
	}

	evalMode := a.ordersEvalMode()

	var completer ordersdomain.Completer
	if evalMode != ordersdomain.ModeHeuristic {
		completer = knowledgebridge.OrdersCompleter{Vault: a.stewardVault, WorkDir: a.cfg.DataDir}
	}

	a.ordersStore = store
	a.ordersHandler = ordersmanage.New(ordersmanage.Options{
		Store:       store,
		Completer:   completer,
		DefaultMode: evalMode,
		OnChanged:   a.notifyOrdersUpdated,
	})
	a.ordersModule = ordersmodule.New(ordersmodule.Deps{Handler: a.ordersHandler, Guard: a.launchGuard})

	return nil
}

// SetOrdersCompleter swaps the Orders AI completer at runtime (used by tests to
// inject deterministic fake completions without invoking host CLIs) and enables
// auto evaluation mode when a non-nil completer is supplied.
func (a *App) SetOrdersCompleter(c ordersdomain.Completer) {
	if a.ordersHandler != nil {
		a.ordersHandler.SetCompleter(c)
	}
}

func (a *App) ordersEvalMode() string {
	if a.cfg.StewardOffline {
		return ordersdomain.ModeHeuristic
	}

	if !a.cfg.EnableAgentLaunch && (a.cfg.HTTPListen == "" || a.cfg.HTTPListen == config.HTTPOff) {
		return ordersdomain.ModeHeuristic
	}

	return ordersdomain.ModeAuto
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
