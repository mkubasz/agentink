package indexbackup

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// Export is what an index export wrote: the description and row counts at the instant of the
// export (taken under the same lock as the copy, so they match the files), and the DuckDB version.
type Export struct {
	Schema        api.DBSchema
	DuckDBVersion string
}

// FileName is the Parquet file of a table inside an export directory.
func FileName(table string) string { return table + ".parquet" }

// ExportParquet writes every table of the code's DDL to dir as <table>.parquet with a per-table
// COPY, after a CHECKPOINT, while holding the index's mutex (INK-52 spike: EXPORT DATABASE is
// avoided because it also writes the DuckPGQ internals and the table definitions of its own). The
// property graph is never exported; the open path recreates it. dir must exist.
func ExportParquet(ctx context.Context, idx *duckindex.Index, dir string) (Export, error) {
	var out Export

	err := idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		var err error

		out, err = exportLocked(ctx, db, dir)

		return err
	})

	return out, err
}

func exportLocked(ctx context.Context, db *sql.DB, dir string) (Export, error) {
	if _, err := db.ExecContext(ctx, "CHECKPOINT"); err != nil {
		return Export{}, fmt.Errorf("indexbackup: checkpoint: %w", err)
	}

	info, err := infoOf(ctx, db)
	if err != nil {
		return Export{}, err
	}

	for _, t := range info.Tables {
		if len(t.Columns) == 0 {
			return Export{}, fmt.Errorf("indexbackup: table %s is missing from the index", t.Name)
		}

		target := filepath.Join(dir, FileName(t.Name))
		if _, err := db.ExecContext(ctx, "COPY "+t.Name+" TO '"+sqlQuote(target)+"' (FORMAT PARQUET)"); err != nil {
			return Export{}, fmt.Errorf("indexbackup: export %s: %w", t.Name, err)
		}
	}

	var version string
	if err := db.QueryRowContext(ctx, "SELECT version()").Scan(&version); err != nil {
		return Export{}, fmt.Errorf("indexbackup: version: %w", err)
	}

	return Export{Schema: info, DuckDBVersion: version}, nil
}

func sqlQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }

// Exporter adapts an index to the exporter the backup snapshotter asks for.
type Exporter struct{ Idx *duckindex.Index }

// ExportIndex implements snapshot.IndexExporter.
func (e Exporter) ExportIndex(ctx context.Context, dir string) (Export, error) {
	return ExportParquet(ctx, e.Idx, dir)
}
