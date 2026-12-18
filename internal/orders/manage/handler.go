// Package manage is the vertical HTTP slice of the isolated Orders bounded
// context (internal/orders/): exposes CRUD, idempotent legacy import, bounded
// Improvement Pipeline execution, and owner promote/reject sign-off (ADR 0020).
package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	defaultRunTimeout       = 90 * time.Second
	maxConcurrentOrderRuns  = 2
	errMsgRequestBodyTooBig = "request body too large"
)

// Options wires the Orders HTTP slice.
type Options struct {
	Store       *domain.Store
	Completer   domain.Completer
	DefaultMode string
	RunTimeout  time.Duration
	OnChanged   func(action, orderID string)
}

// Handler serves /v1/orders* endpoints with per-order exclusive run locking
// and a bounded global evaluation semaphore.
type Handler struct {
	store      *domain.Store
	runTimeout time.Duration
	onChanged  func(action, orderID string)

	cfgMu       sync.RWMutex
	completer   domain.Completer
	defaultMode string

	runMu  sync.Mutex
	active map[string]struct{}
	sem    chan struct{}
}

// New constructs an Orders HTTP handler.
func New(opts Options) *Handler {
	timeout := opts.RunTimeout
	if timeout <= 0 {
		timeout = defaultRunTimeout
	}

	defaultMode := opts.DefaultMode
	if defaultMode == "" {
		defaultMode = domain.ModeAuto
	}

	return &Handler{
		store:       opts.Store,
		runTimeout:  timeout,
		onChanged:   opts.OnChanged,
		completer:   opts.Completer,
		defaultMode: defaultMode,
		active:      make(map[string]struct{}),
		sem:         make(chan struct{}, maxConcurrentOrderRuns),
	}
}

// SetCompleter swaps the AI completer at runtime (used by App.SetOrdersCompleter
// in tests) and enables auto mode when a non-nil completer is supplied.
func (h *Handler) SetCompleter(c domain.Completer) {
	h.cfgMu.Lock()
	h.completer = c

	if c != nil {
		h.defaultMode = domain.ModeAuto
	}

	h.cfgMu.Unlock()
}

// RegisterRoutes mounts all /v1/orders* routes on mux. When wrapWrite is
// non-nil, every write, import, and evaluation route is wrapped (for example
// with httpapi.LocalLaunchGuard on the TCP web mux).
func (h *Handler) RegisterRoutes(mux *http.ServeMux, wrapWrite func(http.Handler) http.Handler) {
	wrap := func(fn http.HandlerFunc) http.Handler {
		if wrapWrite != nil {
			return wrapWrite(fn)
		}

		return fn
	}

	mux.Handle("GET /v1/orders", http.HandlerFunc(h.HandleList))
	mux.Handle("GET /v1/orders/{id}", http.HandlerFunc(h.HandleGet))
	mux.Handle("POST /v1/orders", wrap(h.HandleCreate))
	mux.Handle("POST /v1/orders/import", wrap(h.HandleImport))
	mux.Handle("PUT /v1/orders/{id}", wrap(h.HandleUpdate))
	mux.Handle("DELETE /v1/orders/{id}", wrap(h.HandleDelete))
	mux.Handle("POST /v1/orders/{id}/run", wrap(h.HandleRun))
	mux.Handle("POST /v1/orders/{id}/decision", wrap(h.HandleDecision))
}

// HandleList serves GET /v1/orders.
func (h *Handler) HandleList(w http.ResponseWriter, _ *http.Request) {
	orders, initialized := h.store.List()
	httpapi.WriteJSON(w, http.StatusOK, api.OrdersListResponse{
		Initialized: initialized,
		Orders:      orders,
	})
}

// HandleGet serves GET /v1/orders/{id}.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := domain.ValidateID(id); err != nil {
		writeDomainError(w, err)

		return
	}

	ord, ok := h.store.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, domain.ErrNotFound)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, api.OrderResponse{Order: ord})
}

// HandleCreate serves POST /v1/orders.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	var req api.CreateOrderRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	ord, err := h.store.Create(req)
	if err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("create", ord.ID)
	httpapi.WriteJSON(w, http.StatusCreated, api.OrderResponse{Order: ord})
}

// HandleImport serves POST /v1/orders/import.
func (h *Handler) HandleImport(w http.ResponseWriter, r *http.Request) {
	var req api.ImportOrdersRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	res, err := h.store.Import(req.Orders, req.SeedDefaults)
	if err != nil {
		writeDomainError(w, err)

		return
	}

	if res.Imported > 0 || res.Seeded {
		h.notifyChanged("import", "")
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}

// HandleUpdate serves PUT /v1/orders/{id}.
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req api.UpdateOrderRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	ord, err := h.store.Update(id, req)
	if err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("update", ord.ID)
	httpapi.WriteJSON(w, http.StatusOK, api.OrderResponse{Order: ord})
}

