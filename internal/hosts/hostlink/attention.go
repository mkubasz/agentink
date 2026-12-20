package hostlink

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var errNotStored = errors.New("hostlink: the list could not be stored")

const (
	kindRefusedItem = "refused_item"

	maxRefused   = 200
	maxDismissed = 1000
)

// sawRefused takes the machine's list of refused items, the newest of them.
func (r *record) sawRefused(list []*hostpb.Refused) {
	r.Refused = nil

	for _, it := range list[max(0, len(list)-maxRefused):] {
		if it.GetId() == "" {
			continue // the owner could not take it off the list
		}

		at, err := time.Parse(time.RFC3339, it.GetAt())
		if err != nil {
			at = r.LastSeen
		}

		r.Refused = append(r.Refused, api.HostAttention{
			ID: oneLine(it.GetId(), maxWord), Kind: kindRefusedItem, Name: oneLine(it.GetKind(), maxWord),
			Reason: oneLine(it.GetReason(), maxReason), At: at.UTC().Format(api.HostTime),
		})
	}
}

// attention is what the owner has not seen yet.
func (r *record) attention() []api.HostAttention {
	out := []api.HostAttention{}

	for _, a := range r.Refused {
		if !slices.Contains(r.Dismissed, a.ID) {
			out = append(out, a)
		}
	}

	return out
}

// Dismiss takes an entry off the owner's list. Its id is remembered: the machine
// keeps the refused item and names it at every connect.
func (h *Handler) Dismiss(host, id string) error {
	if _, ok := h.hosts.Get(host); !ok {
		return ErrNoHost
	}

	l := h.link(host)

	l.mu.Lock()
	defer l.mu.Unlock()

	if !slices.ContainsFunc(l.record.attention(), func(a api.HostAttention) bool { return a.ID == id }) {
		return ErrNoAttention
	}

	before := l.record.Dismissed
	l.record.Dismissed = append(slices.Clone(before), id)
	l.record.Dismissed = l.record.Dismissed[max(0, len(l.record.Dismissed)-maxDismissed):]

	if err := h.save(host, l); err != nil {
		l.record.Dismissed = before

		return err
	}

	return nil
}

// HandleDismiss handles DELETE /v1/hosts/{name}/attention/{id}.
func (h *Handler) HandleDismiss(w http.ResponseWriter, r *http.Request) {
	err := h.Dismiss(r.PathValue("name"), r.PathValue("id"))

	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNoHost), errors.Is(err, ErrNoAttention):
		httpapi.WriteError(w, http.StatusNotFound, err)
	default:
		h.logger.Error("the attention list was not stored", "error", err)
		httpapi.WriteError(w, http.StatusInternalServerError, errNotStored)
	}
}
