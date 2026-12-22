package duckindex

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

var specIDPrefixRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:-|\.|$)`)

// ApplyEvent indexes one eventlog envelope into events and the corresponding
// domain projection table (projects, questions, or missions).
func (idx *Index) ApplyEvent(ctx context.Context, e eventlog.Envelope) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	_, err := idx.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO events (id, type, occurred_at, project, subject, rev, correlation_id, causation_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Type, e.At.UTC().Format(fixedRFC3339Nano), e.Project, e.Subject, e.Rev, e.CorrelationID, e.CausationID,
	)
	if err != nil {
		return fmt.Errorf("duckindex: insert event: %w", err)
	}

	return idx.applyProjection(ctx, e)
}

// applyProjection routes the envelope to the domain projection it belongs to.
func (idx *Index) applyProjection(ctx context.Context, e eventlog.Envelope) error {
	if strings.HasPrefix(e.Type, "Mission") {
		return idx.applyMission(ctx, e)
	}

	switch e.Type {
	case "ProjectRegistered":
		return idx.applyProjectRegistered(ctx, e)
	case "QuestionAsked":
		return idx.applyQuestionAsked(ctx, e)
	case "AnswerConfirmed":
		return idx.applyAnswerConfirmed(ctx, e)
	case "DeliveryFailed":
		return idx.applyDeliveryFailed(ctx, e)
	case "PageRendered", "PagePublished", "InkReceived", "AnswerRecognized", "ConfirmationRequested", "AnswerDelivered", "QuestionWithdrawn":
		return idx.updateQuestionStatus(ctx, questionID(e.Subject), statusForEvent(e.Type))
	}

	return nil
}

func (idx *Index) applyMission(ctx context.Context, e eventlog.Envelope) error {
	switch e.Type {
	case "MissionQueued":
		return idx.applyMissionQueued(ctx, e)
	case "MissionLaunching":
		return idx.applyMissionLaunching(ctx, e)
	case "MissionRunning":
		return idx.applyMissionRunning(ctx, e)
	case "MissionFinished":
		return idx.applyMissionFinished(ctx, e)
	case "MissionFailed":
		return idx.applyMissionFailed(ctx, e)
	case "MissionStopped":
		return idx.applyMissionStopped(ctx, e)
	case "MissionReopened":
		return idx.applyMissionReopened(ctx, e)
	case "MissionStateChanged":
		return idx.applyMissionStateChanged(ctx, e)
	}

	return nil
}

func (idx *Index) applyProjectRegistered(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		Slug         string   `json:"slug"`
		Name         string   `json:"name"`
		Path         string   `json:"path"`
		SpecsDir     string   `json:"specs_dir"`
		Orchestrator string   `json:"orchestrator"`
		Type         string   `json:"type"`
		Tags         []string `json:"tags"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: project payload: %w", err)
	}

	tagsJSON, _ := json.Marshal(nonNilSlice(d.Tags))

	_, err := idx.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO projects (slug, name, path, specs_dir, orchestrator, type, tags_json, registered_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Slug, d.Name, d.Path, d.SpecsDir, d.Orchestrator, d.Type, string(tagsJSON), e.At.UTC().Format(fixedRFC3339Nano),
	)

	return err
}

type indexedQuestionOption struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended"`
	Why         string `json:"why,omitempty"`
}

