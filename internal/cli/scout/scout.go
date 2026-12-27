package scout

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/questions"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

func (c *cli) scout(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("scout needs a subcommand: ls, show, new, launch, step, note, ask, report, stop, sandbox or equipment")
	}

	switch args[0] {
	case "ls", clikit.SubList:
		return c.scoutList(args[1:])
	case clikit.SubShow:
		return c.scoutShow(args[1:])
	case "new":
		return c.scoutNew(args[1:])
	case clikit.SubLaunch:
		return c.scoutLaunch(args[1:])
	case "step":
		return c.scoutStep(args[1:])
	case "note":
		return c.scoutNote(args[1:])
	case "ask":
		return c.scoutAsk(args[1:])
	case "report":
		return c.scoutReport(args[1:])
	case "stop":
		return c.scoutStop(args[1:])
	case "sandbox":
		return c.scoutSandbox(args[1:])
	case "equipment":
		return c.scoutEquipment(args[1:])
	default:
		return clikit.Usage(fmt.Sprintf("unknown scout subcommand %q", args[0]))
	}
}

func (c *cli) scoutList(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "filter by project slug")
	status := fs.String("status", "", "filter by status")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("scout ls takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	rows, err := c.Client.ScoutExpeditions(ctx, *project, *status)
	if err != nil {
		return err
	}

	if rows == nil {
		rows = []api.ScoutExpedition{}
	}

	return c.Print(rows, func() string {
		if len(rows) == 0 {
			return "no scout expeditions\n"
		}

		var b strings.Builder

		for _, exp := range rows {
			done := 0

			for _, wp := range exp.Waypoints {
				if wp.Status == "done" {
					done++
				}
			}

			clikit.WriteLinef(&b, "%s  %-8s %d/%d  %-6s %s\n", exp.ID, exp.Status, done, len(exp.Waypoints), exp.RuntimeMode, exp.Topic)
		}

		return b.String()
	})
}

func (c *cli) scoutShow(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("scout show requires <expedition-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.ScoutExpedition(ctx, args[0])
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "%s · %s (%s)\n", exp.ID, exp.Topic, exp.Status)

		if exp.ScholarNote != "" {
			clikit.WriteLinef(&b, "Scholar: %s\n", exp.ScholarNote)
		}

		for _, wp := range exp.Waypoints {
			clikit.WriteLinef(&b, "  - %-6s [%-7s] %s\n", wp.ID, wp.Status, wp.Title)
		}

		return b.String()
	})
}

func (c *cli) scoutNew(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "optional project slug")
	objective := fs.String("objective", "", "optional research objective")
	profile := fs.String("profile", "agy", "agent CLI profile")
	runtimeMode := fs.String("runtime", "rex", "runtime mode (rex|api)")
	autoStart := fs.Bool("auto-start", false, "launch Scout immediately")
	sandboxEnabled := fs.Bool("sandbox", false, "provision OpenShell + Python 3.14 + Marimo research lab")
	marimoPort := fs.Int("marimo-port", 2718, "Marimo port for sandbox forwarding")

	var equip clikit.StringSliceFlag
	fs.Var(&equip, "equip", "equipment id (repeatable)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("scout new requires a single research topic")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	var sandboxCfg *api.ScoutSandboxConfig
	if *sandboxEnabled {
		sandboxCfg = &api.ScoutSandboxConfig{
			Enabled:    true,
			MarimoPort: *marimoPort,
		}
	}

	exp, err := c.Client.CreateScoutExpedition(ctx, api.CreateScoutExpeditionRequest{
		Topic:        pos[0],
		Objective:    *objective,
		Project:      *project,
		Profile:      *profile,
		RuntimeMode:  *runtimeMode,
		AutoStart:    *autoStart,
		Sandbox:      sandboxCfg,
		EquipmentIDs: equip,
	})
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("%s  %s  (%d waypoints)  %s\n", exp.ID, exp.Status, len(exp.Waypoints), exp.Topic)
	})
}

func (c *cli) scoutLaunch(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("scout launch requires <expedition-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.LaunchScoutExpedition(ctx, args[0])
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("launched %s (%s)\n", exp.ID, exp.Status)
	})
}

func (c *cli) scoutStep(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout step", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	status := fs.String("status", "active", "waypoint status (pending|active|done|blocked)")
	note := fs.String("note", "", "finding or progress note (Markdown supported)")
	noteFile := fs.String("note-file", "", "read Markdown finding note from file (or - for stdin)")
	sources := fs.Int("sources", -1, "number of sources reviewed")
	actor := fs.String("actor", clikit.KeyScout, "actor (scout|scholar|owner)")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return clikit.Usage("scout step requires <expedition-id> <waypoint-id>")
	}

	noteText := *note

	if *noteFile != "" {
		var raw []byte
		if *noteFile == "-" {
			raw, err = io.ReadAll(c.Stdin)
		} else {
			raw, err = os.ReadFile(*noteFile)
		}

		if err != nil {
			return fmt.Errorf("read step note: %w", err)
		}

		noteText = string(raw)
	}

	req := api.UpdateScoutWaypointRequest{
		Status: *status,
		Note:   noteText,
		Actor:  *actor,
	}

	if *sources >= 0 {
		v := *sources
		req.SourcesCount = &v
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.UpdateScoutWaypoint(ctx, pos[0], pos[1], req)
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("%s %s -> %s\n", exp.ID, pos[1], *status)
	})
}

