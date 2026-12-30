package mission

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

func (c *cli) mission(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("mission needs a subcommand: ls, show, resume, reopen, preview, launch, focus, send, finish, requeue or stop")
	}

	switch args[0] {
	case "ls", clikit.SubList:
		return c.missionList(args[1:])
	case "preview":
		return c.missionPreview(args[1:])
	case clikit.SubLaunch:
		return c.missionLaunch(args[1:])
	case clikit.SubShow:
		return c.missionShow(args[1:])
	case "resume":
		return c.missionResume(args[1:])
	case "reopen":
		return c.missionReopen(args[1:])
	case "focus":
		return c.missionFocus(args[1:])
	case "send":
		return c.missionSend(args[1:])
	case "finish":
		return c.missionFinish(args[1:])
	case "requeue":
		return c.missionRequeue(args[1:])
	case "stop":
		return c.missionStop(args[1:])
	default:
		return clikit.Usage(fmt.Sprintf("unknown mission subcommand %q", args[0]))
	}
}

func (c *cli) missionList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	status := fs.String("status", "", "status filter (active|queued|launching|running|finished|failed|stopped)")
	limit := fs.Int("limit", 0, "max rows (default 50, max 200)")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("mission ls takes no positional arguments")
	}

	q := map[string]string{
		clikit.KeyProject: *project,
		clikit.KeyStatus:  *status,
	}
	if *limit > 0 {
		q["limit"] = strconv.Itoa(*limit)
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	rows, err := c.Client.Missions(ctx, q)
	if err != nil {
		return err
	}

	if rows == nil {
		rows = []api.MissionView{}
	}

	return c.Print(rows, func() string {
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

			if m.WaitsFor != nil {
				extras = append(extras, "waits="+waitWords(*m.WaitsFor))
			}

			if m.EndUnconfirmed {
				extras = append(extras, "end=unconfirmed")
			}

			suffix := ""
			if len(extras) > 0 {
				suffix = "  [" + strings.Join(extras, " ") + "]"
			}

			clikit.WriteLinef(&b, "%s  %-10s %-12s %-6s %-8s %s%s\n",
				m.MissionID, m.Status, m.Project, m.Profile, clikit.EmptyDash(m.SpecID), m.RuntimeKind, suffix)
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

	var tags clikit.StringSliceFlag

	fs.Var(&tags, "tag", "mission tag (repeatable)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) > 1 {
		return clikit.Usage("mission preview takes at most one positional prompt")
	}

	prompt := *promptFlag
	if prompt == "" && len(pos) == 1 {
		prompt = pos[0]
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug := *project
	if slug == "" {
		slug = c.ProjectFromCwd(ctx)
	}

	if slug == "" {
		return clikit.Usage("mission preview requires --project <slug> (or run inside a registered project)")
	}

	resp, err := c.Client.PreviewMission(ctx, slug, api.MissionPreviewRequest{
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

	return c.Print(resp, func() string {
		var b strings.Builder

		// All its lines: it is there to be read and run as it is.
		fmt.Fprintf(&b, "command: %s\n", resp.CommandPreview)

		if len(resp.Items) > 0 {
			clikit.WriteLinef(&b, "items (%d):\n", len(resp.Items))

			for _, it := range resp.Items {
				clikit.WriteLinef(&b, "  - [%s] %s\n", it.Kind, it.Path)
			}
		}

		for _, w := range resp.Warnings {
			clikit.WriteLinef(&b, "warning: %s\n", w)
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
	shareFolder := fs.Bool("share-folder", false, "start also when another mission works in the folder")
	worktree := fs.Bool("worktree", false, "work in a directory of its own: a git worktree from the project's last commit")
	skipPermissions := fs.Bool("skip-permissions", false, "auto-approve agent tool permissions (--dangerously-skip-permissions)")
	notBeforeFlag := fs.String("not-before", "", "optional RFC 3339 start time (e.g. 2026-12-31T02:00:00Z)")
	preClarify := fs.Bool("pre-clarify", false, "run read-only pre-clarification before execution dispatch")
	autoExit := fs.Bool("auto-exit", false, "run in non-interactive print/exit-0 mode when allowed")

	var (
		tags      clikit.StringSliceFlag
		dependsOn clikit.StringSliceFlag
	)

	fs.Var(&tags, "tag", "mission tag (repeatable)")
	fs.Var(&dependsOn, "depends-on", "upstream mission id that must finish cleanly first (repeatable)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) > 1 {
		return clikit.Usage("mission launch takes a prompt via --prompt or one positional argument")
	}

	notBefore, err := parseNotBeforeFlag(*notBeforeFlag)
	if err != nil {
		return err
	}

	prompt := *promptFlag
	if prompt == "" && len(pos) == 1 {
		prompt = pos[0]
	}

	if strings.TrimSpace(prompt) == "" {
		return clikit.Usage("mission launch requires a non-empty prompt")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug := *project
	if slug == "" {
		slug = c.ProjectFromCwd(ctx)
	}

	if slug == "" {
		return clikit.Usage("mission launch requires --project <slug> (or run inside a registered project)")
	}

	m, err := c.Client.LaunchMission(ctx, slug, api.LaunchMissionRequest{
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
		ShareFolder:     *shareFolder,
		Worktree:        *worktree,
		DependsOn:       []string(dependsOn),
		NotBefore:       notBefore,
		PreClarify:      *preClarify,
		AutoExit:        *autoExit,
	})
	if err != nil {
		return err
	}

	return c.Print(m, func() string {
		where := ""
		if m.Host != "" {
			where = " · on " + m.Host
		}

		if m.WaitsFor != nil {
			where += " · waits=" + waitWords(*m.WaitsFor)
		}

		if m.Worktree != nil {
			where += " · worktree=" + m.Worktree.Branch
		}

		return clikit.Linef("launched %s (%s · %s · %s%s)\n", m.MissionID, m.Project, m.Profile, m.Status, where)
	})
}

// waitWords is why a mission waits: the reason, and the mission that it waits for.
func waitWords(w api.MissionWait) string {
	if w.MissionID == "" {
		return w.Reason
	}

	return w.Reason + ":" + w.MissionID
}

func (c *cli) missionFocus(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("mission focus takes one argument: <mission-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.FocusMission(ctx, args[0])
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		if res.Hint != "" {
			return clikit.Linef("focused %s (%s)\n", args[0], res.Hint)
		}

		return clikit.Linef("focused %s\n", args[0])
	})
}

func (c *cli) missionSend(args []string) error {
	if len(args) < 2 {
		return clikit.Usage("mission send takes <mission-id> and <message>")
	}

	missionID := args[0]
	text := strings.Join(args[1:], " ")

	if strings.TrimSpace(text) == "" {
		return clikit.Usage("mission send requires a non-empty message")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.SendMissionInput(ctx, missionID, text)
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		return clikit.Linef("sent input to %s\n", res.MissionID)
	})
}

func (c *cli) missionStop(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("mission stop takes one argument: <mission-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	m, err := c.Client.StopMission(ctx, args[0])
	if err != nil {
		return err
	}

	return c.Print(m, func() string {
		unsure := ""
		if m.EndUnconfirmed {
			unsure = " · end=unconfirmed: its agent may still run"
		}

		return clikit.Linef("stopped %s (%s)%s\n", m.MissionID, m.Status, unsure)
	})
}

func (c *cli) missionFinish(args []string) error {
	if len(args) > 1 {
		return clikit.Usage("mission finish takes at most one argument: [mission-id]")
	}

	missionID := ""
	if len(args) == 1 {
		missionID = strings.TrimSpace(args[0])
	}

	if missionID == "" {
		missionID = strings.TrimSpace(os.Getenv("AGENTINK_MISSION_ID"))
	}

	if missionID == "" {
		return clikit.Usage("mission finish requires <mission-id> or AGENTINK_MISSION_ID")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	m, err := c.Client.FinishMission(ctx, missionID)
	if err != nil {
		return err
	}

	return c.Print(m, func() string {
		return clikit.Linef("finished %s (%s)\n", m.MissionID, m.Status)
	})
}

func (c *cli) missionRequeue(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission requeue", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	shareFolder := fs.Bool("share-folder", false, "start also when another mission works in the folder")
	worktree := fs.Bool("worktree", false, "give the waiting mission a worktree of its own")
	notBeforeFlag := fs.String("not-before", "", "new RFC 3339 start time")
	clearNotBefore := fs.Bool("clear-not-before", false, "clear scheduled start time")
	retryPrep := fs.Bool("retry-prep", false, "retry failed read-only pre-clarification")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("mission requeue takes <mission-id> and at least one option")
	}

	notBefore, err := parseNotBeforeFlag(*notBeforeFlag)
	if err != nil {
		return err
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	m, err := c.Client.RequeueMission(ctx, pos[0], api.RequeueMissionRequest{
		ShareFolder:    *shareFolder,
		Worktree:       *worktree,
		NotBefore:      notBefore,
		ClearNotBefore: *clearNotBefore,
		RetryPrep:      *retryPrep,
	})
	if err != nil {
		return err
	}

	return c.Print(m, func() string {
		return clikit.Linef("requeued %s (%s)\n", m.MissionID, m.Status)
	})
}

func parseNotBeforeFlag(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return nil, clikit.Usage(fmt.Sprintf("invalid --not-before %q: must be RFC 3339", trimmed))
	}

	utc := parsed.UTC()

	return &utc, nil
}

func (c *cli) missionReopen(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission reopen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	promptFlag := fs.String("prompt", "", "optional follow-up prompt")
	shareFolder := fs.Bool("share-folder", false, "reopen also when another mission works in the folder")
	skipPermissions := fs.Bool("skip-permissions", false, "auto-approve agent tool permissions (--dangerously-skip-permissions)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("mission reopen takes one argument: <mission-id> [--prompt P] [--share-folder] [--skip-permissions]")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	m, err := c.Client.ReopenMission(ctx, pos[0], api.ReopenMissionRequest{
		Prompt:          *promptFlag,
		SkipPermissions: *skipPermissions,
		ShareFolder:     *shareFolder,
	})
	if err != nil {
		return err
	}

	return c.Print(m, func() string {
		return clikit.Linef("reopened %s (%s · %s · %s)\n", m.MissionID, m.Project, m.Profile, m.Status)
	})
}

const activityPageLimit = 500

// missionShow prints a mission's (or a Scout expedition's) activity timeline,
// every page after --after.
func (c *cli) missionShow(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	after := fs.Int64("after", 0, "only records after this seq")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("mission show takes one mission id")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	page, err := c.Client.Activity(ctx, pos[0], *after, activityPageLimit)
	if err != nil {
		return err
	}

	all := page

	for len(page.Records) == activityPageLimit {
		page, err = c.Client.Activity(ctx, pos[0], page.NextAfter, activityPageLimit)
		if err != nil {
			return err
		}

		all.Records = append(all.Records, page.Records...)
		all.NextAfter, all.State, all.Since = page.NextAfter, page.State, page.Since
	}

	if all.Records == nil {
		all.Records = []api.MissionActivity{}
	}

	return c.Print(all, func() string { return formatActivity(all) })
}

func formatActivity(page api.MissionActivityPage) string {
	var b strings.Builder

	if page.State != "" {
		clikit.WriteLinef(&b, "state: %s\n", page.State)
	}

	if len(page.Records) == 0 {
		b.WriteString("no activity\n")

		return b.String()
	}

	for _, r := range page.Records {
		clikit.WriteLinef(&b, "%4d  %s  %-18s %-10s %s\n", r.Seq, r.At.Local().Format("15:04:05"), r.Kind, r.Tool, activityLine(r))
	}

	return b.String()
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

	line, _, _ := strings.Cut(plaintext.Clean(t.Text), "\n")
	if runes := []rune(line); len(runes) > 100 {
		line = string(runes[:100]) + "…"
	}

	return line
}

func (c *cli) missionResume(args []string) error {
	fs := flag.NewFlagSet("agentink-cli mission resume", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("mission resume takes one argument: <mission-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.MissionResume(ctx, pos[0])
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "Mission %s · %s · %s (%s)\n", res.Mission.MissionID, res.Mission.Status, clikit.EmptyDash(res.Mission.Project), res.Mission.Profile)
		clikit.WriteLinef(&b, "Where it left off: %s\n", res.WhereLeftOff.ResumeHeadline)

		if res.WhereLeftOff.LastAgentReply != "" {
			clikit.WriteLinef(&b, "Last reply: %s\n", res.WhereLeftOff.LastAgentReply)
		}

		clikit.WriteLinef(&b, "\nPending questions (%d):\n", len(res.PendingQuestions))

		for _, q := range res.PendingQuestions {
			clikit.WriteLinef(&b, "  [ ] %s — %s (%s)\n", q.QuestionID, q.Title, q.Status)
		}

		clikit.WriteLinef(&b, "\nAnswered questions (%d):\n", len(res.AnsweredQuestions))

		for _, q := range res.AnsweredQuestions {
			ans := q.AnswerLabel
			if ans == "" {
				ans = q.AnswerWords
			}

			clikit.WriteLinef(&b, "  [x] %s — %s → %s\n", q.QuestionID, q.Title, ans)
		}

		return b.String()
	})
}
