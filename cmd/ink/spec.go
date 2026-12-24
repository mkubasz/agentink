package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const maxCompactSpecLines = 40

func (c *cli) spec(args []string) error {
	if len(args) == 0 {
		return usageError{"spec needs a subcommand: ls, show, new, move, level, log or sync"}
	}

	switch args[0] {
	case "ls", subcmdList:
		return c.specList(args[1:])
	case subcmdShow:
		return c.specShow(args[1:])
	case "move":
		return c.specMove(args[1:])
	case "log":
		return c.specLog(args[1:])
	case "level":
		return c.specLevel(args[1:])
	case "new":
		return c.specNew(args[1:])
	case "sync":
		return c.specSync(args[1:])
	default:
		return usageError{fmt.Sprintf("unknown spec subcommand %q", args[0])}
	}
}

func (c *cli) specList(args []string) error {
	fs := flag.NewFlagSet("ink spec ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	planID := fs.String("plan", "", "plan id")
	column := fs.String("column", "", "kanban column")
	area := fs.String("area", "", "area filter")
	status := fs.String("status", "", "status filter")
	all := fs.Bool("all", false, "include archived specs")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"spec ls takes no positional arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	q := map[string]string{
		keyProject: *project,
		"plan_id":  *planID,
		keyColumn:  *column,
		keyArea:    *area,
		keyStatus:  *status,
	}
	if *all {
		q["include_archived"] = "true"
	}

	specs, err := c.client.Specs(ctx, q)
	if err != nil {
		return err
	}

	if specs == nil {
		specs = []api.SpecSummary{}
	}

	return c.print(specs, func() string {
		if len(specs) == 0 {
			return "no specs\n"
		}

		var b strings.Builder

		for _, s := range specs {
			qPart := ""
			if s.OpenQuestions > 0 {
				qPart = fmt.Sprintf(" %dQ", s.OpenQuestions)
			}

			writeLinef(&b, "%-8s %-10s %-7s [%d/%d]%s  %s (%s)\n",
				s.ID, s.Column, s.Status, s.TasksDone, s.TasksTotal, qPart, s.Title, s.Project)
		}

		return b.String()
	})
}

func (c *cli) specShow(args []string) error {
	fs := flag.NewFlagSet("ink spec show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	full := fs.Bool("full", false, "print full raw markdown")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"spec show takes one argument: <ID>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	detail, err := c.client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	return c.print(detail, func() string {
		if *full {
			out := detail.AgentContext.RawMarkdown
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}

			return out
		}

		return formatCompactSpec(detail)
	})
}

func formatCompactSpec(d api.SpecDetail) string {
	lines := []string{
		linef("%s — %s", d.ID, d.Title),
		linef("project: %s · column: %s · step: %s · status: %s · level: %s", d.Project, d.Column, d.Step, d.Status, d.Level),
	}

	if d.Summary != "" {
		lines = append(lines, linef("summary: %s", d.Summary))
	}

	if d.PlanID != "" || d.Area != "" {
		lines = append(lines, linef("plan: %s · area: %s", emptyDash(d.PlanID), emptyDash(d.Area)))
	}

	var openQs []api.InboxRow

	for _, q := range d.Questions {
		if !answered(q.Status) {
			openQs = append(openQs, q)
		}
	}

	if len(openQs) > 0 {
		lines = append(lines, linef("open questions (%d):", len(openQs)))
		for _, q := range openQs {
			lines = append(lines, linef("  - %s [%s] %s", q.QuestionID, q.Kind, q.Title))
		}
	}

	if len(d.Tasks) > 0 {
		lines = append(lines, linef("tasks (%d/%d done):", d.TasksDone, d.TasksTotal))
		for _, t := range d.Tasks {
			mark := " "
			if t.Done {
				mark = "x"
			}

			lines = append(lines, linef("  [%s] %d. %s", mark, t.Index, t.Text))
		}
	}

	if len(lines) > maxCompactSpecLines {
		dropped := len(lines) - (maxCompactSpecLines - 1)
		lines = append(lines[:maxCompactSpecLines-1], linef("... (+%d more; use --full)", dropped))
	}

	return strings.Join(lines, "\n") + "\n"
}

