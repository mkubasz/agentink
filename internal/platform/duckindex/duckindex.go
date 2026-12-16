// Package duckindex maintains inkd's disposable materialized DuckDB index
// (<data>/hub.duckdb, mode 0600) on top of events.jsonl and repo markdown files
// (ADR 0012).
package duckindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	// Register the in-process DuckDB database/sql driver.
	_ "github.com/duckdb/duckdb-go/v2"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS projects (
	slug TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	specs_dir TEXT NOT NULL,
	orchestrator TEXT NOT NULL,
	type TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	registered_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plans (
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	title TEXT NOT NULL,
	path TEXT NOT NULL,
	total_count INTEGER NOT NULL,
	done_count INTEGER NOT NULL,
	PRIMARY KEY (project, plan_id)
);

CREATE TABLE IF NOT EXISTS plan_items (
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	ord INTEGER NOT NULL,
	spec_id TEXT NOT NULL,
	title TEXT NOT NULL,
	note TEXT NOT NULL,
	status TEXT NOT NULL,
	step TEXT NOT NULL,
	column_name TEXT NOT NULL,
	terminal BOOLEAN NOT NULL,
	tasks_total INTEGER NOT NULL,
	tasks_done INTEGER NOT NULL,
	PRIMARY KEY (project, plan_id, ord)
);

CREATE TABLE IF NOT EXISTS specs (
	project TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	title TEXT NOT NULL,
	path TEXT NOT NULL,
	step TEXT NOT NULL,
	status TEXT NOT NULL,
	column_name TEXT NOT NULL,
	level TEXT NOT NULL,
	mode TEXT NOT NULL,
	branch TEXT NOT NULL,
	area TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	summary TEXT NOT NULL,
	updated TEXT NOT NULL,
	spec_hash TEXT NOT NULL,
	tasks_total INTEGER NOT NULL,
	tasks_done INTEGER NOT NULL,
	archived BOOLEAN NOT NULL,
	PRIMARY KEY (project, spec_id)
);

CREATE TABLE IF NOT EXISTS questions (
	question_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	rev INTEGER NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	critical BOOLEAN NOT NULL,
	status TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	round_id TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	area TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	asked_at TEXT NOT NULL,
	answered_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS missions (
	mission_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	workflow TEXT NOT NULL,
	stage TEXT NOT NULL,
	profile TEXT NOT NULL,
	model TEXT NOT NULL,
	effort TEXT NOT NULL,
	prompt TEXT NOT NULL,
	runtime_kind TEXT NOT NULL,
	status TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	handle_json TEXT NOT NULL,
	exit_code INTEGER,
	reason TEXT NOT NULL,
	skill_items_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	finished_at TEXT NOT NULL,
	activity_state TEXT NOT NULL DEFAULT '',
	activity_tool TEXT NOT NULL DEFAULT '',
	activity_since TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS events (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	occurred_at TEXT NOT NULL,
	project TEXT NOT NULL,
	subject TEXT NOT NULL,
	rev INTEGER NOT NULL,
	correlation_id TEXT NOT NULL,
	causation_id TEXT NOT NULL
);
`

var (
	// ErrClosed is returned when a method is called after Close.
	ErrClosed = errors.New("duckindex: index closed")

	specIDPrefixRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:-|\.|$)`)
)

// InboxQuery filters rows returned by QueryInbox.
type InboxQuery struct {
	Project string
	Status  string
	SpecID  string
	RoundID string
	PlanID  string
	Area    string
	Tag     string
}

// SpecQuery filters rows returned by QuerySpecs.
type SpecQuery struct {
	Project         string
	PlanID          string
	Column          string
	Step            string
	Status          string
	Area            string
	Tag             string
	IncludeArchived bool
}

// SpecRecord is one indexed spec card row.
type SpecRecord struct {
	Project    string
	SpecID     string
	Title      string
	Path       string
	Step       string
	Status     string
	Column     string
	Level      string
	Mode       string
	Branch     string
	Area       string
	Tags       []string
	Summary    string
	Updated    string
	SpecHash   string
	TasksTotal int
	TasksDone  int
	Archived   bool
}

// fixedRFC3339Nano pads fractional seconds to 9 digits so lexicographical SQL
// ORDER BY matches exact time.Time chronological ordering across sub-second events.
const fixedRFC3339Nano = "2006-01-02T15:04:05.000000000Z"

// PlanItemRecord is one entry in a plan's queue.
type PlanItemRecord struct {
	Project    string
	PlanID     string
	Ord        int
	SpecID     string
	Title      string
	Note       string
	Status     string
	Step       string
	Column     string
	Terminal   bool
	TasksTotal int
	TasksDone  int
}

// PlanRecord is one indexed base plan with its queue items.
type PlanRecord struct {
	Project    string
	PlanID     string
	Title      string
	Path       string
	TotalCount int
	DoneCount  int
	Items      []PlanItemRecord
}

// Index wraps inkd's single-writer disposable DuckDB index.
type Index struct {
	mu     sync.Mutex
	db     *sql.DB
	path   string
	logger *slog.Logger
	closed bool
}

// Open opens or recreates the disposable DuckDB index at dbPath, ensures mode
// 0600, creates tables, and truncates existing rows so startup replay and
// workspace scanning reconcile cleanly without duplicates or ghost rows.
func Open(ctx context.Context, dbPath string, logger *slog.Logger) (*Index, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("duckindex: mkdir: %w", err)
	}

	db, err := openAndInit(ctx, dbPath)
	if err != nil {
		logger.Warn("duckindex: recreating corrupt or unreadable index", "path", dbPath, "err", err)
		removeDBFiles(dbPath)

		db, err = openAndInit(ctx, dbPath)
		if err != nil {
			return nil, fmt.Errorf("duckindex: open after rebuild: %w", err)
		}
	}

	if err := os.Chmod(dbPath, 0o600); err != nil {
		_ = db.Close()

		return nil, fmt.Errorf("duckindex: chmod: %w", err)
	}

	return &Index{db: db, path: dbPath, logger: logger}, nil
}

