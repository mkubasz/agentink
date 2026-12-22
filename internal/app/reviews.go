package app

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// reviewRoutes registers the owner's review of a mission's changes (ADR 0034).
// Only the panel writes one: an agent on the socket reads the review it is told
// of, and can neither accept its own work nor send itself back to it.
func (a *App) reviewRoutes() {
	a.mux.Handle("GET /v1/missions/{id}/reviews", http.HandlerFunc(a.reviewChanges.HandleList))
	a.mux.Handle("GET /v1/reviews/{rid}", http.HandlerFunc(a.reviewChanges.HandleShow))

	for pattern, h := range map[string]http.HandlerFunc{
		"GET /v1/missions/{id}/reviews":                  a.reviewChanges.HandleList,
		"PUT /v1/missions/{id}/review/comments/{cid}":    a.reviewChanges.HandlePutComment,
		"DELETE /v1/missions/{id}/review/comments/{cid}": a.reviewChanges.HandleRemoveComment,
		"POST /v1/missions/{id}/review/finish":           a.reviewChanges.HandleFinish,
		"POST /v1/reviews/{rid}/deliver":                 a.reviewChanges.HandleDeliver,
	} {
		a.webMux.Handle(pattern, httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h))
	}
}
