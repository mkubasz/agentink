// Package decisionsapi serves the decision-graph analytics routes of a profile's DuckDB index
// (POST /v1/decisions/analytics and /v1/decisions/query).
package decisionsapi

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Handler serves the routes over one profile's index.
type Handler struct{ Duck *duckindex.Index }

// Register mounts the two routes; guard (nil: none) wraps them for the TCP listener (ADR 0013).
func (h Handler) Register(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	wrap := func(fn http.HandlerFunc) http.Handler {
		if guard != nil {
			return guard(fn)
		}

		return fn
	}

	mux.Handle("POST /v1/decisions/analytics", wrap(h.analytics))
	mux.Handle("POST /v1/decisions/query", wrap(h.querySQL))
}

func (h Handler) analytics(w http.ResponseWriter, r *http.Request) {
	var req api.DecisionAnalyticsRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	res, err := h.Duck.AnalyzeDecisions(r.Context(), req)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (h Handler) querySQL(w http.ResponseWriter, r *http.Request) {
	var req api.DecisionSQLRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	res, err := h.Duck.QueryDecisionsSQL(r.Context(), req)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, duckindex.ErrEmptySQL) ||
			errors.Is(err, duckindex.ErrReadOnlySQL) ||
			errors.Is(err, duckindex.ErrForbiddenSQL) {
			status = http.StatusBadRequest
		}

		httpapi.WriteError(w, status, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}
