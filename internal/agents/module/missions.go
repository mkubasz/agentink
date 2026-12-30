package module

import "net/http"

// RegisterRoutes adds the routes both listeners serve unguarded: the mission
// list and the session resume brief.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/missions", http.HandlerFunc(m.slices.Dispatch.HandleList))
	mux.Handle("GET /v1/missions/{id}/resume", m.deps.Resume)
}

// RegisterSocketRoutes adds what only the Unix socket serves or serves without
// a guard: the mission launch and control routes, `register` (an agent that
// started itself) and the branch buttons.
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	m.registerActivitySocket(mux)
	m.registerFilesSocket(mux)
	m.registerReviewsSocket(mux)
	m.registerChangesSocket(mux)
	m.registerDispatchSocket(mux)
	m.registerBranchesSocket(mux)
}

func (m *Module) registerDispatchSocket(mux *http.ServeMux) {
	d := m.slices.Dispatch
	if d == nil {
		return
	}

	mux.Handle("POST /v1/missions/preview", http.HandlerFunc(d.HandlePreview))
	mux.Handle("POST /v1/missions", http.HandlerFunc(d.HandleLaunch))
	mux.Handle("POST /v1/missions/register", http.HandlerFunc(d.HandleRegister))
	mux.Handle("POST /v1/projects/{slug}/missions/preview", http.HandlerFunc(d.HandlePreview))
	mux.Handle("POST /v1/projects/{slug}/missions", http.HandlerFunc(d.HandleLaunch))
	mux.Handle("POST /v1/missions/{id}/focus", http.HandlerFunc(d.HandleFocus))
	mux.Handle("POST /v1/missions/{id}/input", http.HandlerFunc(d.HandleSendInput))
	mux.Handle("POST /v1/missions/{id}/stop", http.HandlerFunc(d.HandleStop))
	mux.Handle("POST /v1/missions/{id}/finish", http.HandlerFunc(d.HandleFinish))
	mux.Handle("POST /v1/missions/{id}/reopen", http.HandlerFunc(d.HandleReopen))
	mux.Handle("POST /v1/missions/{id}/requeue", http.HandlerFunc(d.HandleRequeue))
	mux.Handle("POST /v1/missions/{id}/release", http.HandlerFunc(d.HandleRelease))
}

// registerBranchesSocket adds the panel's buttons of a held or failed branch,
// when the machines' port is on.
func (m *Module) registerBranchesSocket(mux *http.ServeMux) {
	if b := m.slices.Branches; b != nil {
		mux.Handle("POST /v1/missions/{id}/push/release", http.HandlerFunc(b.HandleRelease))
		mux.Handle("POST /v1/missions/{id}/push/drop", http.HandlerFunc(b.HandleDrop))
	}
}

// RegisterWebRoutes adds the same launch and control routes to the loopback TCP
// mux, each behind the launch guard (ADR 0013). `register` is not among them:
// only an agent on the machine's socket may register itself.
func (m *Module) RegisterWebRoutes(mux *http.ServeMux) {
	m.registerActivityWeb(mux)
	m.registerFilesWeb(mux)
	m.registerReviewsWeb(mux)
	m.registerChangesWeb(mux)
	m.registerWorktreeWeb(mux)
	m.registerDispatchWeb(mux)
	m.registerBranchesWeb(mux)
}

func (m *Module) registerDispatchWeb(mux *http.ServeMux) {
	d, g := m.slices.Dispatch, m.guard
	if d == nil {
		return
	}

	mux.Handle("POST /v1/missions/preview", g(http.HandlerFunc(d.HandlePreview)))
	mux.Handle("POST /v1/missions", g(http.HandlerFunc(d.HandleLaunch)))
	mux.Handle("POST /v1/projects/{slug}/missions/preview", g(http.HandlerFunc(d.HandlePreview)))
	mux.Handle("POST /v1/projects/{slug}/missions", g(http.HandlerFunc(d.HandleLaunch)))
	mux.Handle("POST /v1/missions/{id}/focus", g(http.HandlerFunc(d.HandleFocus)))
	mux.Handle("POST /v1/missions/{id}/input", g(http.HandlerFunc(d.HandleSendInput)))
	mux.Handle("POST /v1/missions/{id}/stop", g(http.HandlerFunc(d.HandleStop)))
	mux.Handle("POST /v1/missions/{id}/finish", g(http.HandlerFunc(d.HandleFinish)))
	mux.Handle("POST /v1/missions/{id}/reopen", g(http.HandlerFunc(d.HandleReopen)))
	mux.Handle("POST /v1/missions/{id}/requeue", g(http.HandlerFunc(d.HandleRequeue)))
	mux.Handle("POST /v1/missions/{id}/release", g(http.HandlerFunc(d.HandleRelease)))
}

func (m *Module) registerBranchesWeb(mux *http.ServeMux) {
	g := m.guard

	if b := m.slices.Branches; b != nil {
		mux.Handle("POST /v1/missions/{id}/push/release", g(http.HandlerFunc(b.HandleRelease)))
		mux.Handle("POST /v1/missions/{id}/push/drop", g(http.HandlerFunc(b.HandleDrop)))
	}
}
