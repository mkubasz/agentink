package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) mission(args []string) error {
	if len(args) == 0 {
		return usageError{"mission needs a subcommand: ls, preview, launch, focus or stop"}
	}

	switch args[0] {
	case "ls", subcmdList:
		return c.missionList(args[1:])
	case "preview":
		return c.missionPreview(args[1:])
	case "launch":
		return c.missionLaunch(args[1:])
	case "focus":
		return c.missionFocus(args[1:])
	case "stop":
		return c.missionStop(args[1:])
	default:
		return usageError{fmt.Sprintf("unknown mission subcommand %q", args[0])}
	}
}

func (c *cli) missionList(args []string) error {
	fs := flag.NewFlagSet("ink mission ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	status := fs.String("status", "", "status filter (active|queued|launching|running|finished|failed|stopped)")
	limit := fs.Int("limit", 0, "max rows (default 50, max 200)")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"mission ls takes no positional arguments"}
	}

	q := map[string]string{
		keyProject: *project,
		keyStatus:  *status,
	}
	if *limit > 0 {
		q["limit"] = strconv.Itoa(*limit)
	}

	ctx, cancel := c.ctx()
	defer cancel()

	rows, err := c.client.Missions(ctx, q)
	if err != nil {
		return err
	}

	if rows == nil {
		rows = []api.MissionView{}
	}

	return c.print(rows, func() string {
		if len(rows) == 0 {
			return "no missions\n"
		}

		var b strings.Builder
		for _, m := range rows {
			fmt.Fprintf(&b, "%s  %-10s %-12s %-6s %-8s %s\n",
				m.MissionID, m.Status, m.Project, m.Profile, emptyDash(m.SpecID), m.RuntimeKind)
		}

		return b.String()
	})
}

func (c *cli) missionPreview(args []string) error {
	fs := flag.NewFlagSet("ink mission preview", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	profile := fs.String("profile", "", "agent profile id")
	model := fs.String("model", "", "model override")
	effort := fs.String("effort", "", "effort override")
	specID := fs.String("spec-id", "", "optional spec id")
	workflow := fs.String("workflow", "", "workflow id")
	stage := fs.String("stage", "", "stage id")
	promptFlag := fs.String("prompt", "", "mission prompt")

	var tags stringSliceFlag

	fs.Var(&tags, "tag", "mission tag (repeatable)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) > 1 {
		return usageError{"mission preview takes at most one positional prompt"}
	}

	prompt := *promptFlag
	if prompt == "" && len(pos) == 1 {
		prompt = pos[0]
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug := *project
	if slug == "" {
		slug = c.projectFromCwd(ctx)
	}

	if slug == "" {
		return usageError{"mission preview requires --project <slug> (or run inside a registered project)"}
	}

	resp, err := c.client.PreviewMission(ctx, slug, api.MissionPreviewRequest{
		Profile:  *profile,
		Model:    *model,
		Effort:   *effort,
		SpecID:   *specID,
		Workflow: *workflow,
		Stage:    *stage,
		Prompt:   prompt,
		Tags:     []string(tags),
	})
	if err != nil {
		return err
	}

	return c.print(resp, func() string {
		var b strings.Builder

		fmt.Fprintf(&b, "command: %s\n", resp.CommandPreview)

		if len(resp.Items) > 0 {
			fmt.Fprintf(&b, "items (%d):\n", len(resp.Items))

			for _, it := range resp.Items {
				fmt.Fprintf(&b, "  - [%s] %s\n", it.Kind, it.Path)
			}
		}

		for _, w := range resp.Warnings {
			fmt.Fprintf(&b, "warning: %s\n", w)
		}

		return b.String()
	})
}

func (c *cli) missionLaunch(args []string) error {
	fs := flag.NewFlagSet("ink mission launch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	profile := fs.String("profile", "", "agent profile id")
	model := fs.String("model", "", "model override")
	effort := fs.String("effort", "", "effort override")
	specID := fs.String("spec-id", "", "optional spec id")
	workflow := fs.String("workflow", "", "workflow id")
	stage := fs.String("stage", "", "stage id")
	promptFlag := fs.String("prompt", "", "mission prompt")
	idempKey := fs.String("idempotency-key", "", "optional dedup key (<=128 B)")

	var tags stringSliceFlag

	fs.Var(&tags, "tag", "mission tag (repeatable)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) > 1 {
		return usageError{"mission launch takes a prompt via --prompt or one positional argument"}
	}

	prompt := *promptFlag
	if prompt == "" && len(pos) == 1 {
		prompt = pos[0]
	}

	if strings.TrimSpace(prompt) == "" {
		return usageError{"mission launch requires a non-empty prompt"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug := *project
	if slug == "" {
		slug = c.projectFromCwd(ctx)
	}

	if slug == "" {
		return usageError{"mission launch requires --project <slug> (or run inside a registered project)"}
	}

	m, err := c.client.LaunchMission(ctx, slug, api.LaunchMissionRequest{
		Profile:        *profile,
		Model:          *model,
		Effort:         *effort,
		SpecID:         *specID,
		Workflow:       *workflow,
		Stage:          *stage,
		Prompt:         prompt,
		Tags:           []string(tags),
		IdempotencyKey: *idempKey,
	})
	if err != nil {
		return err
	}

	return c.print(m, func() string {
		return fmt.Sprintf("launched %s (%s · %s · %s)\n", m.MissionID, m.Project, m.Profile, m.Status)
	})
}

func (c *cli) missionFocus(args []string) error {
	if len(args) != 1 {
		return usageError{"mission focus takes one argument: <mission-id>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	res, err := c.client.FocusMission(ctx, args[0])
	if err != nil {
		return err
	}

	return c.print(res, func() string {
		if res.Hint != "" {
			return fmt.Sprintf("focused %s (%s)\n", args[0], res.Hint)
		}

		return fmt.Sprintf("focused %s\n", args[0])
	})
}

func (c *cli) missionStop(args []string) error {
	if len(args) != 1 {
		return usageError{"mission stop takes one argument: <mission-id>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	m, err := c.client.StopMission(ctx, args[0])
	if err != nil {
		return err
	}

	return c.print(m, func() string {
		return fmt.Sprintf("stopped %s (%s)\n", m.MissionID, m.Status)
	})
}
