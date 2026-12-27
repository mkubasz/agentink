package spec

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) plan(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("plan needs a subcommand: ls or next")
	}

	switch args[0] {
	case "ls", clikit.SubList:
		return c.planList(args[1:])
	case "next":
		return c.planNext(args[1:])
	default:
		return clikit.Usage(fmt.Sprintf("unknown plan subcommand %q", args[0]))
	}
}

func (c *cli) planList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli plan ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("plan ls takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	plans, err := c.Client.Plans(ctx, *project)
	if err != nil {
		return err
	}

	if plans == nil {
		plans = []api.PlanView{}
	}

	return c.Print(plans, func() string {
		if len(plans) == 0 {
			return "no plans\n"
		}

		var b strings.Builder
		for _, pl := range plans {
			clikit.WriteLinef(&b, "%-20s [%d/%d]  %-14s %s\n", pl.ID, pl.DoneCount, pl.TotalCount, pl.Project, pl.Title)
		}

		return b.String()
	})
}

func (c *cli) planNext(args []string) error {
	fs := flag.NewFlagSet("agentink-cli plan next", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("plan next takes one argument: <plan-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	proj := *project
	if proj == "" {
		proj = c.ProjectFromCwd(ctx)
	}

	plans, err := c.Client.Plans(ctx, proj)
	if err != nil {
		return err
	}

	pl, err := selectPlan(plans, pos[0])
	if err != nil {
		return err
	}

	next := firstUnclosedItem(pl.Items)

	return c.Print(next, func() string {
		if next == nil {
			return clikit.Linef("plan %s (%s): all %d items done\n", pl.ID, pl.Project, pl.TotalCount)
		}

		if next.SpecID != "" {
			return clikit.Linef("next #%d %s (%s · %s) — %s\n", next.Ord, next.SpecID, clikit.EmptyDash(next.Column), next.Status, next.Title)
		}

		return clikit.Linef("next #%d (unopened) — %s\n", next.Ord, next.Title)
	})
}

func selectPlan(plans []api.PlanView, planID string) (api.PlanView, error) {
	var matched []api.PlanView

	for _, pl := range plans {
		if pl.ID == planID {
			matched = append(matched, pl)
		}
	}

	if len(matched) == 0 {
		return api.PlanView{}, fmt.Errorf("plan %q not found", planID)
	}

	if len(matched) > 1 {
		slugs := make([]string, 0, len(matched))
		for _, pl := range matched {
			slugs = append(slugs, pl.Project)
		}

		sort.Strings(slugs)

		return api.PlanView{}, fmt.Errorf("plan %q matches multiple projects (%s): pass --project <slug>", planID, strings.Join(slugs, ", "))
	}

	return matched[0], nil
}

func firstUnclosedItem(items []api.PlanItem) *api.PlanItem {
	for i := range items {
		if !items[i].Terminal && items[i].Status != "done" {
			return &items[i]
		}
	}

	return nil
}
