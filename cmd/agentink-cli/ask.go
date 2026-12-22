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

	fs := flag.NewFlagSet("agentink-cli ask", flag.ContinueOnError)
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
			return fmt.Sprintf("asked %s in %s (rev %d)\nWhen answered: agentink-cli answer %s --json\n",
				res.QuestionID, res.Project, res.Rev, res.QuestionID)
		})
	}

	waitCtx, waitCancel := context.WithTimeout(context.Background(), *wait)
	defer waitCancel()

	q, err := c.client.WaitQuestion(waitCtx, res.QuestionID)
	if err != nil {
		if errors.Is(err, client.ErrWaitTimeout) {
			_ = c.print(res, func() string {
				return fmt.Sprintf("asked %s in %s (timed out waiting; check later: agentink-cli answer %s --json)\n",
					res.QuestionID, res.Project, res.QuestionID)
			})

			return errPending
		}

		return err
	}

	if err := c.print(q, func() string { return formatQuestion(q) }); err != nil {
		return err
	}

	return refusal(q)
}

// refusal is the error of a question that the hub refused: asked on a registered
// machine, it will never be answered.
func refusal(q api.Question) error {
	if q.Status != statusRefused {
		return nil
	}

	return fmt.Errorf("question %s was refused by the hub: %s", q.QuestionID, q.Refusal)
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

	if !opts.overridesQuestion(missionID) {
		return raw, nil
	}

	var q map[string]json.RawMessage
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("agentink-cli ask: question must be a JSON object: %w", err)
	}

	applyAskOverrides(q, opts, missionID)

	return json.Marshal(q)
}

// overridesQuestion reports whether any option, or the resolved mission id,
// sets a field on the question.
func (o askOptions) overridesQuestion(missionID string) bool {
	return o.specID != "" || missionID != "" || o.roundID != "" || o.planID != "" || o.area != "" || len(o.tags) > 0
}

// applyAskOverrides writes the options' fields into the question. A mission id
// from the environment never replaces one the question already carries.
func applyAskOverrides(q map[string]json.RawMessage, opts askOptions, missionID string) {
	if opts.specID != "" {
		setQuestionField(q, "spec_id", opts.specID)
	}

	if missionID != "" {
		if _, exists := q["mission_id"]; !exists || opts.missionID != "" {
			setQuestionField(q, "mission_id", missionID)
		}
	}

	if opts.roundID != "" {
		setQuestionField(q, "round_id", opts.roundID)
	}

	if opts.planID != "" {
		setQuestionField(q, "plan_id", opts.planID)
	}

	if opts.area != "" {
		setQuestionField(q, keyArea, opts.area)
	}

	if len(opts.tags) > 0 {
		setQuestionField(q, "tags", []string(opts.tags))
	}
}

func setQuestionField(q map[string]json.RawMessage, key string, value any) {
	b, _ := json.Marshal(value)
	q[key] = b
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
		return nil, fmt.Errorf("agentink-cli ask: read question: %w", err)
	}

	if !json.Valid(raw) {
		return nil, fmt.Errorf("agentink-cli ask: %s is not JSON", arg)
	}

	return raw, nil
}

// withAgent adds `agent` from HERDR_* or REX_* when the question has none,
// so the hub knows where the answer goes (brief §6.1).
func withAgent(raw json.RawMessage, getenv func(string) string) (json.RawMessage, error) {
	var q map[string]json.RawMessage
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("agentink-cli ask: question must be a JSON object: %w", err)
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
		return nil, fmt.Errorf("agentink-cli ask: agent: %w", err)
	}

	q["agent"] = b

	out, err := json.Marshal(q)
	if err != nil {
		return nil, fmt.Errorf("agentink-cli ask: question: %w", err)
	}

	return out, nil
}

func agentFromEnv(getenv func(string) string) map[string]any {
	if pane := getenv("HERDR_PANE_ID"); pane != "" {
		return map[string]any{
			keyOrchestrator: "herdr",
			"herdr":         compact(map[string]string{"pane_id": pane, "workspace_id": getenv("HERDR_WORKSPACE_ID"), "tab_id": getenv("HERDR_TAB_ID")}),
		}
	}

	if block, session := getenv("REX_BLOCK"), getenv("REX_SESSION"); block != "" || session != "" {
		return map[string]any{
			keyOrchestrator: "rex",
			"rex":           compact(map[string]string{"session": session, "block": block, "server": getenv("REX_SERVER")}),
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
