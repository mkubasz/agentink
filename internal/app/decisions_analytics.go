package app

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func (a *App) registerDecisionAnalyticsRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h)
		}

		return h
	}

	mux.Handle("POST /v1/decisions/analytics", wrap(a.handleDecisionAnalytics))
	mux.Handle("POST /v1/decisions/query", wrap(a.handleDecisionQuerySQL))
}

func (a *App) handleDecisionAnalytics(w http.ResponseWriter, r *http.Request) {
	var req api.DecisionAnalyticsRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	res, err := a.duck.AnalyzeDecisions(r.Context(), req)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (a *App) handleDecisionQuerySQL(w http.ResponseWriter, r *http.Request) {
	var req api.DecisionSQLRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	res, err := a.duck.QueryDecisionsSQL(r.Context(), req)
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
