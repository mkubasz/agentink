package workspace

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) project(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("project needs a subcommand: add or list")
	}

	switch args[0] {
	case clikit.SubAdd:
		return c.projectAdd(args[1:])
	case clikit.SubList:
		if len(args) > 1 {
			return clikit.Usage("project list takes no arguments")
		}

		return c.projectList()
	default:
		return clikit.Usage(fmt.Sprintf("unknown project subcommand %q", args[0]))
	}
}

func (c *cli) projectAdd(args []string) error {
	fs := flag.NewFlagSet("agentink-cli project add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("slug", "", "slug (default: the directory name)")
	name := fs.String("name", "", "display name (default: the slug)")
	specsDir := fs.String("specs-dir", "", "relative specs directory (default: docs/specs)")
	orch := fs.String("orchestrator", "", "herdr, rex, headless or none")
	projType := fs.String("type", "", "project type (e.g. go, python, web)")
	place := fs.String("place", "", "map place id of the city (e.g. roma, carthago)")

	var tags clikit.StringSliceFlag

	fs.Var(&tags, "tag", "project tag (repeatable)")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) > 1 {
		return clikit.Usage("project add takes at most one positional argument: [path] (default: current directory)")
	}

	path := c.Cwd
	if len(positional) == 1 {
		path = positional[0]
		if !filepath.IsAbs(path) {
			path = filepath.Join(c.Cwd, path)
		}
	}

	path = filepath.Clean(path)

	if *slug == "" {
		*slug = strings.ToLower(filepath.Base(path))
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	p, err := c.Client.RegisterProject(ctx, api.RegisterProjectRequest{
		Slug: *slug, Name: *name, Path: path, SpecsDir: *specsDir, Orchestrator: *orch, Type: *projType, Tags: []string(tags), Place: *place,
	})
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(p, func() string {
		return clikit.Linef("registered %s (%s) at %s, specs in %s, orchestrator %s\n", p.Slug, p.Name, p.Path, p.SpecsDir, p.Orchestrator)
	})
}

func (c *cli) projectList() error {
	ctx, cancel := c.Ctx()
	defer cancel()

	projects, err := c.Client.Projects(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	if projects == nil {
		projects = []api.Project{}
	}

	return c.Print(projects, func() string {
		if len(projects) == 0 {
			return "no projects: agentink-cli project add <path>\n"
		}

		var b strings.Builder
		for _, p := range projects {
			clikit.WriteLinef(&b, "%-16s %-10s %s\n", p.Slug, p.Orchestrator, p.Path)
		}

		return b.String()
	})
}
