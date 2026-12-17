package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

type askOptions struct {
	project   string
	specID    string
	missionID string
	roundID   string
	planID    string
	area      string
	tags      stringSliceFlag
}

// ask reads a question (a file or stdin), attaches optional context metadata
// and agent address from the environment, and submits it. When --wait is set,
// it streams GET /v1/events until confirmed or timeout (printing the created
// question_id and exiting 4 on timeout).
func (c *cli) ask(args []string) error {
	var opts askOptions

	fs := flag.NewFlagSet("ink ask", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.project, "project", "", "project slug (default: the one containing the working directory)")
	fs.StringVar(&opts.specID, "spec-id", "", "optional spec ID (e.g. INK-3) for inbox grouping")
	fs.StringVar(&opts.missionID, "mission-id", "", "optional mission ID linking this question to the session (default: AGENTINK_MISSION_ID)")
	fs.StringVar(&opts.roundID, "round-id", "", "optional Clarify round ID grouping questions answered together")
	fs.StringVar(&opts.planID, "plan-id", "", "optional base plan ID for inbox grouping")
	fs.StringVar(&opts.area, "area", "", "optional functional area for inbox grouping")
	fs.Var(&opts.tags, "tag", "optional tag (repeatable)")
	wait := fs.Duration("wait", 0, "wait up to this long for a confirmed answer")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return usageError{"ask takes one argument: a JSON file, or - for stdin"}
	}

	if *wait < 0 {
		return usageError{"--wait must be a positive duration"}
	}

	raw, err := c.readQuestion(positional[0])
	if err != nil {
		return err
	}

	raw, err = enrichQuestion(raw, opts, c.getenv)
	if err != nil {
		return err
	}

	ctx, cancel := c.ctx()
	defer cancel()

	res, err := c.client.Ask(ctx, api.AskRequest{Project: opts.project, Cwd: c.cwd, Question: raw})
	if err != nil {
		return err
	}

	if *wait == 0 {
		return c.print(res, func() string {
			return fmt.Sprintf("asked %s in %s (rev %d)\nWhen answered: ink answer %s --json\n",
				res.QuestionID, res.Project, res.Rev, res.QuestionID)
		})
	}

	waitCtx, waitCancel := context.WithTimeout(context.Background(), *wait)
	defer waitCancel()

	q, err := c.client.WaitQuestion(waitCtx, res.QuestionID)
	if err != nil {
		if errors.Is(err, client.ErrWaitTimeout) {
			_ = c.print(res, func() string {
				return fmt.Sprintf("asked %s in %s (timed out waiting; check later: ink answer %s --json)\n",
					res.QuestionID, res.Project, res.QuestionID)
			})

			return errPending
		}

		return err
	}

	return c.print(q, func() string { return formatQuestion(q) })
}

func enrichQuestion(raw json.RawMessage, opts askOptions, getenv func(string) string) (json.RawMessage, error) {
	raw, err := withAgent(raw, getenv)
	if err != nil {
		return nil, err
	}

	missionID := strings.TrimSpace(opts.missionID)
	if missionID == "" && getenv != nil {
		missionID = strings.TrimSpace(getenv("AGENTINK_MISSION_ID"))
	}

	if opts.specID == "" && missionID == "" && opts.roundID == "" && opts.planID == "" && opts.area == "" && len(opts.tags) == 0 {
		return raw, nil
	}

	var q map[string]json.RawMessage
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("ink ask: question must be a JSON object: %w", err)
	}

	if opts.specID != "" {
		b, _ := json.Marshal(opts.specID)
		q["spec_id"] = b
	}

	if missionID != "" {
		if _, exists := q["mission_id"]; !exists || opts.missionID != "" {
			b, _ := json.Marshal(missionID)
			q["mission_id"] = b
		}
	}

	if opts.roundID != "" {
		b, _ := json.Marshal(opts.roundID)
		q["round_id"] = b
	}

	if opts.planID != "" {
		b, _ := json.Marshal(opts.planID)
		q["plan_id"] = b
	}

	if opts.area != "" {
		b, _ := json.Marshal(opts.area)
		q["area"] = b
	}

	if len(opts.tags) > 0 {
		b, _ := json.Marshal([]string(opts.tags))
		q["tags"] = b
	}

	return json.Marshal(q)
}

func (c *cli) readQuestion(arg string) (json.RawMessage, error) {
	var (
		raw []byte
		err error
	)

	if arg == "-" {
		raw, err = io.ReadAll(io.LimitReader(c.stdin, 1<<20))
	} else {
		raw, err = os.ReadFile(filepath.Clean(arg)) //nolint:gosec // user-supplied question JSON file path
	}

	if err != nil {
		return nil, fmt.Errorf("ink ask: read question: %w", err)
	}

	if !json.Valid(raw) {
		return nil, fmt.Errorf("ink ask: %s is not JSON", arg)
	}

	return raw, nil
}

// withAgent adds `agent` from HERDR_* or REX_* when the question has none,
// so the hub knows where the answer goes (brief §6.1).
func withAgent(raw json.RawMessage, getenv func(string) string) (json.RawMessage, error) {
	var q map[string]json.RawMessage
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("ink ask: question must be a JSON object: %w", err)
	}

	if _, has := q["agent"]; has {
		return raw, nil
	}

	agent := agentFromEnv(getenv)
	if agent == nil {
		return raw, nil
	}

	b, err := json.Marshal(agent)
	if err != nil {
		return nil, fmt.Errorf("ink ask: agent: %w", err)
	}

	q["agent"] = b

	out, err := json.Marshal(q)
	if err != nil {
		return nil, fmt.Errorf("ink ask: question: %w", err)
	}

	return out, nil
}

func agentFromEnv(getenv func(string) string) map[string]any {
	if pane := getenv("HERDR_PANE_ID"); pane != "" {
		return map[string]any{
			"orchestrator": "herdr",
			"herdr":        compact(map[string]string{"pane_id": pane, "workspace_id": getenv("HERDR_WORKSPACE_ID"), "tab_id": getenv("HERDR_TAB_ID")}),
		}
	}

	if block, session := getenv("REX_BLOCK"), getenv("REX_SESSION"); block != "" || session != "" {
		return map[string]any{
			"orchestrator": "rex",
			"rex":          compact(map[string]string{"session": session, "block": block, "server": getenv("REX_SERVER")}),
		}
	}

	return nil
}

func compact(m map[string]string) map[string]string {
	for k, v := range m {
		if strings.TrimSpace(v) == "" {
			delete(m, k)
		}
	}

	return m
}

type stringSliceFlag []string

func (f *stringSliceFlag) String() string { return strings.Join(*f, ",") }

func (f *stringSliceFlag) Set(v string) error {
	if s := strings.TrimSpace(v); s != "" {
		*f = append(*f, s)
	}

	return nil
}
