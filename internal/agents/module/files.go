package module

import "net/http"

// FileHandlers are the workspace file routes. They read the registered
// projects and mission directories, so the app owns them and passes them in.
type FileHandlers struct {
	Upload         http.Handler
	Attachment     http.Handler
	Content        http.Handler
	Search         http.Handler
	PickFolder     http.Handler
	InstallProject http.Handler
}

func (f FileHandlers) complete() bool {
	return f.Upload != nil && f.Attachment != nil && f.Content != nil &&
		f.Search != nil && f.PickFolder != nil && f.InstallProject != nil
}

// registerFilesSocket adds the workspace file routes to the Unix socket.
func (m *Module) registerFilesSocket(mux *http.ServeMux) {
	f := m.deps.Files
	if !f.complete() {
		return
	}

	mux.Handle("POST /v1/attachments", f.Upload)
	mux.Handle("GET /v1/attachments/{id}/{name}", f.Attachment)
	mux.Handle("GET /v1/files/content", f.Content)
	mux.Handle("GET /v1/files/search", f.Search)
	mux.Handle("POST /v1/system/pick-folder", f.PickFolder)
	mux.Handle("POST /v1/projects/{slug}/install", f.InstallProject)
}

// registerFilesWeb adds the same routes to the TCP mux, each behind the launch
// guard: they read files of the host and write into it.
func (m *Module) registerFilesWeb(mux *http.ServeMux) {
	f, g := m.deps.Files, m.guard
	if !f.complete() {
		return
	}

	mux.Handle("POST /v1/attachments", g(f.Upload))
	mux.Handle("GET /v1/attachments/{id}/{name}", g(f.Attachment))
	mux.Handle("GET /v1/files/content", g(f.Content))
	mux.Handle("GET /v1/files/search", g(f.Search))
	mux.Handle("POST /v1/system/pick-folder", g(f.PickFolder))
	mux.Handle("POST /v1/projects/{slug}/install", g(f.InstallProject))
}
