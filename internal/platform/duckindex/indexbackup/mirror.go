package indexbackup

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// mirrorDDL creates the two derived mirror tables. They are not part of the index DDL of the code
// (no fingerprint change, no export): the mirror creates them when it first writes (ADR 0051).
const mirrorDDL = `CREATE TABLE IF NOT EXISTS backup_targets (
	kind TEXT PRIMARY KEY,
	enabled BOOLEAN NOT NULL,
	keep_sets INTEGER NOT NULL,
	keep_days INTEGER NOT NULL,
	settings_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS backup_runs (
	run_id TEXT PRIMARY KEY,
	set_id TEXT NOT NULL,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL,
	ok BOOLEAN NOT NULL,
	error TEXT NOT NULL,
	results_json TEXT NOT NULL
);`

// ReplaceMirror rewrites backup_targets and backup_runs from the settings file and the run
// history (ADR 0051 decision 4). The tables are derived: the file is written first, this is
// called after, and nothing reads the mirror back as a source.
func ReplaceMirror(ctx context.Context, idx *duckindex.Index, targets []api.BackupTargetRow, runs []api.BackupRunRow) error {
	return idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error { return replaceMirror(ctx, db, targets, runs) })
}

func replaceMirror(ctx context.Context, db *sql.DB, targets []api.BackupTargetRow, runs []api.BackupRunRow) error {
	if _, err := db.ExecContext(ctx, mirrorDDL); err != nil {
		return fmt.Errorf("indexbackup: backup mirror: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("indexbackup: backup mirror: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{"DELETE FROM backup_targets", "DELETE FROM backup_runs"} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("indexbackup: backup mirror: %w", err)
		}
	}

	for _, t := range targets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO backup_targets (kind, enabled, keep_sets, keep_days, settings_json) VALUES (?, ?, ?, ?, ?)`,
			t.Kind, t.Enabled, t.KeepSets, t.KeepDays, t.SettingsJSON); err != nil {
			return fmt.Errorf("indexbackup: backup mirror target %s: %w", t.Kind, err)
		}
	}

	for _, r := range runs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO backup_runs (run_id, set_id, started_at, finished_at, ok, error, results_json) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (run_id) DO NOTHING`, r.RunID, r.SetID, r.StartedAt, r.FinishedAt, r.OK, r.Error, r.ResultsJSON); err != nil {
			return fmt.Errorf("indexbackup: backup mirror run %s: %w", r.RunID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("indexbackup: backup mirror: %w", err)
	}

	return nil
}

// ReadMirror reads the mirror back for the panel's queries.
func ReadMirror(ctx context.Context, idx *duckindex.Index) (targets []api.BackupTargetRow, runs []api.BackupRunRow, err error) {
	err = idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		targets, runs, err = readMirror(ctx, db)

		return err
	})

	return targets, runs, err
}

func readMirror(ctx context.Context, db *sql.DB) ([]api.BackupTargetRow, []api.BackupRunRow, error) {
	if _, err := db.ExecContext(ctx, mirrorDDL); err != nil {
		return nil, nil, fmt.Errorf("indexbackup: backup mirror: %w", err)
	}

	trows, err := db.QueryContext(ctx, `SELECT kind, enabled, keep_sets, keep_days, settings_json FROM backup_targets ORDER BY kind`)
	if err != nil {
		return nil, nil, fmt.Errorf("indexbackup: read backup targets: %w", err)
	}

	defer func() { _ = trows.Close() }()

	targets := []api.BackupTargetRow{}

	for trows.Next() {
		var t api.BackupTargetRow
		if err := trows.Scan(&t.Kind, &t.Enabled, &t.KeepSets, &t.KeepDays, &t.SettingsJSON); err != nil {
			return nil, nil, fmt.Errorf("indexbackup: scan backup target: %w", err)
		}

		targets = append(targets, t)
	}

	if err := trows.Err(); err != nil {
		return nil, nil, fmt.Errorf("indexbackup: read backup targets: %w", err)
	}

	rrows, err := db.QueryContext(ctx, `SELECT run_id, set_id, started_at, finished_at, ok, error, results_json FROM backup_runs ORDER BY started_at DESC, run_id DESC`)
	if err != nil {
		return nil, nil, fmt.Errorf("indexbackup: read backup runs: %w", err)
	}

	defer func() { _ = rrows.Close() }()

	runs := []api.BackupRunRow{}

	for rrows.Next() {
		var r api.BackupRunRow
		if err := rrows.Scan(&r.RunID, &r.SetID, &r.StartedAt, &r.FinishedAt, &r.OK, &r.Error, &r.ResultsJSON); err != nil {
			return nil, nil, fmt.Errorf("indexbackup: scan backup run: %w", err)
		}

		runs = append(runs, r)
	}

	return targets, runs, rrows.Err() //nolint:wrapcheck // the iteration error, unchanged
}

// IndexMirror adapts an index to the sink the backups' settings store writes to.
type IndexMirror struct{ Idx *duckindex.Index }

// ReplaceBackupMirror implements configstore.MirrorSink.
func (m IndexMirror) ReplaceBackupMirror(ctx context.Context, targets []api.BackupTargetRow, runs []api.BackupRunRow) error {
	return ReplaceMirror(ctx, m.Idx, targets, runs)
}
