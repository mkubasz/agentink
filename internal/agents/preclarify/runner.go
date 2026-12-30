// Package preclarify runs the two-stage read-only pre-clarification pass for
// queued missions (ADR 0077). It invokes allowlisted CLIs directly via os/exec
// with zero write/shell tools, isolated environment (AGENTINK_HOOK_DISABLE=1,
// no REX_*/HERDR_PANE_ID, no EnsureAgyHooks), strict JSON stdout parsing,
// pre-validation against contracts/question.schema.json, and Inbox posting.
package preclarify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	defaultPrepTimeout   = 5 * time.Minute
	defaultMaxOutput     = 256 << 10 // 256 KiB
	publishEventTimeout  = 5 * time.Second
	agyNoOutputSignature = "agy: no output produced"
)

// Publisher emits mission pre-clarification lifecycle events onto the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// AskRequest is one validated question document submitted to the Inbox bridge.
type AskRequest struct {
	Project  string
	Cwd      string
	Question json.RawMessage
}

// Questions posts validated questions to the hub's Inbox.
type Questions interface {
	Ask(ctx context.Context, req AskRequest) (string, error)
}

// ExecFunc runs one read-only CLI invocation and returns captured stdout/stderr.
type ExecFunc func(ctx context.Context, cwd string, argv, env []string) (stdout, stderr []byte, err error)

// Options configures the pre-clarification Runner.
type Options struct {
	Bus       Publisher
	Profiles  *profiles.Catalog
	Questions Questions
	Timeout   time.Duration
	MaxOutput int
	Now       func() time.Time
	Exec      ExecFunc
}

type inflightRun struct {
	roundID string
	cancel  context.CancelFunc
}

// Runner owns bounded read-only pre-clarification runs and drains them on Close.
type Runner struct {
	bus       Publisher
	profiles  *profiles.Catalog
	questions Questions
	timeout   time.Duration
	maxOutput int
	now       func() time.Time
	execFn    ExecFunc

	mu              sync.Mutex
	closed          bool
	inflight        map[string]inflightRun
	closeOnce       sync.Once
	wg              sync.WaitGroup
	afterFinishHook func(roundID string)
}

// New constructs a pre-clarification Runner.
func New(opts Options) *Runner {
	profs := opts.Profiles
	if profs == nil {
		profs = profiles.DefaultProfilesCatalog()
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	r := &Runner{
		bus:       opts.Bus,
		profiles:  profs,
		questions: opts.Questions,
		timeout:   cmp.Or(opts.Timeout, defaultPrepTimeout),
		maxOutput: cmp.Or(opts.MaxOutput, defaultMaxOutput),
		now:       now,
		inflight:  map[string]inflightRun{},
	}

	if opts.Exec != nil {
		r.execFn = opts.Exec
	} else {
		r.execFn = r.execSubprocess
	}

	return r
}

// Start launches an asynchronous read-only pre-clarification run for a queued
// mission, publishing MissionPrepStarted synchronously before spawning work.
func (r *Runner) Start(ctx context.Context, order mission.QueuedData) error {
	now := r.now().UTC()
	roundID := "prep-" + eventlog.NewID(now)

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()

		return errors.New("preclarify: runner closed")
	}

	if prev, ok := r.inflight[order.MissionID]; ok {
		prev.cancel()
	}

	runCtx, cancel := context.WithTimeout(context.Background(), r.timeout)
	r.inflight[order.MissionID] = inflightRun{roundID: roundID, cancel: cancel}
	r.wg.Add(1)
	r.mu.Unlock()

	pubCtx, pubCancel := context.WithTimeout(context.WithoutCancel(ctx), publishEventTimeout)
	defer pubCancel()

	if err := r.publish(pubCtx, mission.StreamProject(order.Project), order.MissionID, mission.EventMissionPrepStarted, mission.PrepStartedData{
		MissionID: order.MissionID,
		RoundID:   roundID,
	}); err != nil {
		r.finishInflight(order.MissionID, roundID, cancel)
		r.wg.Done()

		return err
	}

	go func() {
		defer r.wg.Done()
		defer r.finishInflight(order.MissionID, roundID, cancel)

		r.runOne(runCtx, order, roundID)
	}()

	return nil
}

