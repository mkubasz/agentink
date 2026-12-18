package duckindex

import (
	"context"
	"encoding/json"
	"fmt"
)

// InboxQuery filters rows returned by QueryInbox.
type InboxQuery struct {
	Project   string
	Status    string
	SpecID    string
	MissionID string
	RoundID   string
	PlanID    string
	Area      string
	Tag       string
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
	Health     string
	PlanHash   string
	TotalCount int
	DoneCount  int
	Items      []PlanItemRecord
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
			`INSERT OR REPLACE INTO plans (project, plan_id, title, path, health, plan_hash, total_count, done_count)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			p.Project, p.PlanID, p.Title, p.Path, p.Health, p.PlanHash, p.TotalCount, p.DoneCount,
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
