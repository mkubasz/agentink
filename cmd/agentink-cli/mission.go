package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) mission(args []string) error {
	if len(args) == 0 {
		return usageError{"mission needs a subcommand: ls, show, resume, reopen, preview, launch, focus, send or stop"}
	}

	switch args[0] {
	case "ls", subcmdList:
		return c.missionList(args[1:])
	case "preview":
		return c.missionPreview(args[1:])
	case subcmdLaunch:
		return c.missionLaunch(args[1:])
	case subcmdShow:
		return c.missionShow(args[1:])
	case "resume":
		return c.missionResume(args[1:])
	case "reopen":
		return c.missionReopen(args[1:])
	case "focus":
		return c.missionFocus(args[1:])
	case "send":
		return c.missionSend(args[1:])
	case "stop":
		return c.missionStop(args[1:])
	default:
		return usageError{fmt.Sprintf("unknown mission subcommand %q", args[0])}
	}
}

func (c *cli) missionList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission ls", flag.ContinueOnError)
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
			var extras []string
			if m.HasSubagents {
				extras = append(extras, fmt.Sprintf("subagents=%d", m.SubagentCount))
			}

			if m.HasShells {
				extras = append(extras, fmt.Sprintf("shells=%d", m.ShellCount))
			}

			suffix := ""
			if len(extras) > 0 {
				suffix = "  [" + strings.Join(extras, " ") + "]"
			}

			fmt.Fprintf(&b, "%s  %-10s %-12s %-6s %-8s %s%s\n",
				m.MissionID, m.Status, m.Project, m.Profile, emptyDash(m.SpecID), m.RuntimeKind, suffix)
		}

		return b.String()
	})
}