func (c *cli) scoutNote(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout note", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	actor := fs.String("actor", clikit.KeyScout, "actor (scout|scholar|owner)")
	wpID := fs.String("waypoint", "", "optional waypoint id")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 2 {
		return clikit.Usage("scout note requires <expedition-id> <message>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.AppendScoutNote(ctx, pos[0], api.AppendScoutNoteRequest{
		Actor:      *actor,
		Message:    pos[1],
		WaypointID: *wpID,
	})
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("noted %s\n", exp.ID)
	})
}

type scoutAskOption struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
}

func (c *cli) scoutAsk(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout ask", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	title := fs.String("title", "", "decision or question title")
	body := fs.String("body", "", "optional markdown context")
	recommend := fs.String("recommend", "", "recommended option key (A-D)")
	critical := fs.Bool("critical", false, "mark as critical decision requiring stamp")
	wait := fs.Duration("wait", 0, "wait up to this long for owner answer")

	var optFlags clikit.StringSliceFlag
	fs.Var(&optFlags, "option", `option as "A:Label" or "Label" (2-4 for decision)`)

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 || strings.TrimSpace(*title) == "" {
		return clikit.Usage(`scout ask requires <expedition-id> --title "..." [--option "A:..."]`)
	}

	if *wait < 0 {
		return clikit.Usage("--wait must be a positive duration")
	}

	expID := pos[0]

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.ScoutExpedition(ctx, expID)
	if err != nil {
		return err
	}

	raw, err := buildScoutQuestionJSON(exp, *title, *body, optFlags, *recommend, *critical, c.Getenv)
	if err != nil {
		return err
	}

	proj := exp.Project
	if proj == "" {
		proj = "scout-global"
	}

	res, err := c.Client.Ask(ctx, api.AskRequest{Project: proj, Cwd: c.Cwd, Question: raw})
	if err != nil {
		return err
	}

	_, _ = c.Client.AppendScoutNote(ctx, exp.ID, api.AppendScoutNoteRequest{
		Actor:   clikit.KeyScout,
		Message: "Pytanie decyzyjne w panelu: " + strings.TrimSpace(*title),
	})

	if *wait == 0 {
		return c.Print(res, func() string {
			return clikit.Linef("asked %s for scout %s (%s)\nWhen answered: agentink-cli answer %s --json\n",
				res.QuestionID, exp.ID, res.Project, res.QuestionID)
		})
	}

	waitCtx, waitCancel := context.WithTimeout(context.Background(), *wait)
	defer waitCancel()

	q, err := c.Client.WaitQuestion(waitCtx, res.QuestionID)
	if err != nil {
		if errors.Is(err, client.ErrWaitTimeout) {
			_ = c.Print(res, func() string {
				return clikit.Linef("asked %s for scout %s (timed out waiting; check: agentink-cli answer %s --json)\n",
					res.QuestionID, exp.ID, res.QuestionID)
			})

			return clikit.ErrPending
		}

		return err
	}

	return c.Print(q, func() string { return questions.FormatQuestion(q) })
}

func buildScoutQuestionJSON(
	exp api.ScoutExpedition,
	title, body string,
	rawOpts []string,
	recommend string,
	critical bool,
	getenv func(string) string,
) (json.RawMessage, error) {
	opts, err := parseScoutOptions(rawOpts, recommend)
	if err != nil {
		return nil, err
	}

	kind := "escalation"
	if len(opts) >= 2 {
		kind = "decision"
	}

	doc := map[string]any{
		"kind":         kind,
		"title":        strings.TrimSpace(title),
		"critical":     critical,
		"round_id":     "scout-" + exp.ID,
		clikit.KeyArea: clikit.KeyScout,
		"tags":         []string{clikit.KeyScout, "scout/" + exp.ID},
	}

	if b := strings.TrimSpace(body); b != "" {
		doc["body"] = b
	} else {
		doc["body"] = fmt.Sprintf("Wyprawa Scout: **%s** (`%s`).", exp.Topic, exp.ID)
	}

	if len(opts) >= 2 {
		doc["options"] = opts
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal scout question: %w", err)
	}

	return questions.WithAgent(raw, getenv)
}

func parseScoutOptions(rawOpts []string, recommend string) ([]scoutAskOption, error) {
	if len(rawOpts) == 0 {
		return nil, nil
	}

	if len(rawOpts) < 2 || len(rawOpts) > 4 {
		return nil, clikit.Usage("scout ask --option requires between 2 and 4 options (A-D)")
	}

	rec := strings.ToUpper(strings.TrimSpace(recommend))
	keys := []string{"A", "B", "C", "D"}
	out := make([]scoutAskOption, 0, len(rawOpts))

	for i, item := range rawOpts {
		key := keys[i]
		label := strings.TrimSpace(item)

		if k, rest, ok := strings.Cut(label, ":"); ok && len(strings.TrimSpace(k)) == 1 {
			up := strings.ToUpper(strings.TrimSpace(k))
			if up >= "A" && up <= "D" {
				key = up
				label = strings.TrimSpace(rest)
			}
		}

		if label == "" {
			return nil, clikit.Usage("scout ask --option label must not be empty")
		}

		out = append(out, scoutAskOption{
			Key:         key,
			Label:       label,
			Recommended: rec != "" && key == rec,
		})
	}

	return out, nil
}

