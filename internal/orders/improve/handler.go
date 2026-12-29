// Package improve is the slice that improves a spec or a prompt with two models:
// one proposes changes, the other judges the text before and after against
// decisions the owner made earlier (ADR 0075). A run outlives its request.
package improve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const defaultCallTimeout = 5 * time.Minute

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(ctx context.Context, e eventlog.Envelope) error
}

// Sources is what belongs to other contexts.
type Sources interface {
	// Spec is a spec as a checkout of the project has it, the usual one when folder is empty.
	Spec(ctx context.Context, project, specID, folder string) (domain.Target, error)
	// Folders are the checkouts of the project that have the spec, the last worked on first.
	Folders(ctx context.Context, project, specID string) ([]api.ImproveFolder, error)
	// Cases are the project's decisions up to now.
	Cases(ctx context.Context, project string) (*domain.CaseBook, error)
	// ChangeSpec writes a proposal into the spec of a run, only when that still has
	// the run's hash, and reads what the spec has now.
	ChangeSpec(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (domain.Target, error)
}

// Options wires the slice.
type Options struct {
	Runs    *domain.ImproveStore
	Orders  *domain.Store
	Sources Sources
	Bus     Publisher
	// Completer calls a model; without one no run starts.
	Completer domain.Completer
	// Models are those that may write or judge.
	Models      func() []api.ImproveModel
	CallTimeout time.Duration
	OnChanged   func(run api.ImproveRun)
	// OnOrderMade is told of the judge's Order when the first run makes it.
	OnOrderMade func(orderID string)
	Logger      *slog.Logger
}

// Handler serves /v1/improve/* and works on one run at a time.
type Handler struct {
	runs        *domain.ImproveStore
	orders      *domain.Store
	sources     Sources
	bus         Publisher
	callTimeout time.Duration
	onChanged   func(run api.ImproveRun)
	onOrderMade func(orderID string)
	logger      *slog.Logger

	// deciding is held while one change is decided, or a run is stopped.
	deciding sync.Mutex

	mu        sync.Mutex
	models    func() []api.ImproveModel
	completer domain.Completer
	cancel    map[string]context.CancelCauseFunc
	closed    bool
	wg        sync.WaitGroup
}

// New returns the handler; Close ends its work.
func New(opts Options) *Handler {
	h := &Handler{
		runs: opts.Runs, orders: opts.Orders, sources: opts.Sources, bus: opts.Bus, models: opts.Models, callTimeout: opts.CallTimeout,
		onChanged: opts.OnChanged, onOrderMade: opts.OnOrderMade, logger: opts.Logger, completer: opts.Completer, cancel: map[string]context.CancelCauseFunc{},
	}

	if h.callTimeout <= 0 {
		h.callTimeout = defaultCallTimeout
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	return h
}

// SetCompleter changes who calls the models, and which there are, for tests.
func (h *Handler) SetCompleter(c domain.Completer, models func() []api.ImproveModel) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.completer, h.models = c, models
}

// offered are the models that a run may use, or nothing when none can be called.
func (h *Handler) offered() (models []api.ImproveModel, ok bool) {
	h.mu.Lock()
	completer, list := h.completer, h.models
	h.mu.Unlock()

	if completer == nil {
		return nil, false
	}

	return list(), true
}

// RegisterRoutes adds the routes to the panel's listener. They are the owner's:
// the socket, which agents use, does not have them.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/improve/settings":                        h.HandleSettings,
		"PUT /v1/improve/settings":                        h.HandleSetSettings,
		"GET /v1/improve/preview":                         h.HandlePreview,
		"POST /v1/improve/runs":                           h.HandleStart,
		"GET /v1/improve/runs":                            h.HandleList,
		"GET /v1/improve/runs/{id}":                       h.HandleGet,
		"POST /v1/improve/runs/{id}/stop":                 h.HandleStop,
		"POST /v1/improve/runs/{id}/proposals/{n}/accept": h.HandleAccept,
		"POST /v1/improve/runs/{id}/proposals/{n}/reject": h.HandleReject,
	} {
		mux.Handle(pattern, guard(fn))
	}
}

// HandleSettings is the strategy of the runs to come, and what else there is.
func (h *Handler) HandleSettings(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.settings())
}

// HandleSetSettings changes the strategy. A run that is going keeps its own.
func (h *Handler) HandleSetSettings(w http.ResponseWriter, r *http.Request) {
	var req api.SetImproveSettingsRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if err := h.runs.SetStrategy(req.Strategy); err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, h.settings())
}

func (h *Handler) settings() api.ImproveSettings {
	offered, _ := h.offered()
	if offered == nil {
		offered = []api.ImproveModel{}
	}

	return api.ImproveSettings{Strategy: h.runs.Strategy(), Strategies: domain.Strategies(offered), Models: offered}
}

// HandlePreview says what a run would do. It asks no model and keeps nothing.
func (h *Handler) HandlePreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	got, err := h.preview(r.Context(), api.StartImproveRequest{
		Kind: q.Get("kind"), Project: q.Get("project"), SpecID: q.Get("spec_id"), OrderID: q.Get("order_id"), Folder: q.Get("folder"),
	})
	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, got)
}

// HandleStart answers 202 with the run; the models are called after that.
func (h *Handler) HandleStart(w http.ResponseWriter, r *http.Request) {
	var req api.StartImproveRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	todo, err := h.prepare(r.Context(), req)
	if err != nil {
		writeError(w, err)

		return
	}

	run, err := h.start(r.Context(), todo)
	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusAccepted, api.ImproveRunResponse{Run: run})
}

// HandleList lists the runs without their texts.
func (h *Handler) HandleList(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, api.ImproveRunsResponse{Runs: h.runs.Runs()})
}

// HandleGet is one run with its text and its cases.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	run, err := h.runs.Run(r.PathValue("id"))
	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, api.ImproveRunResponse{Run: run})
}

// HandleStop ends a run: one that is going is stopped, one that waits is closed.
func (h *Handler) HandleStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	h.deciding.Lock()
	defer h.deciding.Unlock()

	run, err := h.runs.Update(id, func(run *api.ImproveRun) error {
		switch run.State {
		case api.ImproveRunning:
			run.State = api.ImproveStopped
		case api.ImproveWaiting:
			run.State = api.ImproveClosed
		default:
			return fmt.Errorf("%w: the run is %s already", domain.ErrConflict, run.State)
		}

		return nil
	})

	h.stopWork(id, errOver)

	if err != nil {
		writeError(w, err)

		return
	}

	h.changed(run)
	httpapi.WriteJSON(w, http.StatusOK, api.ImproveRunResponse{Run: run})
}

func (h *Handler) changed(run api.ImproveRun) {
	if h.onChanged != nil {
		h.onChanged(run)
	}
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError

	switch {
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrNoModel):
		status = http.StatusConflict
	case errors.Is(err, domain.ErrValidation):
		status = http.StatusBadRequest
	}

	httpapi.WriteError(w, status, err)
}