// Cancel stops an in-flight pre-clarification run for missionID, if any.
func (r *Runner) Cancel(missionID string) {
	r.mu.Lock()
	run, ok := r.inflight[missionID]
	delete(r.inflight, missionID)
	r.mu.Unlock()

	if ok {
		run.cancel()
	}
}

// Close cancels all in-flight pre-clarification runs and waits for them to drain.
func (r *Runner) Close() {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true

		cancels := make([]context.CancelFunc, 0, len(r.inflight))
		for id, run := range r.inflight {
			cancels = append(cancels, run.cancel)

			delete(r.inflight, id)
		}
		r.mu.Unlock()

		for _, c := range cancels {
			c()
		}

		r.wg.Wait()
	})
}

func (r *Runner) finishInflight(missionID, roundID string, cancel context.CancelFunc) {
	cancel()
	r.mu.Lock()
	if cur, ok := r.inflight[missionID]; ok && cur.roundID == roundID {
		delete(r.inflight, missionID)
	}

	hook := r.afterFinishHook
	r.mu.Unlock()

	if hook != nil {
		hook(roundID)
	}
}

func (r *Runner) runOne(ctx context.Context, order mission.QueuedData, roundID string) {
	streamProj := mission.StreamProject(order.Project)

	fail := func(reason string) {
		if ctx.Err() == context.Canceled {
			return
		}

		pubCtx, cancel := context.WithTimeout(context.Background(), publishEventTimeout)
		defer cancel()

		_ = r.publish(pubCtx, streamProj, order.MissionID, mission.EventMissionPrepFailed, mission.PrepFailedData{
			MissionID: order.MissionID,
			RoundID:   roundID,
			Reason:    reason,
		})
	}

	prompt := buildPrepPrompt(order)

	_, argv, profEnv, err := r.profiles.BuildCommandWithOptions(order.Profile, order.Model, order.Effort, prompt, profiles.CommandOptions{
		PreClarify: true,
	})
	if err != nil {
		fail(fmt.Sprintf("build prep command: %v", err))

		return
	}

	env := buildIsolatedEnv(os.Environ(), profEnv)

	stdout, stderr, execErr := r.execFn(ctx, order.Home(), argv, env)
	if execErr != nil {
		if ctx.Err() == context.Canceled {
			return
		}

		detail := strings.TrimSpace(string(stderr))
		if detail != "" {
			fail(fmt.Sprintf("prep CLI failed: %v (%s)", execErr, clipString(detail, 240)))
		} else {
			fail(fmt.Sprintf("prep CLI failed: %v", execErr))
		}

		return
	}

	parsed, docs, err := ParseAndTranslate(stdout, order.MissionID, order.SpecID, roundID)
	if err != nil {
		fail(err.Error())

		return
	}

	if len(docs) > 0 && r.questions == nil {
		fail("preclarify: questions bridge not configured")

		return
	}

	postedIDs := make([]string, 0, len(docs))
	for _, rawDoc := range docs {
		qid, askErr := r.questions.Ask(ctx, AskRequest{
			Project:  streamProj,
			Cwd:      order.Home(),
			Question: rawDoc,
		})
		if askErr != nil {
			fail(fmt.Sprintf("post prep question failed: %v", askErr))

			return
		}

		postedIDs = append(postedIDs, qid)
	}

	pubCtx, cancel := context.WithTimeout(context.Background(), publishEventTimeout)
	defer cancel()

	_ = r.publish(pubCtx, streamProj, order.MissionID, mission.EventMissionPrepFinished, mission.PrepFinishedData{
		MissionID:   order.MissionID,
		RoundID:     roundID,
		Summary:     parsed.Summary,
		QuestionIDs: postedIDs,
	})
}

