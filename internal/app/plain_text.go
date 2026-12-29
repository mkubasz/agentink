package app

import (
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// agentTextRoutes answer with what agents, repositories and machines wrote, for the
// panel to show. The rest of the API stays as it is: a file's contents, a path that
// the panel sends back, a text that the owner edits there and saves. The panel cleans
// the last kind where it shows it: an expedition of Scout, an order's candidate.
var agentTextRoutes = map[string]bool{
	"GET /v1/hosts":                           true,
	"GET /v1/inbox":                           true,
	"GET /v1/knowledge/graph":                 true,
	"GET /v1/knowledge/reports":               true,
	"POST /v1/knowledge/report":               true,
	"GET /v1/missions":                        true,
	"GET /v1/missions/{id}/activity":          true,
	"GET /v1/missions/{id}/resume":            true,
	"GET /v1/plans":                           true,
	"GET /v1/projects/{slug}/modules/shipped": true,
	"GET /v1/projects/{slug}/specs/{id}":      true,
	"GET /v1/questions/{id}":                  true,
	"GET /v1/scout/expeditions":               true,
	"GET /v1/specs":                           true,
}

// webRoutes is the panel's side of the API. The Unix socket has the same routes
// with every byte: `ink` cleans what it prints, and its --json is raw.
func (a *App) webRoutes() http.Handler {
	shown := httpapi.PlainText(a.webMux)

	return a.gate(a.webMux, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := a.webMux.Handler(r); agentTextRoutes[pattern] {
			shown.ServeHTTP(w, r)

			return
		}

		a.webMux.ServeHTTP(w, r)
	}))
}
