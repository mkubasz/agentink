package daemon

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var (
	errNotHere = errors.New("not on a host: this machine runs agents for a hub, which has the rest")
	errOneOf   = errors.New("name one refused item or one project")
)

// handler serves `agentink-cli` on this machine.
func (d *Daemon) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteJSON(w, http.StatusOK, api.Status{Version: d.version, DataDir: d.dataDir, Render: "off", WebDAV: "off", Projects: len(d.Status().Projects)})
	})
	mux.HandleFunc("GET /v1/host", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteJSON(w, http.StatusOK, d.Status())
	})
	mux.HandleFunc("POST /v1/host/retry", d.handleRetry)
	mux.HandleFunc("POST /v1/host/projects", d.handleAddProject)
	mux.HandleFunc("GET /v1/projects", d.handleProjects)
	mux.HandleFunc("GET /v1/missions", d.handleMissions)
	mux.HandleFunc("GET /v1/missions/{id}", d.handleMission)
	mux.HandleFunc("POST /v1/missions/register", d.handleRegister)
	mux.HandleFunc("POST /v1/missions/{id}/activity", d.handleActivity)
	mux.HandleFunc("POST /v1/questions", d.handleAsk)
	mux.HandleFunc("GET /v1/questions/{id}", d.handleQuestion)
	mux.HandleFunc("POST /v1/questions/{id}/withdraw", d.handleWithdraw)
	mux.HandleFunc("GET /v1/events", d.handleEvents)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		httpapi.WriteError(w, http.StatusNotFound, errNotHere)
	})

	return httpapi.LogAccess(d.logger, httpapi.RecoverPanic(d.logger, mux))
}

// Status is the daemon as `agentink-cli host status` shows it.
func (d *Daemon) Status() api.HostSelf {
	st := d.state()

	d.mu.Lock()
	defer d.mu.Unlock()

	out := api.HostSelf{
		Host: d.id.Host, Hub: d.id.Hub, Link: d.link, Problem: d.problem, Version: d.version, Limit: d.limit,
		WaitingItems: d.spool.Waiting(), Projects: append([]string{}, d.known.Projects...), Refused: []api.HostRefused{},
		Kept: d.branches.keptNow(),
	}

	if d.dialing != nil {
		out.Problem = noHub(d.id.Hub, d.dialing())
	}

	if !d.known.LastContact.IsZero() {
		out.LastContact = d.known.LastContact.Format(api.HostTime)
	}

	for _, r := range st.GetRefused() {
		out.Refused = append(out.Refused, api.HostRefused{ID: r.GetId(), Kind: r.GetKind(), Reason: r.GetReason(), At: r.GetAt()})
	}

	return out
}

func (d *Daemon) handleRetry(w http.ResponseWriter, r *http.Request) {
	var req api.HostRetryRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if (req.ID == "") == (req.Project == "") {
		httpapi.WriteError(w, http.StatusBadRequest, errOneOf)

		return
	}

	n, err := 1, error(nil)
	if req.ID != "" {
		err = d.spool.Retry(req.ID)
	} else {
		n, err = d.spool.RetryProject(req.Project)
	}

	switch {
	case errors.Is(err, spool.ErrNoRefused):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, api.HostRetryResponse{Retried: n})
	}
}
