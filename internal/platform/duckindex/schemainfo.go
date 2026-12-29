package duckindex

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
)

// SchemaFingerprint is the sha256 of the DDL the code applies to an empty index (INK-52 Q7 = A):
// it changes whenever a table or a column does, and there is no version number to forget.
func SchemaFingerprint() string { return fingerprintOf(indexTables) }

func fingerprintOf(tables []tableSpec) string {
	h := sha256.New()

	for _, t := range tables {
		h.Write([]byte(t.ddl))
		h.Write([]byte{0})
	}

	return hex.EncodeToString(h.Sum(nil))
}

// SchemaSQL is the DDL of a clean index, the text a backup stores as schema.sql.
func SchemaSQL() string { return buildSchemaSQL() }

// IndexTableNames lists the tables of the index in creation order.
func IndexTableNames() []string {
	names := make([]string, 0, len(indexTables))
	for _, t := range indexTables {
		names = append(names, t.name)
	}

	return names
}

var (
	expectedOnce sync.Once
	expectedCols map[string][]api.DBColumn
	errExpected  error
)

// expectedSchema applies the DDL to a throwaway in-memory database and reads back what DuckDB made
// of it, so the expectation uses DuckDB's own type names and never a hand-kept list.
func expectedSchema(ctx context.Context) (map[string][]api.DBColumn, error) {
	expectedOnce.Do(func() {
		db, err := sql.Open("duckdb", "")
		if err != nil {
			errExpected = fmt.Errorf("duckindex: expected schema: %w", err)

			return
		}

		defer func() { _ = db.Close() }()

		db.SetMaxOpenConns(1)

		if _, err := db.ExecContext(ctx, buildSchemaSQL()); err != nil {
			errExpected = fmt.Errorf("duckindex: expected schema: %w", err)

			return
		}

		expectedCols, errExpected = readColumns(ctx, db)
	})

	return expectedCols, errExpected
}

func readColumns(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
},
) (map[string][]api.DBColumn, error) {
	rows, err := q.QueryContext(ctx, `SELECT table_name, column_name, data_type FROM information_schema.columns
		WHERE table_schema = 'main' ORDER BY table_name, ordinal_position`)
	if err != nil {
		return nil, fmt.Errorf("duckindex: read columns: %w", err)
	}

	defer func() { _ = rows.Close() }()

	out := map[string][]api.DBColumn{}

	for rows.Next() {
		var table string

		var col api.DBColumn
		if err := rows.Scan(&table, &col.Name, &col.Type); err != nil {
			return nil, fmt.Errorf("duckindex: scan columns: %w", err)
		}

		out[table] = append(out[table], col)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("duckindex: read columns: %w", err)
	}

	return out, nil
}

// SchemaInfo describes the live index: the fingerprint of the code's DDL, and each of the code's
// tables with the columns the database has and its row count. A table the code defines but the
// database lacks is listed with no columns.
func (idx *Index) SchemaInfo(ctx context.Context) (api.DBSchema, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.DBSchema{}, ErrClosed
	}

	return schemaInfoLocked(ctx, idx.db)
}

func schemaInfoLocked(ctx context.Context, db *sql.DB) (api.DBSchema, error) {
	cols, err := readColumns(ctx, db)
	if err != nil {
		return api.DBSchema{}, err
	}

	out := api.DBSchema{Fingerprint: SchemaFingerprint(), Tables: make([]api.DBTable, 0, len(indexTables))}

	for _, spec := range indexTables {
		t := api.DBTable{Name: spec.name, Columns: cols[spec.name]}
		if t.Columns == nil {
			t.Columns = []api.DBColumn{}
		} else if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+spec.name).Scan(&t.Rows); err != nil {
			return api.DBSchema{}, fmt.Errorf("duckindex: count %s: %w", spec.name, err)
		}

		out.Tables = append(out.Tables, t)
	}

	return out, nil
}

// VerifySchema compares the live index with what the code's DDL creates and names every
// difference: a missing table, a missing or extra column, a changed type. Tables the code does not
// define are not drift (derived mirrors may add their own).
func (idx *Index) VerifySchema(ctx context.Context) (api.DBSchemaVerify, error) {
	want, err := expectedSchema(ctx)
	if err != nil {
		return api.DBSchemaVerify{}, err
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.DBSchemaVerify{}, ErrClosed
	}

	have, err := readColumns(ctx, idx.db)
	if err != nil {
		return api.DBSchemaVerify{}, err
	}

	problems := diffSchema(want, have)

	return api.DBSchemaVerify{Fingerprint: SchemaFingerprint(), Clean: len(problems) == 0, Problems: problems}, nil
}

func diffSchema(want, have map[string][]api.DBColumn) []api.DBDriftProblem {
	var problems []api.DBDriftProblem

	for _, spec := range indexTables {
		wantCols := want[spec.name]

		haveCols, ok := have[spec.name]
		if !ok {
			problems = append(problems, api.DBDriftProblem{Kind: "missing_table", Table: spec.name})

			continue
		}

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
				problems = append(problems, api.DBDriftProblem{Kind: "missing_column", Table: spec.name, Column: c.Name})
			case !strings.EqualFold(typ, c.Type):
				problems = append(problems, api.DBDriftProblem{Kind: "changed_type", Table: spec.name, Column: c.Name, Detail: typ + " instead of " + c.Type})
			}
		}

		for _, c := range haveCols {
			if !slices.Contains(wantNames, c.Name) {
				problems = append(problems, api.DBDriftProblem{Kind: "extra_column", Table: spec.name, Column: c.Name})
			}
		}
	}

	return problems
}
