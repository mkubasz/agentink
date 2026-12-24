package app

import (
	"context"
	"errors"
	"fmt"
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
	stewarddomain "github.com/mkubasz/agentink/internal/steward/domain"
)

const eventOrdersUpdated = "OrdersUpdated"

// eventSpecChecksChanged tells the panel to read a spec's rows again.
const eventSpecChecksChanged = "spec_checks_changed"

func (a *App) initOrders() error {
	store, err := ordersdomain.OpenStore(filepath.Join(a.cfg.DataDir, "orders.json"))
	if err != nil {
		return err
	}

	evalMode := a.ordersEvalMode()

	var completer ordersdomain.Completer
	if evalMode != ordersdomain.ModeHeuristic {
		completer = ordersStewardCompleter{
			vault:   a.stewardVault,
			workDir: a.cfg.DataDir,
		}
	}

	a.ordersStore = store
	a.ordersHandler = ordersmanage.New(ordersmanage.Options{
		Store:       store,
		Completer:   completer,
		DefaultMode: evalMode,
		OnChanged:   a.notifyOrdersUpdated,
	})

	return a.initImprove(evalMode != ordersdomain.ModeHeuristic)
}

// SetOrdersCompleter swaps the Orders AI completer at runtime (used by tests to
// inject deterministic fake completions without invoking host CLIs) and enables
// auto evaluation mode when a non-nil completer is supplied.
func (a *App) SetOrdersCompleter(c ordersdomain.Completer) {
	if a.ordersHandler != nil {
		a.ordersHandler.SetCompleter(c)
	}

	if a.improveHandler != nil {
		a.improveHandler.SetCompleter(c, func() []api.ImproveModel { return improveModels(nil) })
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

func (a *App) registerOrdersRoutes(mux *http.ServeMux, guard bool) {
	if !guard {
		a.ordersHandler.RegisterRoutes(mux, nil)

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

// ordersStewardCompleter bridges internal/orders/domain.Completer to
// internal/steward/domain.AIProvider inside the composition root (ADR 0001, ADR 0020).
type ordersStewardCompleter struct {
	vault   *stewarddomain.Vault
	workDir string
}

func (s ordersStewardCompleter) Complete(
	ctx context.Context,
	providerID, model, systemPrompt, userPrompt string,
) (output, usedProvider, usedModel string, err error) {
	if s.vault == nil {
		return "", "", "", fmt.Errorf("%w: steward provider vault unavailable", ordersdomain.ErrProviderUnconfigured)
	}

	adapter := stewardCompleterAdapter(s)

	output, usedProvider, usedModel, err = adapter.Complete(ctx, providerID, model, systemPrompt, userPrompt)
	if err != nil {
		return "", usedProvider, usedModel, classifyOrdersProviderError(providerID, err)
	}

	return output, usedProvider, usedModel, nil
}

func classifyOrdersProviderError(providerID string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}

	explicit := strings.TrimSpace(providerID) != ""

	if isStewardUnconfiguredError(err) {
		if explicit {
			return fmt.Errorf("%w: %w", ordersdomain.ErrProviderConfig, err)
		}

		return fmt.Errorf("%w: %w", ordersdomain.ErrProviderUnconfigured, err)
	}

	if isStewardConfigError(err) {
		return fmt.Errorf("%w: %w", ordersdomain.ErrProviderConfig, err)
	}

	return err
}

func isStewardUnconfiguredError(err error) bool {
	return errors.Is(err, stewarddomain.ErrMissingAPIKey) ||
		errors.Is(err, stewarddomain.ErrMissingBinary) ||
		strings.Contains(err.Error(), "is disabled")
}

func isStewardConfigError(err error) bool {
	if errors.Is(err, stewarddomain.ErrProviderUnknown) ||
		errors.Is(err, stewarddomain.ErrProviderDisabled) ||
		errors.Is(err, stewarddomain.ErrBadBaseURL) ||
		errors.Is(err, stewarddomain.ErrUnsupportedKind) ||
		errors.Is(err, stewarddomain.ErrBadArg) {
		return true
	}

	msg := err.Error()

	return strings.Contains(msg, "HTTP 401") || strings.Contains(msg, "HTTP 403")
}
