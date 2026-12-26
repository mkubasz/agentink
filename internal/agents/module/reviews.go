package module

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/agents/cleanworktree"
)

// ReviewChanges is the slice of the owner's review of a mission's changes
// (ADR 0034): its routes, the wake it reacts to, and a courier it closes.
type ReviewChanges interface {
	EventWorker
	HandleList(http.ResponseWriter, *http.Request)
	HandleShow(http.ResponseWriter, *http.Request)
	HandlePutComment(http.ResponseWriter, *http.Request)
	HandleRemoveComment(http.ResponseWriter, *http.Request)
	HandleFinish(http.ResponseWriter, *http.Request)
	HandleDeliver(http.ResponseWriter, *http.Request)
}

// newWorktreeCleaner builds the slice that lets the owner have a mission's own
// directory removed (ADR 0033).
func newWorktreeCleaner(d Deps) http.Handler {
	return http.HandlerFunc(cleanworktree.New(cleanworktree.Options{
		Bus: d.Bus, Missions: d.Missions, LastLook: d.LastLook,
	}).HandleRemove)
}

// registerReviewsSocket: an agent on the socket reads the review it is told of,
// and can neither accept its own work nor send itself back to it.
func (m *Module) registerReviewsSocket(mux *http.ServeMux) {
	r := m.slices.ReviewChanges
	if r == nil {
		return
	}

	mux.Handle("GET /v1/missions/{id}/reviews", http.HandlerFunc(r.HandleList))
	mux.Handle("GET /v1/reviews/{rid}", http.HandlerFunc(r.HandleShow))
}

// registerReviewsWeb: only the panel writes a review, behind the launch guard.
func (m *Module) registerReviewsWeb(mux *http.ServeMux) {
	r, g := m.slices.ReviewChanges, m.guard
	if r == nil {
		return
	}

	// A table, as the hub always registered it. TestRoutes_Golden reads literal
	// Handle calls only, so these four are not in the golden file; its owner
	// decides whether to pin them (a change to routes.golden is out of scope).
	for pattern, h := range map[string]http.HandlerFunc{
		"GET /v1/missions/{id}/reviews":                  r.HandleList,
		"PUT /v1/missions/{id}/review/comments/{cid}":    r.HandlePutComment,
		"DELETE /v1/missions/{id}/review/comments/{cid}": r.HandleRemoveComment,
		"POST /v1/missions/{id}/review/finish":           r.HandleFinish,
		"POST /v1/reviews/{rid}/deliver":                 r.HandleDeliver,
	} {
		mux.Handle(pattern, g(h))
	}
}

// registerChanges serves GET /v1/missions/{id}/changes (INK-13): what the
// mission's agent wrote since its start and what else is not committed in its
// repository, read-only. The app reads the repository, so it passes the handler.
func (m *Module) registerChangesSocket(mux *http.ServeMux) {
	if m.deps.MissionChanges != nil {
		mux.Handle("GET /v1/missions/{id}/changes", m.deps.MissionChanges)
	}
}

func (m *Module) registerChangesWeb(mux *http.ServeMux) {
	if m.deps.MissionChanges != nil {
		mux.Handle("GET /v1/missions/{id}/changes", m.guard(m.deps.MissionChanges))
	}
}

// registerWorktreeWeb: only the panel removes a mission's directory; an agent on
// the socket cannot take away another's files.
func (m *Module) registerWorktreeWeb(mux *http.ServeMux) {
	mux.Handle("DELETE /v1/missions/{id}/worktree", m.guard(m.worktree))
}
