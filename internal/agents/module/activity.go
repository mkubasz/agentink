package module

import (
	"net/http"
	"net/url"

	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// RecordActivity is the slice that takes an agent's activity record and serves
// the timeline.
type RecordActivity interface {
	http.Handler
	ServeRead(http.ResponseWriter, *http.Request)
}

// registerActivitySocket: agents post over the Unix socket only, and the
// timeline is read there too.
func (m *Module) registerActivitySocket(mux *http.ServeMux) {
	s := m.slices
	if s.RecordActivity == nil {
		return
	}

	mux.Handle("POST /v1/missions/{id}/activity", s.RecordActivity)
	mux.Handle("GET /v1/missions/{id}/activity", http.HandlerFunc(s.RecordActivity.ServeRead))
	mux.Handle("GET /v1/missions/{id}/activity/stream", http.HandlerFunc(m.serveActivityStream))
	mux.Handle("DELETE /v1/missions/{id}/activity", s.DeleteActivity)
}

// registerActivityWeb: on TCP the timeline is only read, and only behind the
// launch guard, because it holds full tool inputs and results. A record is
// never accepted there.
func (m *Module) registerActivityWeb(mux *http.ServeMux) {
	s, g := m.slices, m.guard
	if s.RecordActivity == nil {
		return
	}

	mux.Handle("GET /v1/missions/{id}/activity", g(http.HandlerFunc(s.RecordActivity.ServeRead)))
	mux.Handle("GET /v1/missions/{id}/activity/stream", g(http.HandlerFunc(m.serveActivityStream)))
	mux.Handle("DELETE /v1/missions/{id}/activity", g(s.DeleteActivity))
}

// serveActivityStream is GET /v1/missions/{id}/activity/stream: the activity
// broker, apart from the main stream, narrowed to one run. Each event is a
// nudge (the record's seq); the timeline reads it through GET.
func (m *Module) serveActivityStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !activitylog.ValidID(id) {
		httpapi.WriteError(w, http.StatusBadRequest, activitylog.ErrBadID)

		return
	}

	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = url.Values{"subject": {"mission/" + id}}.Encode()
	m.slices.ActivityLive.ServeHTTP(w, r2)
}
