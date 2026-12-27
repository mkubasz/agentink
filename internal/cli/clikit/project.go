package clikit

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ProjectFor is the project named, or the one the working directory is in.
func (c *Env) ProjectFor(ctx context.Context, slug string) (api.Project, error) {
	projects, err := c.Client.Projects(ctx)
	if err != nil {
		return api.Project{}, err
	}

	if slug == "" {
		slug = bestProject(projects, c.Cwd).Slug
	}

	for _, p := range projects {
		if slug != "" && p.Slug == slug {
			return p, nil
		}
	}

	return api.Project{}, fmt.Errorf("no registered project %q (pass --project <slug>)", slug)
}

// ProjectFromCwd is the slug of the project the working directory is in, or "".
func (c *Env) ProjectFromCwd(ctx context.Context) string {
	if c.Cwd == "" {
		return ""
	}

	projects, err := c.Client.Projects(ctx)
	if err != nil {
		return ""
	}

	return bestProject(projects, c.Cwd).Slug
}

// bestProject is the deepest project whose path holds dir.
func bestProject(projects []api.Project, dir string) api.Project {
	var best api.Project

	if dir == "" {
		return best
	}

	cwd := filepath.Clean(dir)

	for _, p := range projects {
		if (cwd == p.Path || strings.HasPrefix(cwd, p.Path+string(filepath.Separator))) && len(p.Path) > len(best.Path) {
			best = p
		}
	}

	return best
}

// EmptyDash is s, or "-" when it is empty.
func EmptyDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}