func (r *Runner) execSubprocess(ctx context.Context, cwd string, argv, env []string) ([]byte, []byte, error) {
	if len(argv) == 0 {
		return nil, nil, errors.New("empty prep argv")
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // allowlisted profile binary and validated read-only prep args
	cmd.Dir = cwd
	cmd.Env = env

	var stdout, stderr cappedBuffer

	stdout.limit = r.maxOutput
	stderr.limit = r.maxOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.Bytes(), stderr.Bytes(), err
}

func (r *Runner) publish(ctx context.Context, project, missionID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("preclarify: marshal %s: %w", eventType, err)
	}

	now := r.now().UTC()

	return r.bus.Publish(ctx, eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "mission/" + missionID,
		Rev:           1,
		CorrelationID: missionID,
		Data:          raw,
	})
}

// buildIsolatedEnv strips terminal/pane/mission env vars and forces
// AGENTINK_HOOK_DISABLE=1 so read-only pre-clarification never fires hooks or
// binds to a live Rex/Herdr pane (ADR 0077).
func buildIsolatedEnv(base []string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+len(extra)+1)

	for _, kv := range base {
		key, _, _ := strings.Cut(kv, "=")
		if isStrippedEnvKey(key) || key == "AGENTINK_HOOK_DISABLE" {
			continue
		}

		out = append(out, kv)
	}

	for k, v := range extra {
		if isStrippedEnvKey(k) || k == "AGENTINK_HOOK_DISABLE" {
			continue
		}

		out = append(out, k+"="+v)
	}

	out = append(out, "AGENTINK_HOOK_DISABLE=1")

	return out
}

func isStrippedEnvKey(key string) bool {
	return strings.HasPrefix(key, "REX_") || key == "HERDR_PANE_ID" || key == "AGENTINK_MISSION_ID"
}

func buildPrepPrompt(order mission.QueuedData) string {
	var b strings.Builder

	b.WriteString("You are running a READ-ONLY pre-clarification pass for a queued AgentInk mission.\n")
	b.WriteString("Do NOT edit files, do NOT run shell commands, and do NOT call interactive prompts.\n")
	b.WriteString("Inspect only the task below and relevant repository files (read-only) to determine if any owner clarifications are needed before unattended execution.\n")
	b.WriteString("Respond with ONLY a single JSON object (no surrounding prose):\n")
	b.WriteString(`{"ready": bool, "summary": string, "questions": [{"title": string, "body": string, "options": [{"key": "A".."D", "label": string}], "recommended": "A".."D", "critical": bool}]}`)
	b.WriteString("\nRules:\n")
	b.WriteString("- If no owner decisions are needed, return {\"ready\": true, \"summary\": \"...\", \"questions\": []}.\n")
	b.WriteString("- For multiple-choice questions, include 2 to 4 options with keys A..D and set \"recommended\" to one option key.\n")
	b.WriteString("- For open-ended questions, omit \"options\" or set \"options\": [].\n")

	if order.SpecID != "" {
		fmt.Fprintf(&b, "\nSpec ID: %s\n", order.SpecID)
	}

	fmt.Fprintf(&b, "\nMission task:\n%s", strings.TrimSpace(order.Prompt))

	return b.String()
}

// PrepPayload is the strict JSON payload expected on stdout from a read-only
// pre-clarification CLI run.
type PrepPayload struct {
	Ready     bool           `json:"ready"`
	Summary   string         `json:"summary"`
	Questions []PrepQuestion `json:"questions"`
}

// PrepQuestion is one raw question emitted by the LLM before deterministic
// translation to contracts/question.schema.json.
type PrepQuestion struct {
	Title       string       `json:"title"`
	Body        string       `json:"body"`
	Options     []PrepOption `json:"options"`
	Recommended string       `json:"recommended"`
	Critical    bool         `json:"critical"`
}