func openAndInit(ctx context.Context, dbPath string) (*sql.DB, error) {
	db, err := sql.Open("duckdb", dbPath)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()

		return nil, err
	}

	// hub.duckdb is a disposable materialized index rebuilt on every startup
	// (REQ-3.1): drop and recreate tables so schema changes never stall on an
	// older hub.duckdb left on disk.
	dropStmts := []string{
		"DROP TABLE IF EXISTS plan_items",
		"DROP TABLE IF EXISTS plans",
		"DROP TABLE IF EXISTS specs",
		"DROP TABLE IF EXISTS questions",
		"DROP TABLE IF EXISTS projects",
		"DROP TABLE IF EXISTS missions",
		"DROP TABLE IF EXISTS events",
	}

	for _, stmt := range dropStmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			_ = db.Close()

			return nil, err
		}
	}

	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		_ = db.Close()

		return nil, err
	}

	return db, nil
}

func removeDBFiles(dbPath string) {
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + ".wal")
	_ = os.Remove(dbPath + ".tmp")
}

// Ping verifies the DuckDB handle is still open and responsive for readiness probes.
func (idx *Index) Ping(ctx context.Context) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	return idx.db.PingContext(ctx)
}

// Close synchronously closes the DuckDB handle, releasing its file lock.
func (idx *Index) Close() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil
	}

	idx.closed = true

	return idx.db.Close()
}

// ApplyEvent indexes one eventlog envelope into events and the corresponding
// domain projection table (projects or questions).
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

// applyProjection updates the domain table the event belongs to.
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

func (idx *Index) applyQuestionAsked(ctx context.Context, e eventlog.Envelope) error {
	var asked struct {
		Question json.RawMessage `json:"question"`
	}

	if err := json.Unmarshal(e.Data, &asked); err != nil {
		return fmt.Errorf("duckindex: asked payload: %w", err)
	}

	var q struct {
		Kind     string   `json:"kind"`
		Title    string   `json:"title"`
		Critical bool     `json:"critical"`
		SpecID   string   `json:"spec_id"`
		RoundID  string   `json:"round_id"`
		PlanID   string   `json:"plan_id"`
		Area     string   `json:"area"`
		Tags     []string `json:"tags"`
		Spec     *struct {
			Path string `json:"path"`
		} `json:"spec"`
	}

	if err := json.Unmarshal(asked.Question, &q); err != nil {
		return fmt.Errorf("duckindex: question payload: %w", err)
	}

	rev := e.Rev
	if rev <= 0 {
		rev = 1
	}

	specID := q.SpecID
	if specID == "" && q.Spec != nil && q.Spec.Path != "" {
		if m := specIDPrefixRe.FindStringSubmatch(path.Base(q.Spec.Path)); len(m) == 2 {
			specID = m[1]
		}
	}

	tagsJSON, _ := json.Marshal(nonNilSlice(q.Tags))

	_, err := idx.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO questions
		 (question_id, project, rev, kind, title, critical, status, spec_id, round_id, plan_id, area, tags_json, asked_at, answered_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'asked', ?, ?, ?, ?, ?, ?, '')`,
		questionID(e.Subject), e.Project, rev, q.Kind, q.Title, q.Critical,
		specID, q.RoundID, q.PlanID, q.Area, string(tagsJSON), e.At.UTC().Format(fixedRFC3339Nano),
	)

	return err
}

func (idx *Index) applyAnswerConfirmed(ctx context.Context, e eventlog.Envelope) error {
	var c struct {
		ConfirmedAt string `json:"confirmed_at"`
	}

	_ = json.Unmarshal(e.Data, &c)

	at := e.At.UTC().Format(fixedRFC3339Nano)

	if c.ConfirmedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, c.ConfirmedAt); err == nil {
			at = t.UTC().Format(fixedRFC3339Nano)
		}
	}

	_, err := idx.db.ExecContext(ctx,
		`UPDATE questions SET status = 'confirmed', answered_at = ? WHERE question_id = ?`,
		at, questionID(e.Subject),
	)

	return err
}

func (idx *Index) updateQuestionStatus(ctx context.Context, id, status string) error {
	_, err := idx.db.ExecContext(ctx, `UPDATE questions SET status = ? WHERE question_id = ? AND status <> 'withdrawn'`, status, id)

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
		 WHERE mission_id = ? AND status NOT IN ('finished', 'failed', 'stopped')`,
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
		 WHERE mission_id = ? AND status NOT IN ('finished', 'failed', 'stopped')`,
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

// applyMissionStateChanged keeps the activity state (ADR 0016); it is apart
// from the sticky lifecycle status, so terminal rows take it too.
func (idx *Index) applyMissionStateChanged(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		MissionID string    `json:"mission_id"`
		State     string    `json:"state"`
		Tool      string    `json:"tool"`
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
		`UPDATE missions SET activity_state = ?, activity_tool = ?, activity_since = ? WHERE mission_id = ?`,
		d.State, d.Tool, d.Since.UTC().Format(fixedRFC3339Nano), id)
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
		 WHERE mission_id = ? AND status NOT IN ('finished', 'failed', 'stopped')`,
		status, code, reason, at, at, id,
	)

	return err
}

