package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
)

// changedModuleFile is an uncommitted file of a critical module, by its path in
// the project folder.
type changedModuleFile struct {
	Path   string `json:"path"`
	Module string `json:"module"`
}

// moduleListing is what `agentink-cli module ls --json` prints. Checked is false where
// the working directory is no checkout of the project, or git could not read it
// (CheckError), so nothing is known about its files.
type moduleListing struct {
	api.ProjectModulesResponse

	Checked         bool                `json:"checked"`
	CheckError      string              `json:"check_error,omitempty"`
	ChangedCritical []changedModuleFile `json:"changed_critical"`
}

func (c *cli) module(args []string) error {
	if len(args) == 0 {
		return usageError{"module needs a subcommand: ls (the owner edits the map in the panel)"}
	}

	if args[0] != "ls" && args[0] != subcmdList {
		return usageError{fmt.Sprintf("unknown module subcommand %q: only ls (the owner edits the map in the panel)", args[0])}
	}

	return c.moduleList(args[1:])
}

// moduleList informs and never judges: a changed critical module is exit 0.
func (c *cli) moduleList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli module ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String(keyProject, "", "project slug")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"module ls takes no positional arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	project, err := c.projectFor(ctx, *slug)
	if err != nil {
		return err
	}

	modules, err := c.client.Modules(ctx, project.Slug)
	if err != nil {
		return err
	}

	list := moduleListing{ProjectModulesResponse: modules, ChangedCritical: []changedModuleFile{}}

	files, ok, err := uncommittedFiles(ctx, c.cwd, project.Path)

	switch {
	case err != nil:
		list.CheckError = err.Error()
	case ok:
		list.Checked, list.ChangedCritical = true, criticalFiles(modules.Modules, files)
	}

	return c.print(list, func() string { return formatModules(list) })
}

// uncommittedFiles lists what git has not committed in the checkout dir is in,
// by the paths of the project's folder. It is false where dir is in no checkout
// of the project.
func uncommittedFiles(ctx context.Context, dir, folder string) ([]string, bool, error) {
	top, err := gitrepo.Output(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, false, nil // an answer, not a failure
		}

		return nil, false, err
	}

	root := strings.TrimSuffix(string(top), "\n")

	place, ok := gitrepo.Locate(ctx, root, folder)
	if !ok {
		return nil, false, nil
	}

	status, err := gitrepo.Output(ctx, root, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=all")
	if err != nil {
		return nil, false, err
	}

	var files []string

	for _, entry := range agentsdomain.ParseGitStatus(status) {
		if file, inside := place.InFolder(entry.Path); inside {
			files = append(files, file)
		}
	}

	slices.Sort(files)

	return files, true, nil
}

func criticalFiles(modules []api.ProjectModule, files []string) []changedModuleFile {
	out := []changedModuleFile{}

	for _, file := range files {
		if mod, ok := projdomain.CriticalModule(modules, file); ok {
			out = append(out, changedModuleFile{Path: file, Module: mod.Name})
		}
	}

	return out
}

func formatModules(list moduleListing) string {
	if len(list.Modules) == 0 {
		return fmt.Sprintf("no modules are marked in %s (the owner marks them in the panel: Village, Modules)\n", list.Project)
	}

	var b strings.Builder

	fmt.Fprintf(&b, "%s · %d modules · production branch %s\n", list.Project, len(list.Modules), list.ProductionRef)

	for _, m := range list.Modules {
		b.WriteString(formatModule(m, slices.Contains(list.MissingPaths, m.Path)))

		for _, d := range m.Dependencies {
			fmt.Fprintf(&b, "    depends on %s · %s", d.Project, d.Path)

			if slices.ContainsFunc(list.MissingDependencies, func(m api.ModuleDependency) bool { return m.Project == d.Project && m.Path == d.Path }) {
				b.WriteString(" · not in that project now")
			}

			writeNote(&b, d.Note)
		}
	}

	switch {
	case list.CheckError != "":
		fmt.Fprintf(&b, "The uncommitted files here could not be read: %s\n", inert(list.CheckError))
	case !list.Checked:
		fmt.Fprintf(&b, "This directory is not a checkout of %s, so its uncommitted files are not listed.\n", list.Project)
	case len(list.ChangedCritical) == 0:
		b.WriteString("No uncommitted files of critical modules.\n")
	default:
		fmt.Fprintf(&b, "Uncommitted files of critical modules (%d):\n", len(list.ChangedCritical))

		for _, f := range list.ChangedCritical {
			fmt.Fprintf(&b, "  %s  %s\n", inert(f.Path), f.Module)
		}
	}

	return b.String()
}

func formatModule(m api.ProjectModule, missing bool) string {
	var (
		b     strings.Builder
		marks []string
	)

	if m.Name != m.Path {
		marks = append(marks, m.Name)
	}

	mark := " "

	if projdomain.IsCritical(m) {
		mark = "!"

		marks = append(marks, "critical")
	}

	if m.Priority == projdomain.LevelHigh {
		marks = append(marks, "in progress")
	}

	if missing {
		marks = append(marks, "not in the project now")
	}

	fmt.Fprintf(&b, "%s %s", mark, m.Path)

	if len(marks) > 0 {
		b.WriteString("  " + strings.Join(marks, " · "))
	}

	writeNote(&b, m.Note)

	return b.String()
}

func writeNote(b *strings.Builder, note string) {
	if note != "" {
		b.WriteString(" — " + note)
	}

	b.WriteString("\n")
}