func (idx *Index) applyQuestionAsked(ctx context.Context, e eventlog.Envelope) error {
	var asked struct {
		Question json.RawMessage `json:"question"`
	}

	if err := json.Unmarshal(e.Data, &asked); err != nil {
		return fmt.Errorf("duckindex: asked payload: %w", err)
	}

	var q struct {
		Kind      string                  `json:"kind"`
		Title     string                  `json:"title"`
		Body      string                  `json:"body"`
		Options   []indexedQuestionOption `json:"options"`
		Critical  bool                    `json:"critical"`
		SpecID    string                  `json:"spec_id"`
		MissionID string                  `json:"mission_id"`
		RoundID   string                  `json:"round_id"`
		PlanID    string                  `json:"plan_id"`
		Area      string                  `json:"area"`
		Tags      []string                `json:"tags"`
		Spec      *struct {
			Path string `json:"path"`
		} `json:"spec"`
		Agent *struct {
			Rex *struct {
				Block string `json:"block"`
			} `json:"rex"`
		} `json:"agent"`
	}

	if err := json.Unmarshal(asked.Question, &q); err != nil {
		return fmt.Errorf("duckindex: question payload: %w", err)
	}

	rev := max(e.Rev, 1)

	specID := q.SpecID
	if specID == "" && q.Spec != nil && q.Spec.Path != "" {
		if m := specIDPrefixRe.FindStringSubmatch(path.Base(q.Spec.Path)); len(m) == 2 {
			specID = m[1]
		}
	}

	rexBlock := ""
	if q.Agent != nil && q.Agent.Rex != nil {
		rexBlock = strings.TrimSpace(q.Agent.Rex.Block)
	}

	tags := nonNilSlice(q.Tags)
	tagsJSON, _ := json.Marshal(tags)
	optsJSON, _ := json.Marshal(q.Options)
	searchText := buildQuestionSearchText(q.Title, q.Body, q.Area, tags, "", "")

	_, err := idx.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO questions
		 (question_id, project, rev, kind, title, body, options_json, critical, status, spec_id, mission_id, rex_block, round_id, plan_id, area, tags_json,
		  answer_choice, answer_label, answer_recommended, answer_words, answer_actor, search_text, asked_at, answered_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'asked', ?, ?, ?, ?, ?, ?, ?, '', '', FALSE, '', '', ?, ?, '')`,
		questionID(e.Subject), e.Project, rev, q.Kind, q.Title, q.Body, string(optsJSON), q.Critical,
		specID, strings.TrimSpace(q.MissionID), rexBlock, q.RoundID, q.PlanID, q.Area, string(tagsJSON), searchText, e.At.UTC().Format(fixedRFC3339Nano),
	)
	if err == nil {
		idx.ftsDirty = true
		idx.graphDecisionsDirty = true
	}

	return err
}

func (idx *Index) applyAnswerConfirmed(ctx context.Context, e eventlog.Envelope) error {
	var c struct {
		ConfirmedAt string `json:"confirmed_at"`
		Words       string `json:"words"`
		Source      struct {
			Actor string `json:"actor"`
		} `json:"source"`
		Fields map[string]answerFieldPayload `json:"fields"`
	}

	_ = json.Unmarshal(e.Data, &c)

	at := e.At.UTC().Format(fixedRFC3339Nano)

	if c.ConfirmedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, c.ConfirmedAt); err == nil {
			at = t.UTC().Format(fixedRFC3339Nano)
		}
	}

	qid := questionID(e.Subject)
	choice := extractAnswerChoice(c.Fields)

	var title, body, area, tagsJSON, optsJSON string

	_ = idx.db.QueryRowContext(ctx,
		`SELECT title, body, area, tags_json, options_json FROM questions WHERE question_id = ?`,
		qid,
	).Scan(&title, &body, &area, &tagsJSON, &optsJSON)

	label, recommended := matchChosenOption(optsJSON, choice)

	var tags []string

	_ = json.Unmarshal([]byte(tagsJSON), &tags)

	searchText := buildQuestionSearchText(title, body, area, tags, label, c.Words)

	_, err := idx.db.ExecContext(ctx,
		`UPDATE questions
		 SET status = 'confirmed',
		     answered_at = ?,
		     answer_choice = ?,
		     answer_label = ?,
		     answer_recommended = ?,
		     answer_words = ?,
		     answer_actor = ?,
		     search_text = ?,
		     delivery_error = '',
		     delivery_failed_at = ''
		 WHERE question_id = ?`,
		at, choice, label, recommended, strings.TrimSpace(c.Words), strings.TrimSpace(c.Source.Actor), searchText, qid,
	)
	if err == nil {
		idx.ftsDirty = true
		idx.graphDecisionsDirty = true
	}

	return err
}

type answerFieldPayload struct {
	Kind  string `json:"kind"`
	Value any    `json:"value"`
}

func extractAnswerChoice(fields map[string]answerFieldPayload) string {
	if f, ok := fields["choice"]; ok {
		if s, ok := f.Value.(string); ok {
			return strings.TrimSpace(strings.ToUpper(s))
		}
	}

	if f, ok := fields["stamp"]; ok {
		if b, ok := f.Value.(bool); ok {
			if b {
				return "APPROVE"
			}

			return "REJECT"
		}
	}

	return ""
}

func matchChosenOption(optsJSON, choice string) (string, bool) {
	if choice == "" || optsJSON == "" {
		return "", false
	}

	var opts []indexedQuestionOption
	if err := json.Unmarshal([]byte(optsJSON), &opts); err != nil {
		return "", false
	}

	for _, opt := range opts {
		if strings.EqualFold(strings.TrimSpace(opt.Key), choice) {
			return strings.TrimSpace(opt.Label), opt.Recommended
		}
	}

	return "", false
}

func buildQuestionSearchText(title, body, area string, tags []string, answerLabel, answerWords string) string {
	parts := make([]string, 0, 6)

	for _, s := range []string{title, body, area, strings.Join(tags, " "), answerLabel, answerWords} {
		if t := strings.TrimSpace(s); t != "" {
			parts = append(parts, t)
		}
	}

	return strings.Join(parts, "\n")
}

func (idx *Index) applyDeliveryFailed(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		Reason string `json:"reason"`
	}

	_ = json.Unmarshal(e.Data, &d)

	reason := strings.TrimSpace(d.Reason)
	if reason == "" {
		reason = "delivery failed"
	}

	// Record DeliveryFailed ONLY on confirmed questions so pending/delivered/withdrawn
	// rows are never polluted (ADR 0023).
	_, err := idx.db.ExecContext(ctx,
		`UPDATE questions
		 SET delivery_error = ?, delivery_failed_at = ?
		 WHERE question_id = ? AND status = 'confirmed'`,
		reason, e.At.UTC().Format(fixedRFC3339Nano), questionID(e.Subject),
	)

	return err
}

func (idx *Index) updateQuestionStatus(ctx context.Context, id, status string) error {
	var err error
	if status == "delivered" {
		_, err = idx.db.ExecContext(ctx,
			`UPDATE questions SET status = ?, delivery_error = '', delivery_failed_at = '' WHERE question_id = ? AND status <> 'withdrawn'`,
			status, id,
		)
	} else {
		_, err = idx.db.ExecContext(ctx,
			`UPDATE questions SET status = ? WHERE question_id = ? AND status <> 'withdrawn'`,
			status, id,
		)
	}

	if err == nil {
		idx.graphDecisionsDirty = true
	}

	return err
}

func (idx *Index) applyMissionQueued(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID      string          `json:"mission_id"`
		Project        string          `json:"project"`
		SpecID         string          `json:"spec_id"`
		Workflow       string          `json:"workflow"`
		Stage          string          `json:"stage"`
		Profile        string          `json:"profile"`
		Model          string          `json:"model"`
		Effort         string          `json:"effort"`
		Prompt         string          `json:"prompt"`
		RuntimeKind    string          `json:"runtime_kind"`
		IdempotencyKey string          `json:"idempotency_key"`
		SkillItems     json.RawMessage `json:"skill_items"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission queued payload: %w", err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	proj := d.Project
	if proj == "" {
		proj = e.Project
	}

	skillsJSON := "[]"
	if len(d.SkillItems) > 0 {
		skillsJSON = string(d.SkillItems)
	}

	at := e.At.UTC().Format(fixedRFC3339Nano)
	_, err := idx.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO missions
		 (mission_id, project, spec_id, workflow, stage, profile, model, effort, prompt, runtime_kind, status,
		  idempotency_key, handle_json, exit_code, reason, skill_items_json, created_at, updated_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?, '{}', NULL, '', ?, ?, ?, '')`,
		id, proj, d.SpecID, d.Workflow, d.Stage, d.Profile, d.Model, d.Effort, d.Prompt,
		d.RuntimeKind, d.IdempotencyKey, skillsJSON, at, at,
	)

	return err
}

func (idx *Index) applyMissionLaunching(ctx context.Context, e eventlog.Envelope) error {
	at := e.At.UTC().Format(fixedRFC3339Nano)
	_, err := idx.db.ExecContext(ctx,
		`UPDATE missions SET status = 'launching', updated_at = ?
		 WHERE mission_id = ? AND status NOT IN `+sqlTerminalMissionStates,
		at, missionID(e.Subject),
	)

	return err
}

func (idx *Index) applyMissionRunning(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID   string            `json:"mission_id"`
		RuntimeKind string            `json:"runtime_kind"`
		Handle      map[string]string `json:"handle"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission running payload: %w", err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	handleJSON := "{}"

	if len(d.Handle) > 0 {
		if raw, err := json.Marshal(d.Handle); err == nil {
			handleJSON = string(raw)
		}
	}

	at := e.At.UTC().Format(fixedRFC3339Nano)

	_, err := idx.db.ExecContext(ctx,
		`UPDATE missions SET status = 'running', runtime_kind = COALESCE(NULLIF(?, ''), runtime_kind), handle_json = ?, updated_at = ?
		 WHERE mission_id = ? AND status NOT IN `+sqlTerminalMissionStates,
		d.RuntimeKind, handleJSON, at, id,
	)

	return err
}

