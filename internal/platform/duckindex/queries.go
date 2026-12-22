package duckindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const inboxSelectBase = `SELECT q.question_id, q.project, q.rev, q.kind, q.title, q.critical, q.status,
	q.spec_id, q.mission_id, q.round_id, COALESCE(NULLIF(q.plan_id, ''), pi.derived_plan, '') AS eff_plan, q.area, q.tags_json, q.asked_at, q.answered_at,
	q.delivery_error, q.delivery_failed_at
FROM questions q
LEFT JOIN (
	SELECT project, spec_id, MIN(plan_id) AS derived_plan
	FROM plan_items
	WHERE spec_id <> ''
	GROUP BY project, spec_id
) pi ON pi.project = q.project AND pi.spec_id = q.spec_id
WHERE (
	(? = '' AND q.status NOT IN ('delivered', 'withdrawn'))
	OR (? = 'pending' AND q.status IN ` + sqlPendingStatuses + `)
	OR (? = 'answered' AND q.status IN ` + sqlConfirmedStatuses + `)
	OR (? = 'all' AND q.status <> 'withdrawn')
)
AND (? = '' OR q.project = ?)
AND (? = '' OR q.spec_id = ?)
AND (? = '' OR q.mission_id = ?)
AND (? = '' OR q.round_id = ?)
AND (? = '' OR COALESCE(NULLIF(q.plan_id, ''), pi.derived_plan, '') = ?)
AND (? = '' OR q.area = ?)`

const (
	inboxQueryPending  = inboxSelectBase + ` ORDER BY q.critical DESC, q.asked_at ASC, q.question_id ASC`
	inboxQueryAnswered = inboxSelectBase + ` ORDER BY CASE WHEN q.answered_at <> '' THEN q.answered_at ELSE q.asked_at END DESC, q.question_id ASC`
)

