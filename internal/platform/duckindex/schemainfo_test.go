package duckindex_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

func openClean(t *testing.T) (*duckindex.Index, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "index.duckdb")

	idx, err := duckindex.Open(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = idx.Close() })

	return idx, path
}

func TestSchemaInfo_CleanFileHasExactlyTheDDL(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx, _ := openClean(t)

	info, err := idx.SchemaInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}

	names := duckindex.IndexTableNames()
	if len(info.Tables) != len(names) || len(names) < 16 {
		t.Fatalf("tables %d, names %d", len(info.Tables), len(names))
	}

	for i, tb := range info.Tables {
		if tb.Name != names[i] || len(tb.Columns) == 0 || tb.Rows != 0 {
			t.Fatalf("table %d: %+v", i, tb)
		}
	}

	if info.Fingerprint != duckindex.SchemaFingerprint() || len(info.Fingerprint) != 64 {
		t.Fatalf("fingerprint %q", info.Fingerprint)
	}

	v, err := idx.VerifySchema(ctx)
	if err != nil || !v.Clean || len(v.Problems) != 0 {
		t.Fatalf("a clean file must verify clean: %+v %v", v, err)
	}
}

func TestSchemaSQL_HoldsTheDDL(t *testing.T) {
	t.Parallel()

	if !strings.Contains(duckindex.SchemaSQL(), "CREATE TABLE IF NOT EXISTS projects") {
		t.Fatal("SchemaSQL does not hold the DDL")
	}
}

func TestVerifySchema_ReportsDriftByName(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx, _ := openClean(t)

	for _, stmt := range []string{
		"ALTER TABLE plans DROP COLUMN health",
		"DROP TABLE plan_items",
		"ALTER TABLE specs ADD COLUMN surprise TEXT",
	} {
		if err := duckindex.ExecForTest(ctx, idx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	v, err := idx.VerifySchema(ctx)
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}
	for _, p := range v.Problems {
		got[p.Kind+" "+p.Table+" "+p.Column] = true
	}

	for _, want := range []string{"missing_column plans health", "missing_table plan_items ", "extra_column specs surprise"} {
		if !got[want] {
			t.Errorf("drift %q not reported; got %v", want, v.Problems)
		}
	}

	if v.Clean {
		t.Fatal("a drifted index reported clean")
	}

	info, err := idx.SchemaInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, tb := range info.Tables {
		if tb.Name == "plan_items" && len(tb.Columns) != 0 {
			t.Fatalf("a dropped table is listed with columns: %+v", tb)
		}
	}
}

func TestSchemaFingerprint_ChangesWhenADDLDoes(t *testing.T) {
	t.Parallel()

	if a, b := duckindex.SchemaFingerprint(), duckindex.FingerprintWithExtraColumn(); a == b {
		t.Fatal("the fingerprint did not change when a column was added to a ddl")
	}

	first := duckindex.SchemaFingerprint()
	if second := duckindex.SchemaFingerprint(); first != second {
		t.Fatal("the fingerprint is not stable")
	}
}