func (c *cli) scoutReport(args []string) error {
	fs := flag.NewFlagSet("agentink-cli scout report", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	filePath := fs.String("file", "", "path to Markdown report file (or - for stdin)")
	complete := fs.Bool("complete", true, "mark expedition complete")
	summary := fs.String("summary", "", "short summary line")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("scout report requires <expedition-id> --file <path|->")
	}

	var raw []byte

	switch *filePath {
	case "", "-":
		raw, err = io.ReadAll(c.Stdin)
	default:
		raw, err = os.ReadFile(*filePath)
	}

	if err != nil {
		return fmt.Errorf("read report: %w", err)
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.SaveScoutReport(ctx, pos[0], api.SaveScoutReportRequest{
		Markdown: string(raw),
		Complete: *complete,
		Summary:  *summary,
	})
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("saved report for %s (%s)\n", exp.ID, exp.Status)
	})
}

func (c *cli) scoutStop(args []string) error {
	if len(args) != 1 {
		return clikit.Usage("scout stop requires <expedition-id>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	exp, err := c.Client.StopScoutExpedition(ctx, args[0])
	if err != nil {
		return err
	}

	return c.Print(exp, func() string {
		return clikit.Linef("stopped %s (%s)\n", exp.ID, exp.Status)
	})
}

func (c *cli) scoutSandbox(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("scout sandbox requires subcommand: init or show")
	}

	switch args[0] {
	case clikit.SubShow:
		if len(args) != 2 {
			return clikit.Usage("scout sandbox show requires <expedition-id>")
		}

		ctx, cancel := c.Ctx()
		defer cancel()

		st, err := c.Client.ScoutSandbox(ctx, args[1])
		if err != nil {
			return err
		}

		return c.printSandboxStatus(st)
	case "init":
		fs := flag.NewFlagSet("agentink-cli scout sandbox init", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		port := fs.Int("port", 2718, "Marimo port to forward from OpenShell")
		arxiv := fs.Bool("arxiv", false, "allow read-only export.arxiv.org egress in openshell-policy.yaml")

		pos, err := clikit.ParseInterspersed(fs, args[1:])
		if err != nil || len(pos) != 1 {
			return clikit.Usage("scout sandbox init requires <expedition-id>")
		}

		ctx, cancel := c.Ctx()
		defer cancel()

		st, err := c.Client.InitScoutSandbox(ctx, pos[0], api.InitScoutSandboxRequest{
			MarimoPort: *port,
			AllowArXiv: arxiv,
		})
		if err != nil {
			return err
		}

		return c.printSandboxStatus(st)
	default:
		return clikit.Usage(fmt.Sprintf("unknown scout sandbox subcommand %q (use init or show)", args[0]))
	}
}

func (c *cli) printSandboxStatus(st api.ScoutSandboxStatus) error {
	return c.Print(st, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "Sandbox %s (%s · %s)\n", st.Config.SandboxName, st.Config.Provider, st.Config.Status)
		clikit.WriteLinef(&b, "Image:       %s\n", st.Config.ImageTag)
		clikit.WriteLinef(&b, "Workspace:   %s\n", st.Config.WorkspaceDir)
		clikit.WriteLinef(&b, "Marimo URL:  %s\n", st.Config.MarimoURL)
		clikit.WriteLinef(&b, "Policy lint: %s\n", st.Commands.PolicyLintCmd)
		clikit.WriteLinef(&b, "Build image: %s\n", st.Commands.BuildImageCmd)
		clikit.WriteLinef(&b, "OpenShell:   %s\n", st.Commands.CreateCmd)
		clikit.WriteLinef(&b, "Forward:     %s\n", st.Commands.ForwardCmd)
		clikit.WriteLinef(&b, "Connect:     %s\n", st.Commands.ConnectCmd)

		return b.String()
	})
}

func (c *cli) scoutEquipment(args []string) error {
	if len(args) > 0 && args[0] != "ls" && args[0] != clikit.SubList {
		return clikit.Usage("scout equipment supports ls")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	items, err := c.Client.ScoutEquipment(ctx)
	if err != nil {
		return err
	}

	return c.Print(items, func() string {
		var b strings.Builder

		for _, it := range items {
			state := "off"
			if it.Enabled {
				state = "on "
			}

			tok := "-"
			if it.HasToken {
				tok = it.TokenHint
			} else if it.RequiresToken {
				tok = "missing"
			}

			clikit.WriteLinef(&b, "%-16s [%s] %-10s %-18s %s\n", it.ID, state, tok, it.EnvVar, it.Name)
		}

		return b.String()
	})
}