// HandleDelete serves DELETE /v1/orders/{id}. Returns 409 Conflict if an
// improvement run is currently active on the same Order.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := domain.ValidateID(id); err != nil {
		writeDomainError(w, err)

		return
	}

	if !h.tryLockOrder(id) {
		httpapi.WriteError(w, http.StatusConflict, errors.New("orders: improvement run active on this order"))

		return
	}
	defer h.unlockOrder(id)

	if err := h.store.Delete(id); err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("delete", id)
	httpapi.WriteJSON(w, http.StatusOK, api.DeleteOrderResponse{Deleted: id})
}

// HandleRun serves POST /v1/orders/{id}/run.
func (h *Handler) HandleRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := domain.ValidateID(id); err != nil {
		writeDomainError(w, err)

		return
	}

	var req api.RunOrderRequest
	if !decodeOptionalJSONBody(w, r, &req) {
		return
	}

	if !h.tryLockOrder(id) {
		httpapi.WriteError(w, http.StatusConflict, errors.New("orders: improvement run already in progress"))

		return
	}
	defer h.unlockOrder(id)

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	default:
		httpapi.WriteError(w, http.StatusTooManyRequests, errors.New("orders: too many concurrent improvement runs"))

		return
	}

	ord, ok := h.store.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, domain.ErrNotFound)

		return
	}

	clearWriteDeadline(w)

	runCtx, cancel := context.WithTimeout(r.Context(), h.runTimeout)
	defer cancel()

	completer, defaultMode := h.evalConfig()

	outcome, err := domain.EvaluateOrder(runCtx, ord, req, completer, domain.EvalOptions{
		DefaultMode: defaultMode,
	})
	if err != nil {
		writeEvalError(r.Context(), w, err)

		return
	}

	updated, err := h.store.ApplyRunResult(id, outcome.Result)
	if err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("run", id)
	httpapi.WriteJSON(w, http.StatusOK, api.RunOrderResponse{
		Order: updated,
		Run:   outcome.Meta,
	})
}

// HandleDecision serves POST /v1/orders/{id}/decision. Returns 409 Conflict if
// an improvement run is active on the same Order.
func (h *Handler) HandleDecision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := domain.ValidateID(id); err != nil {
		writeDomainError(w, err)

		return
	}

	var req api.OrderDecisionRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}

	if !h.tryLockOrder(id) {
		httpapi.WriteError(w, http.StatusConflict, errors.New("orders: improvement run active on this order"))

		return
	}
	defer h.unlockOrder(id)

	updated, err := h.store.ApplyDecision(id, req)
	if err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("decision", id)
	httpapi.WriteJSON(w, http.StatusOK, api.OrderResponse{Order: updated})
}

func (h *Handler) evalConfig() (domain.Completer, string) {
	h.cfgMu.RLock()
	defer h.cfgMu.RUnlock()

	return h.completer, h.defaultMode
}

func (h *Handler) tryLockOrder(id string) bool {
	h.runMu.Lock()
	defer h.runMu.Unlock()

	if _, busy := h.active[id]; busy {
		return false
	}

	h.active[id] = struct{}{}

	return true
}

func (h *Handler) unlockOrder(id string) {
	h.runMu.Lock()
	delete(h.active, id)
	h.runMu.Unlock()
}

func (h *Handler) notifyChanged(action, orderID string) {
	if h.onChanged != nil {
		h.onChanged(action, orderID)
	}
}

func clearWriteDeadline(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := httpapi.Decode(r, v); err != nil {
		writeDecodeError(w, err)

		return false
	}

	return true
}

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Body == nil {
		return true
	}

	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, httpapi.MaxBody))
	if err != nil {
		writeDecodeError(w, fmt.Errorf("httpapi: read body: %w", err))

		return false
	}

	if len(bytes.TrimSpace(body)) == 0 {
		return true
	}

	if err := json.Unmarshal(body, v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("httpapi: bad JSON body: %w", err))

		return false
	}

	return true
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		httpapi.WriteJSON(w, http.StatusRequestEntityTooLarge, api.Error{Error: errMsgRequestBodyTooBig})

		return
	}

	httpapi.WriteError(w, http.StatusBadRequest, err)
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrValidation):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}

func writeEvalError(reqCtx context.Context, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		httpapi.WriteError(w, http.StatusGatewayTimeout, errors.New("orders: improvement run timed out"))
	case errors.Is(err, context.Canceled) && reqCtx.Err() != nil:
		httpapi.WriteError(w, http.StatusGatewayTimeout, errors.New("orders: improvement run canceled"))
	case errors.Is(err, domain.ErrProviderUnconfigured):
		httpapi.WriteError(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, domain.ErrProviderConfig), errors.Is(err, domain.ErrProviderFailed):
		httpapi.WriteError(w, http.StatusBadGateway, err)
	default:
		writeDomainError(w, err)
	}
}
