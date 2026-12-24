package app

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

const eventOrdersUpdated = "OrdersUpdated"

// eventSpecChecksChanged tells the panel to read a spec's rows again.
const eventSpecChecksChanged = "spec_checks_changed"

func (a *App) initOrders() error {
	store, err := ordersdomain.OpenStore(filepath.Join(a.cfg.DataDir, "orders.json"))
	if err != nil {
		return err
	}

	a.ordersStore = store
	a.ordersHandler = ordersmanage.New(ordersmanage.Options{Store: store, OnChanged: a.notifyOrdersUpdated})

	return a.initImprove(a.ordersMayUseModels())
}

// SetOrdersCompleter swaps the model behind the improvement runs (used by tests to
// inject fake answers without invoking host CLIs).
func (a *App) SetOrdersCompleter(c ordersdomain.Completer) {
	if a.improveHandler != nil {
		a.improveHandler.SetCompleter(c, func() []api.ImproveModel { return improveModels(nil) })
	}
}

// ordersMayUseModels is false for the zero config and the offline Steward, so that
// a test never starts a host CLI.
func (a *App) ordersMayUseModels() bool {
	if a.cfg.StewardOffline {
		return false
	}

	return a.cfg.EnableAgentLaunch || (a.cfg.HTTPListen != "" && a.cfg.HTTPListen != config.HTTPOff)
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

func (a *App) registerOrdersRoutes(mux *http.ServeMux, guard bool) {
	if !guard {
		a.ordersHandler.RegisterSocketRoutes(mux)

		return
	}

	a.ordersHandler.RegisterRoutes(mux, func(next http.Handler) http.Handler {
		return a.launchGuard(next)
	})
	a.improveHandler.RegisterRoutes(mux, a.launchGuard)
}

func (a *App) registerPlanWriteRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return a.launchGuard(h)
		}

		return h
	}

	mux.Handle("POST /v1/projects/{slug}/plans", wrap(a.planHandler.HandleCreate))
	mux.Handle("PATCH /v1/projects/{slug}/plans/{id}", wrap(a.planHandler.HandleUpdate))
}
