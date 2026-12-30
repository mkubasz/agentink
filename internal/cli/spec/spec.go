package spec

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/questions"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// MaxCompactSpecLines is the length of `spec show` without --full.
const MaxCompactSpecLines = 40

func (c *cli) spec(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("spec needs a subcommand: ls, show, new, move, level, log, sync or migrate")
	}

	switch args[0] {
	case "ls", clikit.SubList:
		return c.specList(args[1:])
	case clikit.SubShow:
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
	case "migrate":
		return c.specMigrate(args[1:])
	default:
		return clikit.Usage(fmt.Sprintf("unknown spec subcommand %q", args[0]))
	}
}

func (c *cli) specList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	planID := fs.String("plan", "", "plan id")
	column := fs.String("column", "", "kanban column")
	area := fs.String("area", "", "area filter")
	status := fs.String("status", "", "status filter")
	all := fs.Bool("all", false, "include archived specs")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("spec ls takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	q := map[string]string{
		clikit.KeyProject: *project,
		"plan_id":         *planID,
		clikit.KeyColumn:  *column,
		clikit.KeyArea:    *area,
		clikit.KeyStatus:  *status,
	}
	if *all {
		q["include_archived"] = "true"
	}

	specs, err := c.Client.Specs(ctx, q)
	if err != nil {
		return err
	}

	if specs == nil {
		specs = []api.SpecSummary{}
	}

	return c.Print(specs, func() string {
		if len(specs) == 0 {
			return "no specs\n"
		}

		var b strings.Builder

		for _, s := range specs {
			qPart := ""
			if s.OpenQuestions > 0 {
				qPart = fmt.Sprintf(" %dQ", s.OpenQuestions)
			}

			mPart := formatMissionOverlayTag(s.MissionOverlay)

			clikit.WriteLinef(&b, "%-8s %-10s %-7s [%d/%d]%s%s  %s (%s)\n",
				s.ID, s.Column, s.Status, s.TasksDone, s.TasksTotal, qPart, mPart, s.Title, s.Project)
		}

		return b.String()
	})
}

func formatMissionOverlayTag(ov *api.SpecMissionOverlay) string {
	if ov == nil || ov.State == "" {
		return ""
	}

	tag := ov.State
	if ov.NotBefore != nil && ov.State == "scheduled" {
		tag += " " + ov.NotBefore.Local().Format("15:04")
	}

	if ov.Prepared {
		tag += ",prepared"
	}

	return " [" + tag + "]"
}

func (c *cli) specShow(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	full := fs.Bool("full", false, "print full raw markdown")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("spec show takes one argument: <ID>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	detail, err := c.Client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	return c.Print(detail, func() string {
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
		clikit.Linef("%s — %s", d.ID, d.Title),
		clikit.Linef("project: %s · column: %s · step: %s · status: %s · level: %s", d.Project, d.Column, d.Step, d.Status, d.Level),
	}

	if d.Summary != "" {
		lines = append(lines, clikit.Linef("summary: %s", d.Summary))
	}

	if d.PlanID != "" || d.Area != "" {
		lines = append(lines, clikit.Linef("plan: %s · area: %s", clikit.EmptyDash(d.PlanID), clikit.EmptyDash(d.Area)))
	}

	var openQs []api.InboxRow

	for _, q := range d.Questions {
		if !questions.Answered(q.Status) {
			openQs = append(openQs, q)
		}
	}

	if len(openQs) > 0 {
		lines = append(lines, clikit.Linef("open questions (%d):", len(openQs)))
		for _, q := range openQs {
			lines = append(lines, clikit.Linef("  - %s [%s] %s", q.QuestionID, q.Kind, q.Title))
		}
	}

	if len(d.Tasks) > 0 {
		lines = append(lines, clikit.Linef("tasks (%d/%d done):", d.TasksDone, d.TasksTotal))
		for _, t := range d.Tasks {
			mark := " "
			if t.Done {
				mark = "x"
			}

			lines = append(lines, clikit.Linef("  [%s] %d. %s", mark, t.Index, t.Text))
		}
	}

	if len(lines) > MaxCompactSpecLines {
		dropped := len(lines) - (MaxCompactSpecLines - 1)
		lines = append(lines[:MaxCompactSpecLines-1], clikit.Linef("... (+%d more; use --full)", dropped))
	}

	return strings.Join(lines, "\n") + "\n"
}

func (c *cli) specMove(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec move", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	status := fs.String("status", "", "status: todo|doing|blocked|done")
	note := fs.String("note", "", "optional single-line log note")
	origin := fs.String("origin", "", "who writes: flow (spec-flow's own vault copy)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return clikit.Usage("spec move takes two arguments: <ID> <column|step>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.MoveSpec(ctx, slug, pos[0], api.MoveSpecRequest{
		Column: pos[1],
		Status: *status,
		Note:   *note,
		Origin: *origin,
	})
	if err != nil {
		return err
	}

	return c.Print(updated, func() string {
		return clikit.Linef("moved %s (%s) -> %s (%s)\n", updated.ID, updated.Project, updated.Column, updated.Status)
	})
}

func (c *cli) specLog(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec log", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return clikit.Usage("spec log takes two arguments: <ID> \"<message>\"")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	cur, err := c.Client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.Client.LogSpec(ctx, slug, pos[0], api.LogSpecRequest{
		SpecHash: cur.SpecHash,
		Message:  pos[1],
	})
	if err != nil {
		return err
	}

	return c.Print(updated, func() string {
		return clikit.Linef("logged %s (%s): %s\n", updated.ID, updated.Project, pos[1])
	})
}

func (c *cli) specLevel(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec level", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	note := fs.String("note", "", "single-line reason (required)")
	origin := fs.String("origin", "", "who writes: flow")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 2 || *note == "" {
		return clikit.Usage("spec level takes <ID> <light|medium|high> --note \"<who>: <why>\"")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug, err := c.resolveSpecProject(ctx, *project, pos[0])
	if err != nil {
		return err
	}

	cur, err := c.Client.SpecDetail(ctx, slug, pos[0])
	if err != nil {
		return err
	}

	updated, err := c.Client.SetSpecLevel(ctx, slug, pos[0], api.SetSpecLevelRequest{
		SpecHash: cur.SpecHash, Level: pos[1], Note: *note, Origin: *origin,
	})
	if err != nil {
		return err
	}

	return c.Print(updated, func() string {
		return clikit.Linef("level %s (%s): %s\n", updated.ID, updated.Project, pos[1])
	})
}

// specNew registers a spec file /spec-new wrote: the path is taken from the
// working directory and sent relative to the project's root.
func (c *cli) specNew(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	origin := fs.String("origin", "", "who writes: flow")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("spec new takes one argument: <path to the spec file>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	proj, err := c.ProjectFor(ctx, *project)
	if err != nil {
		return err
	}

	abs := pos[0]
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(c.Cwd, abs)
	}

	rel, err := filepath.Rel(proj.Path, filepath.Clean(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("spec new: %s is outside project %s", pos[0], proj.Slug)
	}

	d, err := c.Client.RegisterSpec(ctx, proj.Slug, api.RegisterSpecRequest{Path: filepath.ToSlash(rel), Origin: *origin})
	if err != nil {
		return err
	}

	return c.Print(d, func() string {
		return clikit.Linef("registered %s (%s) in %s\n", d.ID, d.Project, d.Column)
	})
}

func (c *cli) resolveSpecProject(ctx context.Context, explicit, specID string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}

	if slug := c.ProjectFromCwd(ctx); slug != "" {
		return slug, nil
	}

	specs, err := c.Client.Specs(ctx, map[string]string{"include_archived": "true"})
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