func (c *cli) missionPreview(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission preview", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	profile := fs.String("profile", "", "agent profile id")
	host := fs.String("host", "", "a registered machine to run on (agentink-cli host ls)")
	model := fs.String("model", "", "model override")
	effort := fs.String("effort", "", "effort override")
	specID := fs.String("spec-id", "", "optional spec id")
	workflow := fs.String("workflow", "", "workflow id")
	stage := fs.String("stage", "", "stage id")
	promptFlag := fs.String("prompt", "", "mission prompt")
	skipPermissions := fs.Bool("skip-permissions", false, "auto-approve agent tool permissions (--dangerously-skip-permissions)")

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
		Host:            *host,
		Profile:         *profile,
		Model:           *model,
		Effort:          *effort,
		SpecID:          *specID,
		Workflow:        *workflow,
		Stage:           *stage,
		Prompt:          prompt,
		Tags:            []string(tags),
		SkipPermissions: *skipPermissions,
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
	fs := flag.NewFlagSet("agentink-cli mission launch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	profile := fs.String("profile", "", "agent profile id")
	host := fs.String("host", "", "a registered machine to run on (agentink-cli host ls)")
	model := fs.String("model", "", "model override")
	effort := fs.String("effort", "", "effort override")
	specID := fs.String("spec-id", "", "optional spec id")
	workflow := fs.String("workflow", "", "workflow id")
	stage := fs.String("stage", "", "stage id")
	promptFlag := fs.String("prompt", "", "mission prompt")
	idempKey := fs.String("idempotency-key", "", "optional dedup key (<=128 B)")
	skipPermissions := fs.Bool("skip-permissions", false, "auto-approve agent tool permissions (--dangerously-skip-permissions)")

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
		Host:            *host,
		Profile:         *profile,
		Model:           *model,
		Effort:          *effort,
		SpecID:          *specID,
		Workflow:        *workflow,
		Stage:           *stage,
		Prompt:          prompt,
		Tags:            []string(tags),
		IdempotencyKey:  *idempKey,
		SkipPermissions: *skipPermissions,
	})
	if err != nil {
		return err
	}

	return c.print(m, func() string {
		where := ""
		if m.Host != "" {
			where = " · on " + m.Host
		}

		return fmt.Sprintf("launched %s (%s · %s · %s%s)\n", m.MissionID, m.Project, m.Profile, m.Status, where)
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

func (c *cli) missionSend(args []string) error {
	if len(args) < 2 {
		return usageError{"mission send takes <mission-id> and <message>"}
	}

	missionID := args[0]
	text := strings.Join(args[1:], " ")

	if strings.TrimSpace(text) == "" {
		return usageError{"mission send requires a non-empty message"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	res, err := c.client.SendMissionInput(ctx, missionID, text)
	if err != nil {
		return err
	}

	return c.print(res, func() string {
		return fmt.Sprintf("sent input to %s\n", res.MissionID)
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

func (c *cli) missionReopen(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission reopen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	promptFlag := fs.String("prompt", "", "optional follow-up prompt")
	skipPermissions := fs.Bool("skip-permissions", false, "auto-approve agent tool permissions (--dangerously-skip-permissions)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"mission reopen takes one argument: <mission-id> [--prompt P] [--skip-permissions]"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	m, err := c.client.ReopenMission(ctx, pos[0], api.ReopenMissionRequest{
		Prompt:          *promptFlag,
		SkipPermissions: *skipPermissions,
	})
	if err != nil {
		return err
	}

	return c.print(m, func() string {
		return fmt.Sprintf("reopened %s (%s · %s · %s)\n", m.MissionID, m.Project, m.Profile, m.Status)
	})
}

const activityPageLimit = 500

// missionShow prints a mission's (or a Scout expedition's) activity timeline,
// every page after --after.
func (c *cli) missionShow(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	after := fs.Int64("after", 0, "only records after this seq")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"mission show takes one mission id"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	page, err := c.client.Activity(ctx, pos[0], *after, activityPageLimit)
	if err != nil {
		return err
	}

	all := page

	for len(page.Records) == activityPageLimit {
		page, err = c.client.Activity(ctx, pos[0], page.NextAfter, activityPageLimit)
		if err != nil {
			return err
		}

		all.Records = append(all.Records, page.Records...)
		all.NextAfter, all.State, all.Since = page.NextAfter, page.State, page.Since
	}

	if all.Records == nil {
		all.Records = []api.MissionActivity{}
	}

	return c.print(all, func() string { return formatActivity(all) })
}

func formatActivity(page api.MissionActivityPage) string {
	var b strings.Builder

	if page.State != "" {
		fmt.Fprintf(&b, "state: %s\n", page.State)
	}

	if len(page.Records) == 0 {
		b.WriteString("no activity\n")

		return b.String()
	}

	for _, r := range page.Records {
		fmt.Fprintf(&b, "%4d  %s  %-18s %-10s %s\n", r.Seq, r.At.Local().Format("15:04:05"), inert(r.Kind), inert(r.Tool), inert(activityLine(r)))
	}

	return b.String()
}

// inert makes an agent's text safe for the owner's terminal: a tab is a
// space, and any other control character (ESC, BEL, C1) is U+FFFD, so no
// escape sequence reaches the terminal.
func inert(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return unicode.ReplacementChar
		default:
			return r
		}
	}, s)
}

// activityLine is the first line of the record's most telling text, cut to 100 runes.
func activityLine(r api.MissionActivity) string {
	var t *api.ClippedText

	for _, f := range []*api.ClippedText{r.Text, r.Output, r.Input} {
		if f != nil && f.Text != "" {
			t = f

			break
		}
	}

	if t == nil {
		return ""
	}

	line, _, _ := strings.Cut(t.Text, "\n")
	if runes := []rune(line); len(runes) > 100 {
		line = string(runes[:100]) + "…"
	}

	return line
}

func (c *cli) missionResume(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission resume", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"mission resume takes one argument: <mission-id>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	res, err := c.client.MissionResume(ctx, pos[0])
	if err != nil {
		return err
	}

	return c.print(res, func() string {
		var b strings.Builder

		fmt.Fprintf(&b, "Mission %s · %s · %s (%s)\n", res.Mission.MissionID, res.Mission.Status, emptyDash(res.Mission.Project), res.Mission.Profile)
		fmt.Fprintf(&b, "Where it left off: %s\n", inert(res.WhereLeftOff.ResumeHeadline))

		if res.WhereLeftOff.LastAgentReply != "" {
			fmt.Fprintf(&b, "Last reply: %s\n", inert(res.WhereLeftOff.LastAgentReply))
		}

		fmt.Fprintf(&b, "\nPending questions (%d):\n", len(res.PendingQuestions))

		for _, q := range res.PendingQuestions {
			fmt.Fprintf(&b, "  [ ] %s — %s (%s)\n", q.QuestionID, inert(q.Title), q.Status)
		}

		fmt.Fprintf(&b, "\nAnswered questions (%d):\n", len(res.AnsweredQuestions))

		for _, q := range res.AnsweredQuestions {
			ans := q.AnswerLabel
			if ans == "" {
				ans = q.AnswerWords
			}

			fmt.Fprintf(&b, "  [x] %s — %s → %s\n", q.QuestionID, inert(q.Title), inert(ans))
		}

		return b.String()
	})
}