func missionID(subject string) string {
	const prefix = "mission/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
}

// ReplaceWorkspace atomically replaces all indexed specs and plans for project.
func (idx *Index) ReplaceWorkspace(ctx context.Context, project string, specs []SpecRecord, plans []PlanRecord) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("duckindex: begin tx: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, q := range []string{
		`DELETE FROM specs WHERE project = ?`,
		`DELETE FROM plan_items WHERE project = ?`,
		`DELETE FROM plans WHERE project = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, project); err != nil {
			return err
		}
	}

	for _, s := range specs {
		if err := execUpsertSpec(ctx, tx, s); err != nil {
			return err
		}
	}

	if err := execReplacePlans(ctx, tx, project, plans); err != nil {
		return err
	}

	return tx.Commit()
}

// ReplaceProjectPlans atomically updates indexed plans and plan_items for project
// (for example after a spec move or single-spec disk refresh).
func (idx *Index) ReplaceProjectPlans(ctx context.Context, project string, plans []PlanRecord) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("duckindex: begin plans tx: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	if err := execReplacePlans(ctx, tx, project, plans); err != nil {
		return err
	}

	return tx.Commit()
}

func execReplacePlans(ctx context.Context, ex sqlExecer, project string, plans []PlanRecord) error {
	for _, q := range []string{
		`DELETE FROM plan_items WHERE project = ?`,
		`DELETE FROM plans WHERE project = ?`,
	} {
		if _, err := ex.ExecContext(ctx, q, project); err != nil {
			return err
		}
	}

	for _, p := range plans {
		if _, err := ex.ExecContext(ctx,
			`INSERT OR REPLACE INTO plans (project, plan_id, title, path, total_count, done_count)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			p.Project, p.PlanID, p.Title, p.Path, p.TotalCount, p.DoneCount,
		); err != nil {
			return err
		}

		for _, item := range p.Items {
			if _, err := ex.ExecContext(ctx,
				`INSERT OR REPLACE INTO plan_items
				 (project, plan_id, ord, spec_id, title, note, status, step, column_name, terminal, tasks_total, tasks_done)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				item.Project, item.PlanID, item.Ord, item.SpecID, item.Title, item.Note,
				item.Status, item.Step, item.Column, item.Terminal, item.TasksTotal, item.TasksDone,
			); err != nil {
				return err
			}
		}
	}

	return nil
}

// UpsertSpec inserts or replaces one spec record.
func (idx *Index) UpsertSpec(ctx context.Context, s SpecRecord) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	return execUpsertSpec(ctx, idx.db, s)
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func execUpsertSpec(ctx context.Context, ex sqlExecer, s SpecRecord) error {
	tagsJSON, _ := json.Marshal(nonNilSlice(s.Tags))
	_, err := ex.ExecContext(ctx,
		`INSERT OR REPLACE INTO specs
		 (project, spec_id, title, path, step, status, column_name, level, mode, branch, area, tags_json, summary, updated, spec_hash, tasks_total, tasks_done, archived)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.Project, s.SpecID, s.Title, s.Path, s.Step, s.Status, s.Column, s.Level, s.Mode,
		s.Branch, s.Area, string(tagsJSON), s.Summary, s.Updated, s.SpecHash, s.TasksTotal, s.TasksDone, s.Archived,
	)

	return err
}

func questionID(subject string) string {
	const prefix = "question/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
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

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}

	return in
}