func (idx *Index) applyMissionFinished(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID string `json:"mission_id"`
		ExitCode  int    `json:"exit_code"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission finished payload: %w", err)
	}

	code := d.ExitCode

	return idx.execMissionTerminal(ctx, e, d.MissionID, "finished", &code, "")
}

func (idx *Index) applyMissionFailed(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID string `json:"mission_id"`
		ExitCode  *int   `json:"exit_code"`
		Reason    string `json:"reason"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission failed payload: %w", err)
	}

	return idx.execMissionTerminal(ctx, e, d.MissionID, "failed", d.ExitCode, d.Reason)
}

func (idx *Index) applyMissionStopped(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID string `json:"mission_id"`
		Reason    string `json:"reason"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission stopped payload: %w", err)
	}

	return idx.execMissionTerminal(ctx, e, d.MissionID, "stopped", nil, d.Reason)
}

func (idx *Index) applyMissionReopened(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID   string            `json:"mission_id"`
		RuntimeKind string            `json:"runtime_kind"`
		Handle      map[string]string `json:"handle"`
		ClearHandle bool              `json:"clear_handle"`
		Model       string            `json:"model"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission reopened payload: %w", err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	handleJSON := ""

	if len(d.Handle) > 0 {
		if raw, err := json.Marshal(d.Handle); err == nil {
			handleJSON = string(raw)
		}
	} else if d.ClearHandle {
		handleJSON = "{}"
	}

	at := e.At.UTC().Format(fixedRFC3339Nano)

	_, err := idx.db.ExecContext(ctx,
		`UPDATE missions
		 SET status = 'running',
		     runtime_kind = COALESCE(NULLIF(?, ''), runtime_kind),
		     handle_json = CASE WHEN ? != '' THEN ? ELSE handle_json END,
		     model = COALESCE(NULLIF(?, ''), model),
		     exit_code = NULL,
		     reason = '',
		     finished_at = '',
		     updated_at = ?
		 WHERE mission_id = ?`,
		d.RuntimeKind, handleJSON, handleJSON, d.Model, at, id,
	)

	return err
}

