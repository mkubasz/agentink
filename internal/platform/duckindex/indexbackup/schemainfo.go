// Package indexbackup holds what INK-52 needs to know about the hub's DuckDB index without
// growing package duckindex: the schema fingerprint and description, the drift check against the
// DDL of the code, and the derived backup mirror tables. It reaches the index only through
// duckindex.Index.WithDB.
package indexbackup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"

	// The in-memory database of the expected schema uses the same driver as the index.
	_ "github.com/duckdb/duckdb-go/v2"
)

// SchemaFingerprint is the sha256 of the DDL the code applies to an empty index (INK-52 Q7 = A):
// it changes whenever a table or a column does, and there is no version number to forget.
func SchemaFingerprint() string { return fingerprintOf(duckindex.SchemaSQL()) }

func fingerprintOf(ddl string) string {
	sum := sha256.Sum256([]byte(ddl))

	return hex.EncodeToString(sum[:])
}

var (
	expectedMu   sync.Mutex
	expectedCols map[string][]api.DBColumn
)

// expectedSchema applies the DDL to a throwaway in-memory database and reads back what DuckDB made
// of it, so the expectation uses DuckDB's own type names and never a hand-kept list. Only a
// successful result is cached so a transient caller cancellation never poisons subsequent calls.
func expectedSchema(ctx context.Context) (map[string][]api.DBColumn, error) {
	expectedMu.Lock()
	if expectedCols != nil {
		cols := expectedCols
		expectedMu.Unlock()

		return cols, nil
	}
	expectedMu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("indexbackup: expected schema: %w", err)
	}

	db, err := sql.Open("duckdb", "")
	if err != nil {
		return nil, fmt.Errorf("indexbackup: expected schema: %w", err)
	}

	defer func() { _ = db.Close() }()

	db.SetMaxOpenConns(1)

	if _, err := db.ExecContext(ctx, duckindex.SchemaSQL()); err != nil {
		return nil, fmt.Errorf("indexbackup: expected schema: %w", err)
	}

	cols, err := readColumns(ctx, db)
	if err != nil {
		return nil, err
	}

	expectedMu.Lock()
	if expectedCols == nil {
		expectedCols = cols
	} else {
		cols = expectedCols
	}
	expectedMu.Unlock()

	return cols, nil
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readColumns(ctx context.Context, q querier) (map[string][]api.DBColumn, error) {
	rows, err := q.QueryContext(ctx, `SELECT table_name, column_name, data_type FROM information_schema.columns
		WHERE table_schema = 'main' ORDER BY table_name, ordinal_position`)
	if err != nil {
		return nil, fmt.Errorf("indexbackup: read columns: %w", err)
	}

	defer func() { _ = rows.Close() }()

	out := map[string][]api.DBColumn{}

	for rows.Next() {
		var table string

		var col api.DBColumn
		if err := rows.Scan(&table, &col.Name, &col.Type); err != nil {
			return nil, fmt.Errorf("indexbackup: scan columns: %w", err)
		}

		out[table] = append(out[table], col)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("indexbackup: read columns: %w", err)
	}

	return out, nil
}

// Info describes the live index: the fingerprint of the code's DDL, and each of the code's tables
// with the columns the database has and its row count. A table the code defines but the database
// lacks is listed with no columns.
func Info(ctx context.Context, idx *duckindex.Index) (api.DBSchema, error) {
	var out api.DBSchema

	err := idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		var err error

		out, err = infoOf(ctx, db)

		return err
	})

	return out, err
}

func infoOf(ctx context.Context, db *sql.DB) (api.DBSchema, error) {
	cols, err := readColumns(ctx, db)
	if err != nil {
		return api.DBSchema{}, err
	}

	names := duckindex.IndexTableNames()
	out := api.DBSchema{Fingerprint: SchemaFingerprint(), Tables: make([]api.DBTable, 0, len(names))}

	for _, name := range names {
		t := api.DBTable{Name: name, Columns: cols[name]}
		if t.Columns == nil {
			t.Columns = []api.DBColumn{}
		} else if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+name).Scan(&t.Rows); err != nil {
			return api.DBSchema{}, fmt.Errorf("indexbackup: count %s: %w", name, err)
		}

		out.Tables = append(out.Tables, t)
	}

	return out, nil
}

// Verify compares the live index with what the code's DDL creates and names every difference: a
// missing table, a missing or extra column, a changed type. Tables the code does not define are
// not drift (the backup mirror adds its own).
func Verify(ctx context.Context, idx *duckindex.Index) (api.DBSchemaVerify, error) {
	want, err := expectedSchema(ctx)
	if err != nil {
		return api.DBSchemaVerify{}, err
	}

	var have map[string][]api.DBColumn

	err = idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		var err error

		have, err = readColumns(ctx, db)

		return err
	})
	if err != nil {
		return api.DBSchemaVerify{}, err
	}

	problems := diffSchema(want, have)

	return api.DBSchemaVerify{Fingerprint: SchemaFingerprint(), Clean: len(problems) == 0, Problems: problems}, nil
}

func diffSchema(want, have map[string][]api.DBColumn) []api.DBDriftProblem {
	var problems []api.DBDriftProblem

	for _, name := range duckindex.IndexTableNames() {
		haveCols, ok := have[name]
		if !ok {
			problems = append(problems, api.DBDriftProblem{Kind: "missing_table", Table: name})

			continue
		}

		problems = append(problems, diffColumns(name, want[name], haveCols)...)
	}

	return problems
}

func diffColumns(table string, wantCols, haveCols []api.DBColumn) []api.DBDriftProblem {
	var problems []api.DBDriftProblem

	haveByName := make(map[string]string, len(haveCols))
	for _, c := range haveCols {
		haveByName[c.Name] = c.Type
	}

	wantNames := make([]string, 0, len(wantCols))

	for _, c := range wantCols {
		wantNames = append(wantNames, c.Name)

		typ, present := haveByName[c.Name]

		switch {
		case !present:
			problems = append(problems, api.DBDriftProblem{Kind: "missing_column", Table: table, Column: c.Name})
		case !strings.EqualFold(typ, c.Type):
			problems = append(problems, api.DBDriftProblem{Kind: "changed_type", Table: table, Column: c.Name, Detail: typ + " instead of " + c.Type})
		}
	}

	for _, c := range haveCols {
		if !slices.Contains(wantNames, c.Name) {
			problems = append(problems, api.DBDriftProblem{Kind: "extra_column", Table: table, Column: c.Name})
		}
	}

	return problems
}
