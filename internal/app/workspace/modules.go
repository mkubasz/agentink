package workspace

import (
	"context"
	"slices"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
)

// moduleMarks finds the module a file of a mission's repository belongs to.
type moduleMarks struct {
	modules   []api.ProjectModule
	consumers []projdomain.ModuleConsumer
	place     gitrepo.Place
}

// moduleMarks reads the map of project for a mission that works in repo: the
// project's own repository, a worktree of it, or a repository inside the
// project folder. A project with nothing to mark costs no git command.
func (svc *Service) moduleMarks(ctx context.Context, repo missionRepo, project string) moduleMarks {
	marks := moduleMarks{modules: svc.modules.Get(project).Modules, consumers: svc.modules.Consumers(project)}
	if !slices.ContainsFunc(marks.modules, projdomain.IsCritical) && len(marks.consumers) == 0 {
		return moduleMarks{}
	}

	proj, err := svc.registry.Get(project)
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