// PrepOption is one choice in a multiple-choice PrepQuestion.
type PrepOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ParseAndTranslate validates raw stdout from a read-only prep CLI, rejects
// empty output or `agy: no output produced`, translates every question into a
// strict contracts/question.schema.json document, and pre-validates ALL
// documents with contracts.CheckQuestion before returning any of them.
func ParseAndTranslate(stdout []byte, missionID, specID, roundID string) (PrepPayload, []json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(stdout))
	if trimmed == "" {
		return PrepPayload{}, nil, errors.New("preclarify: empty stdout from prep CLI")
	}

	if strings.Contains(strings.ToLower(trimmed), agyNoOutputSignature) {
		return PrepPayload{}, nil, errors.New("preclarify: agy produced no output (permission or plan mode denied)")
	}

	jsonBody, err := extractStrictJSON(trimmed)
	if err != nil {
		return PrepPayload{}, nil, err
	}

	var payload PrepPayload
	if err := json.Unmarshal([]byte(jsonBody), &payload); err != nil {
		return PrepPayload{}, nil, fmt.Errorf("preclarify: invalid JSON output: %w", err)
	}

	if !payload.Ready && len(payload.Questions) == 0 {
		return PrepPayload{}, nil, errors.New("preclarify: prep returned ready=false with no questions")
	}

	docs := make([]json.RawMessage, 0, len(payload.Questions))

	for i, q := range payload.Questions {
		doc, err := translateQuestion(q, missionID, specID, roundID)
		if err != nil {
			return PrepPayload{}, nil, fmt.Errorf("preclarify: question %d: %w", i+1, err)
		}

		if err := contracts.CheckQuestion(doc); err != nil {
			return PrepPayload{}, nil, fmt.Errorf("preclarify: question %d schema check: %w", i+1, err)
		}

		docs = append(docs, doc)
	}

	return payload, docs, nil
}

func extractStrictJSON(trimmed string) (string, error) {
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		return trimmed, nil
	}

	if !strings.HasPrefix(trimmed, "```") || !strings.HasSuffix(trimmed, "```") {
		return "", errors.New("preclarify: stdout is not a strict JSON object")
	}

	inner := strings.TrimPrefix(trimmed, "```")
	fenceLang, body, hasNL := strings.Cut(inner, "\n")

	if !hasNL || (strings.TrimSpace(fenceLang) != "" && !strings.EqualFold(strings.TrimSpace(fenceLang), "json")) {
		return "", errors.New("preclarify: stdout is not a strict JSON object")
	}

	candidate := strings.TrimSpace(strings.TrimSuffix(body, "```"))
	if strings.HasPrefix(candidate, "{") && strings.HasSuffix(candidate, "}") {
		return candidate, nil
	}

	return "", errors.New("preclarify: stdout is not a strict JSON object")
}

func translateQuestion(q PrepQuestion, missionID, specID, roundID string) (json.RawMessage, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		return nil, errors.New("empty title")
	}

	doc := map[string]any{
		"title":      title,
		"mission_id": missionID,
		"round_id":   roundID,
		"agent":      map[string]string{"orchestrator": "none"},
	}

	if body := strings.TrimSpace(q.Body); body != "" {
		doc["body"] = body
	}

	if spec := strings.TrimSpace(specID); spec != "" {
		doc["spec_id"] = spec
	}

	if q.Critical {
		doc["critical"] = true
	}

	switch len(q.Options) {
	case 0:
		doc["kind"] = "escalation"
	case 2, 3, 4:
		doc["kind"] = "decision"
		rec := strings.ToUpper(strings.TrimSpace(q.Recommended))
		opts := make([]map[string]any, 0, len(q.Options))

		for _, o := range q.Options {
			key := strings.ToUpper(strings.TrimSpace(o.Key))

			opt := map[string]any{
				"key":   key,
				"label": strings.TrimSpace(o.Label),
			}
			if rec != "" && key == rec {
				opt["recommended"] = true
			}

			opts = append(opts, opt)
		}

		doc["options"] = opts
	default:
		return nil, fmt.Errorf("options count %d must be 0 (escalation) or 2..4 (decision)", len(q.Options))
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal translated question: %w", err)
	}

	return raw, nil
}

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit > 0 {
		rem := c.limit - c.buf.Len()
		if rem <= 0 {
			return len(p), nil
		}

		if len(p) > rem {
			_, _ = c.buf.Write(p[:rem])

			return len(p), nil
		}
	}

	_, _ = c.buf.Write(p)

	return len(p), nil
}

func (c *cappedBuffer) Bytes() []byte { return slices.Clone(c.buf.Bytes()) }

func clipString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}

	return s[:maxLen] + "..."
}