// applyMissionStateChanged keeps the activity state (ADR 0016); it is apart
// from the sticky lifecycle status, so terminal rows take it too.
func (idx *Index) applyMissionStateChanged(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID string    `json:"mission_id"`
		State     string    `json:"state"`
		Tool      string    `json:"tool"`
		Detail    string    `json:"detail"`
		Since     time.Time `json:"since"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("duckindex: mission state payload: %w", err)
	}

	id := d.MissionID
	if id == "" {
		id = missionID(e.Subject)
	}

	_, err := idx.db.ExecContext(ctx,
		`UPDATE missions SET activity_state = ?, activity_tool = ?, activity_detail = ?, activity_since = ? WHERE mission_id = ?`,
		d.State, d.Tool, d.Detail, d.Since.UTC().Format(fixedRFC3339Nano), id)
	if err != nil {
		return fmt.Errorf("duckindex: mission state: %w", err)
	}

	return nil
}

func (idx *Index) execMissionTerminal(ctx context.Context, e eventlog.Envelope, id, status string, exitCode *int, reason string) error {
	if id == "" {
		id = missionID(e.Subject)
	}

	var code any
	if exitCode != nil {
		code = *exitCode
	}

	at := e.At.UTC().Format(fixedRFC3339Nano)
	_, err := idx.db.ExecContext(ctx,
		`UPDATE missions SET status = ?, exit_code = ?, reason = ?, updated_at = ?, finished_at = ?
		 WHERE mission_id = ? AND status NOT IN `+sqlTerminalMissionStates,
		status, code, reason, at, at, id,
	)

	return err
}

func missionID(subject string) string {
	return strings.TrimPrefix(subject, "mission/")
}

func questionID(subject string) string {
	return strings.TrimPrefix(subject, "question/")
}

func statusForEvent(eventType string) string {
	switch eventType {
	case "PageRendered":
		return "rendered"
	case "PagePublished":
		return "published"
	case "InkReceived", "AnswerRecognized":
		return "received"
	case "ConfirmationRequested":
		return "confirming"
	case "AnswerConfirmed":
		return "confirmed"
	case "AnswerDelivered":
		return "delivered"
	case "QuestionWithdrawn":
		return "withdrawn"
	default:
		return "asked"
	}
}
