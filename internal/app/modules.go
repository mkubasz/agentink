package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/projects/modulemap"
)

// moduleRoutes lets both listeners read the map and only the panel's write it
// (ADR 0021).
func (a *App) moduleRoutes() {
	h := modulemap.New(a.bus, a.registry, a.modules, nil)

	for _, mux := range []*http.ServeMux{a.mux, a.webMux} {
		mux.Handle("GET /v1/projects/{slug}/modules", http.HandlerFunc(h.HandleGet))
		mux.HandleFunc("GET /v1/projects/{slug}/modules/shipped", a.handleShippedModules)
	}

	a.webMux.Handle("PUT /v1/projects/{slug}/modules", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, http.HandlerFunc(h.HandlePut)))
}

// moduleMarks finds the module a file of a mission's repository belongs to.
type moduleMarks struct {
	modules   []api.ProjectModule
	consumers []projdomain.ModuleConsumer
	place     gitrepo.Place
}

// moduleMarks reads the map of project for a mission that works in repo: the
// project's own repository, a worktree of it, or a repository inside the
// project folder. A project with nothing to mark costs no git command.
func (a *App) moduleMarks(ctx context.Context, repo missionRepo, project string) moduleMarks {
	marks := moduleMarks{modules: a.modules.Get(project).Modules, consumers: a.modules.Consumers(project)}
	if !slices.ContainsFunc(marks.modules, projdomain.IsCritical) && len(marks.consumers) == 0 {
		return moduleMarks{}
	}

	proj, err := a.registry.Get(project)
	if err != nil {
		return moduleMarks{}
	}

	root := repo.Root
	if repo.dirGone {
		root = proj.Path // the same repository, so the same place in it
	}

	place, ok := gitrepo.Locate(ctx, root, proj.Path)
	if !ok {
		return moduleMarks{}
	}

	marks.place = place

	return marks
}

// critical is the name of the critical module the file belongs to.
func (m moduleMarks) critical(file string) (string, bool) {
	path, inside := m.place.InFolder(file)
	if !inside {
		return "", false
	}

	mod, ok := projdomain.CriticalModule(m.modules, path)
	if !ok {
		return "", false
	}

	return mod.Name, true
}

// usedBy lists the projects that depend on the file or on a folder above it.
func (m moduleMarks) usedBy(file string) []string {
	path, inside := m.place.InFolder(file)
	if !inside {
		return nil
	}

	var out []string

	for _, c := range m.consumers {
		if projdomain.PathInside(c.Path, path) {
			out = appendNew(out, c.Project)
		}
	}

	return out
}