// QueryInbox returns filtered inbox rows from DuckDB, deriving plan_id via
// plan_items when a question carries spec_id without an explicit plan_id.
func (idx *Index) QueryInbox(ctx context.Context, q InboxQuery) ([]api.InboxRow, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	stmt := inboxQueryPending
	if q.Status == "answered" {
		stmt = inboxQueryAnswered
	}

	rows, err := idx.db.QueryContext(ctx, stmt,
		q.Status, q.Status, q.Status, q.Status,
		q.Project, q.Project,
		q.SpecID, q.SpecID,
		q.MissionID, q.MissionID,
		q.RoundID, q.RoundID,
		q.PlanID, q.PlanID,
		q.Area, q.Area,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query inbox: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanInboxRows(rows, q.Tag)
}

func scanInboxRows(rows *sql.Rows, tag string) ([]api.InboxRow, error) {
	out := make([]api.InboxRow, 0)

	for rows.Next() {
		var (
			row         api.InboxRow
			tagsJSON    string
			askedStr    string
			answerStr   string
			delivErrAtS string
		)

		if err := rows.Scan(
			&row.QuestionID, &row.Project, &row.Rev, &row.Kind, &row.Title, &row.Critical, &row.Status,
			&row.SpecID, &row.MissionID, &row.RoundID, &row.PlanID, &row.Area, &tagsJSON, &askedStr, &answerStr,
			&row.DeliveryError, &delivErrAtS,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan inbox: %w", err)
		}

		_ = json.Unmarshal([]byte(tagsJSON), &row.Tags)
		if len(row.Tags) == 0 {
			row.Tags = nil
		}

		if tag != "" && !slices.Contains(row.Tags, tag) {
			continue
		}

		if t, err := time.Parse(time.RFC3339Nano, askedStr); err == nil {
			row.AskedAt = t
		}

		if answerStr != "" {
			if t, err := time.Parse(time.RFC3339Nano, answerStr); err == nil {
				row.AnsweredAt = &t
			}
		}

		row.DeliveryFailedAt = parseTimePtr(delivErrAtS)

		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: iterate inbox: %w", err)
	}

	return out, nil
}

const specSelectQuery = `SELECT s.project, s.spec_id, s.title, s.path, s.step, s.status, s.column_name,
	s.level, s.mode, s.branch, s.area, s.tags_json, s.summary, s.updated,
	s.spec_hash, s.tasks_total, s.tasks_done, s.archived
FROM specs s
WHERE (? OR s.archived = FALSE)
AND (? = '' OR s.project = ?)
AND (? = '' OR s.column_name = ?)
AND (? = '' OR s.step = ?)
AND (? = '' OR s.status = ?)
AND (? = '' OR s.area = ?)
AND (? = '' OR EXISTS (
	SELECT 1 FROM plan_items pi
	WHERE pi.project = s.project AND pi.spec_id = s.spec_id AND pi.plan_id = ?
))
ORDER BY s.project ASC, s.spec_id ASC`

// QuerySpecs returns filtered spec rows from DuckDB.
func (idx *Index) QuerySpecs(ctx context.Context, q SpecQuery) ([]SpecRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	rows, err := idx.db.QueryContext(ctx, specSelectQuery,
		q.IncludeArchived,
		q.Project, q.Project,
		q.Column, q.Column,
		q.Step, q.Step,
		q.Status, q.Status,
		q.Area, q.Area,
		q.PlanID, q.PlanID,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query specs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanSpecRows(rows, q.Tag)
}

func scanSpecRows(rows *sql.Rows, tag string) ([]SpecRecord, error) {
	out := make([]SpecRecord, 0)

	for rows.Next() {
		var (
			rec      SpecRecord
			tagsJSON string
		)

		if err := rows.Scan(
			&rec.Project, &rec.SpecID, &rec.Title, &rec.Path, &rec.Step, &rec.Status, &rec.Column,
			&rec.Level, &rec.Mode, &rec.Branch, &rec.Area, &tagsJSON, &rec.Summary, &rec.Updated,
			&rec.SpecHash, &rec.TasksTotal, &rec.TasksDone, &rec.Archived,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan spec: %w", err)
		}

		_ = json.Unmarshal([]byte(tagsJSON), &rec.Tags)
		if len(rec.Tags) == 0 {
			rec.Tags = nil
		}

		if tag != "" && !slices.Contains(rec.Tags, tag) {
			continue
		}

		out = append(out, rec)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: iterate specs: %w", err)
	}

	return out, nil
}

// QueryPlans returns indexed base plans and their ordered queue items.
func (idx *Index) QueryPlans(ctx context.Context, project string) ([]PlanRecord, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	rows, err := idx.db.QueryContext(ctx,
		`SELECT project, plan_id, title, path, health, plan_hash, total_count, done_count
		 FROM plans WHERE (? = '' OR project = ?) ORDER BY project ASC, plan_id ASC`,
		project, project,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query plans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	plans := make([]PlanRecord, 0)
	byKey := map[string]int{}

	for rows.Next() {
		var p PlanRecord
		if err := rows.Scan(&p.Project, &p.PlanID, &p.Title, &p.Path, &p.Health, &p.PlanHash, &p.TotalCount, &p.DoneCount); err != nil {
			return nil, fmt.Errorf("duckindex: scan plan: %w", err)
		}

		byKey[p.Project+"/"+p.PlanID] = len(plans)
		plans = append(plans, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: iterate plans: %w", err)
	}

	itemRows, err := idx.db.QueryContext(ctx,
		`SELECT project, plan_id, ord, spec_id, title, note, status, step, column_name, terminal, tasks_total, tasks_done
		 FROM plan_items WHERE (? = '' OR project = ?) ORDER BY project ASC, plan_id ASC, ord ASC`,
		project, project,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query plan_items: %w", err)
	}
	defer func() { _ = itemRows.Close() }()

	for itemRows.Next() {
		var it PlanItemRecord
		if err := itemRows.Scan(
			&it.Project, &it.PlanID, &it.Ord, &it.SpecID, &it.Title, &it.Note,
			&it.Status, &it.Step, &it.Column, &it.Terminal, &it.TasksTotal, &it.TasksDone,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan plan_item: %w", err)
		}

		if i, ok := byKey[it.Project+"/"+it.PlanID]; ok {
			plans[i].Items = append(plans[i].Items, it)
		}
	}

	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: iterate plan_items: %w", err)
	}

	return plans, nil
}

// MissionQuery filters rows returned by QueryMissions.
type MissionQuery struct {
	Project string
	Status  string
	Limit   int
}

const missionSelectQuery = `SELECT mission_id, project, spec_id, workflow, stage, profile, model, effort,
	prompt, runtime_kind, status, idempotency_key, handle_json, exit_code, reason,
	skill_items_json, created_at, updated_at, finished_at, activity_state, activity_tool, activity_since
FROM missions
WHERE (? = '' OR project = ?)
AND (
	? = ''
	OR (? = 'active' AND status IN ` + sqlActiveMissionStatuses + `)
	OR status = ?
)
ORDER BY created_at DESC, mission_id DESC
LIMIT ?`

// QueryMissions returns tracked mission rows from DuckDB sorted newest first.
func (idx *Index) QueryMissions(ctx context.Context, q MissionQuery) ([]api.MissionView, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}

	if limit > 200 {
		limit = 200
	}

	rows, err := idx.db.QueryContext(ctx, missionSelectQuery,
		q.Project, q.Project,
		q.Status, q.Status, q.Status,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query missions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanMissionRows(rows)
}

// parseTimePtr reads a stored RFC 3339 time; empty or bad text is nil.
func parseTimePtr(s string) *time.Time {
	if s == "" {
		return nil
	}

	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}

	return &t
}

func scanMissionRows(rows *sql.Rows) ([]api.MissionView, error) {
	out := make([]api.MissionView, 0)

	for rows.Next() {
		var (
			m                                   api.MissionView
			handleJSON, skillsJSON              string
			exitCode                            sql.NullInt64
			createdStr, updatedStr, finishedStr string
			activitySinceStr                    string
		)

		if err := rows.Scan(
			&m.MissionID, &m.Project, &m.SpecID, &m.Workflow, &m.Stage, &m.Profile, &m.Model, &m.Effort,
			&m.Prompt, &m.RuntimeKind, &m.Status, &m.IdempotencyKey, &handleJSON, &exitCode, &m.Reason,
			&skillsJSON, &createdStr, &updatedStr, &finishedStr, &m.ActivityState, &m.ActivityTool, &activitySinceStr,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan mission: %w", err)
		}

		if handleJSON != "" && handleJSON != "{}" {
			_ = json.Unmarshal([]byte(handleJSON), &m.Handle)
		}

		if skillsJSON != "" && skillsJSON != "[]" {
			_ = json.Unmarshal([]byte(skillsJSON), &m.SkillItems)
		}

		if exitCode.Valid {
			c := int(exitCode.Int64)
			m.ExitCode = &c
		}

		if t := parseTimePtr(createdStr); t != nil {
			m.CreatedAt = *t
		}

		if t := parseTimePtr(updatedStr); t != nil {
			m.UpdatedAt = *t
		}

		m.FinishedAt = parseTimePtr(finishedStr)
		m.ActivitySince = parseTimePtr(activitySinceStr)

		out = append(out, m)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: iterate missions: %w", err)
	}

	return out, nil
}
