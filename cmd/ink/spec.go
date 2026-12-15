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
		return usageError{"spec needs a subcommand: ls, show, move or log"}
	}

	switch args[0] {
	case "ls", subcmdList:
		return c.specList(args[1:])
	case "show":
		return c.specShow(args[1:])
	case "move":
		return c.specMove(args[1:])
	case "log":
		return c.specLog(args[1:])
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
		"column":   *column,
		"area":     *area,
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

			fmt.Fprintf(&b, "%-8s %-10s %-7s [%d/%d]%s  %s (%s)\n",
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
		fmt.Sprintf("%s — %s", d.ID, d.Title),
		fmt.Sprintf("project: %s · column: %s · step: %s · status: %s · level: %s", d.Project, d.Column, d.Step, d.Status, d.Level),
	}

	if d.Summary != "" {
		lines = append(lines, "summary: "+d.Summary)
	}

	if d.PlanID != "" || d.Area != "" {
		lines = append(lines, fmt.Sprintf("plan: %s · area: %s", emptyDash(d.PlanID), emptyDash(d.Area)))
	}

	var openQs []api.InboxRow

	for _, q := range d.Questions {
		if !answered(q.Status) {
			openQs = append(openQs, q)
		}
	}

	if len(openQs) > 0 {
		lines = append(lines, fmt.Sprintf("open questions (%d):", len(openQs)))
		for _, q := range openQs {
			lines = append(lines, fmt.Sprintf("  - %s [%s] %s", q.QuestionID, q.Kind, q.Title))
		}
	}

	if len(d.Tasks) > 0 {
		lines = append(lines, fmt.Sprintf("tasks (%d/%d done):", d.TasksDone, d.TasksTotal))
		for _, t := range d.Tasks {
			mark := " "
			if t.Done {
				mark = "x"
			}

			lines = append(lines, fmt.Sprintf("  [%s] %d. %s", mark, t.Index, t.Text))
		}
	}

	if len(lines) > maxCompactSpecLines {
		dropped := len(lines) - (maxCompactSpecLines - 1)
		lines = append(lines[:maxCompactSpecLines-1], fmt.Sprintf("... (+%d more; use --full)", dropped))
	}

	return strings.Join(lines, "\n") + "\n"
}

func (c *cli) specMove(args []string) error {
	fs := flag.NewFlagSet("ink spec move", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	status := fs.String("status", "", "status: todo|doing|blocked|done")
	note := fs.String("note", "", "optional single-line log note")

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

	cur, err := c.client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.client.MoveSpec(ctx, slug, pos[0], api.MoveSpecRequest{
		SpecHash: cur.SpecHash,
		Column:   pos[1],
		Status:   *status,
		Note:     *note,
	})
	if err != nil {
		return err
	}

	return c.print(updated, func() string {
		return fmt.Sprintf("moved %s (%s) -> %s (%s)\n", updated.ID, updated.Project, updated.Column, updated.Status)
	})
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
		return fmt.Sprintf("logged %s (%s): %s\n", updated.ID, updated.Project, pos[1])
	})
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

	cwd := filepath.Clean(c.cwd)

	var best api.Project

	for _, p := range projects {
		if (cwd == p.Path || strings.HasPrefix(cwd, p.Path+string(filepath.Separator))) && len(p.Path) > len(best.Path) {
			best = p
		}
	}

	return best.Slug
}

func emptyDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}