func (c *cli) specMove(args []string) error {
	fs := flag.NewFlagSet("ink spec move", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	status := fs.String("status", "", "status: todo|doing|blocked|done")
	note := fs.String("note", "", "optional single-line log note")
	origin := fs.String("origin", "", "who writes: flow (spec-flow's own vault copy)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return usageError{"spec move takes two arguments: <ID> <column|step>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.moveSpec(ctx, slug, pos[0], api.MoveSpecRequest{Column: pos[1], Status: *status, Note: *note, Origin: *origin})
	if err != nil {
		return err
	}

	return c.print(updated, func() string {
		return linef("moved %s (%s) -> %s (%s)\n", updated.ID, updated.Project, updated.Column, updated.Status)
	})
}

// moveSpec moves the spec as the hub has it now, judged by the checkout around the
// current directory. From outside the project the hub picks the folder.
func (c *cli) moveSpec(ctx context.Context, slug, id string, req api.MoveSpecRequest) (api.SpecDetail, error) {
	cur, err := c.client.SpecDetail(ctx, slug, id)
	if err != nil {
		return api.SpecDetail{}, err //nolint:wrapcheck // the client's errors are already named
	}

	req.SpecHash = cur.SpecHash

	if _, at, err := c.checkoutHere(ctx, slug); err == nil {
		req.Folder = at.Root
	}

	return c.client.MoveSpec(ctx, slug, id, req) //nolint:wrapcheck // the client's errors are already named
}

func (c *cli) specLog(args []string) error {
	fs := flag.NewFlagSet("ink spec log", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return usageError{"spec log takes two arguments: <ID> \"<message>\""}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	cur, err := c.client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.client.LogSpec(ctx, slug, pos[0], api.LogSpecRequest{
		SpecHash: cur.SpecHash,
		Message:  pos[1],
	})
	if err != nil {
		return err
	}

	return c.print(updated, func() string {
		return linef("logged %s (%s): %s\n", updated.ID, updated.Project, pos[1])
	})
}

func (c *cli) specLevel(args []string) error {
	fs := flag.NewFlagSet("ink spec level", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	note := fs.String("note", "", "single-line reason (required)")
	origin := fs.String("origin", "", "who writes: flow")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 2 || *note == "" {
		return usageError{"spec level takes <ID> <light|medium|high> --note \"<who>: <why>\""}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	cur, err := c.client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.client.SetSpecLevel(ctx, slug, pos[0], api.SetSpecLevelRequest{
		SpecHash: cur.SpecHash, Level: pos[1], Note: *note, Origin: *origin,
	})
	if err != nil {
		return err
	}

	return c.print(updated, func() string {
		return linef("level %s (%s): %s\n", updated.ID, updated.Project, pos[1])
	})
}

// specNew registers a spec file /spec-new wrote: the path is taken from the
// working directory and sent relative to the project's root.
func (c *cli) specNew(args []string) error {
	fs := flag.NewFlagSet("ink spec new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	origin := fs.String("origin", "", "who writes: flow")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"spec new takes one argument: <path to the spec file>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	proj, err := c.projectFor(ctx, *project)
	if err != nil {
		return err
	}

	abs := pos[0]
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(c.cwd, abs)
	}

	rel, err := filepath.Rel(proj.Path, filepath.Clean(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("spec new: %s is outside project %s", pos[0], proj.Slug)
	}

	d, err := c.client.RegisterSpec(ctx, proj.Slug, api.RegisterSpecRequest{Path: filepath.ToSlash(rel), Origin: *origin})
	if err != nil {
		return err
	}

	return c.print(d, func() string {
		return linef("registered %s (%s) in %s\n", d.ID, d.Project, d.Column)
	})
}

// projectFor is the project named, or the one the working directory is in.
func (c *cli) projectFor(ctx context.Context, slug string) (api.Project, error) {
	projects, err := c.client.Projects(ctx)
	if err != nil {
		return api.Project{}, err
	}

	if slug == "" {
		slug = bestProject(projects, c.cwd).Slug
	}

	for _, p := range projects {
		if slug != "" && p.Slug == slug {
			return p, nil
		}
	}

	return api.Project{}, fmt.Errorf("no registered project %q (pass --project <slug>)", slug)
}

func (c *cli) resolveSpecProject(ctx context.Context, explicit, specID string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}

	if slug := c.projectFromCwd(ctx); slug != "" {
		return slug, nil
	}

	specs, err := c.client.Specs(ctx, map[string]string{"include_archived": "true"})
	if err != nil {
		return "", err
	}

	var matches []string

	for _, s := range specs {
		if s.ID == specID {
			matches = append(matches, s.Project)
		}
	}

	switch len(matches) {
	case 0:
		return "", fmt.Errorf("spec %q not found (pass --project <slug>)", specID)
	case 1:
		return matches[0], nil
	default:
		sort.Strings(matches)

		return "", fmt.Errorf("spec %q matches multiple projects (%s): pass --project <slug>", specID, strings.Join(matches, ", "))
	}
}

func (c *cli) projectFromCwd(ctx context.Context) string {
	if c.cwd == "" {
		return ""
	}

	projects, err := c.client.Projects(ctx)
	if err != nil {
		return ""
	}

	return bestProject(projects, c.cwd).Slug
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

func emptyDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}
