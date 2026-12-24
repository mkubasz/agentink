// Package manage is the vertical HTTP slice of the isolated Orders bounded
// context (internal/orders/): CRUD and the idempotent legacy import (ADR 0020).
package manage

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const errMsgRequestBodyTooBig = "request body too large"

var errJudge = errors.New("orders: only the owner changes the judge's prompt, in the panel")

// Options wires the Orders HTTP slice.
type Options struct {
	Store     *domain.Store
	OnChanged func(action, orderID string)
}

// Handler serves /v1/orders* endpoints.
type Handler struct {
	store     *domain.Store
	onChanged func(action, orderID string)
	// keepJudge refuses to write the judge's Order.
	keepJudge bool
}

// New constructs an Orders HTTP handler.
func New(opts Options) *Handler {
	return &Handler{store: opts.Store, onChanged: opts.OnChanged}
}

// RegisterRoutes mounts all /v1/orders* routes on mux. When wrapWrite is non-nil,
// every write is wrapped (for example with httpapi.LocalLaunchGuard on the TCP web
// mux).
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
}

// RegisterSocketRoutes mounts the same routes for the agents. They may write every
// Order but the judge's: an agent that sets the judge's prompt would be judged by
// its own words.
func (h *Handler) RegisterSocketRoutes(mux *http.ServeMux) {
	socket := *h
	socket.keepJudge = true
	socket.RegisterRoutes(mux, nil)
}

// refused answers a write to the judge's Order that came over the socket.
func (h *Handler) refused(w http.ResponseWriter, id string) bool {
	if !h.keepJudge || id != domain.JudgeOrderID {
		return false
	}

	httpapi.WriteError(w, http.StatusForbidden, errJudge)

	return true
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

	if h.refused(w, strings.TrimSpace(req.ID)) {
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

	for _, raw := range req.Orders {
		if _, id, _ := domain.ParseImportOrder(raw, time.Now()); h.refused(w, id) {
			return
		}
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
	if h.refused(w, id) {
		return
	}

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

// HandleDelete serves DELETE /v1/orders/{id}.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.refused(w, id) {
		return
	}

	if err := h.store.Delete(id); err != nil {
		writeDomainError(w, err)

		return
	}

	h.notifyChanged("delete", id)
	httpapi.WriteJSON(w, http.StatusOK, api.DeleteOrderResponse{Deleted: id})
}

func (h *Handler) notifyChanged(action, orderID string) {
	if h.onChanged != nil {
		h.onChanged(action, orderID)
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := httpapi.Decode(r, v); err != nil {
		writeDecodeError(w, err)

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
