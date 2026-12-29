package indexbackup_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/duckindex/indexbackup"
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

	info, err := indexbackup.Info(ctx, idx)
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

	if info.Fingerprint != indexbackup.SchemaFingerprint() || len(info.Fingerprint) != 64 {
		t.Fatalf("fingerprint %q", info.Fingerprint)
	}

	v, err := indexbackup.Verify(ctx, idx)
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
		if err := exec(ctx, idx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	v, err := indexbackup.Verify(ctx, idx)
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

	info, err := indexbackup.Info(ctx, idx)
	if err != nil {
		t.Fatal(err)
	}

	for _, tb := range info.Tables {
		if tb.Name == "plan_items" && len(tb.Columns) != 0 {
			t.Fatalf("a dropped table is listed with columns: %+v", tb)
		}
	}
}

func TestSchemaFingerprint_IsStableAndHexSha256(t *testing.T) {
	t.Parallel()

	first := indexbackup.SchemaFingerprint()
	if second := indexbackup.SchemaFingerprint(); first != second || len(first) != 64 {
		t.Fatalf("%q", first)
	}

	if indexbackup.FingerprintOf(duckindex.SchemaSQL()+"\n-- one more column") == first {
		t.Fatal("the fingerprint did not change when the DDL did")
	}
}

func exec(ctx context.Context, idx *duckindex.Index, query string) error {
	return idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		_, err := db.ExecContext(ctx, query)

		return err
	})
}

func TestBackupMirror_ReplaceAndRead(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx, _ := openClean(t)

	targets := []api.BackupTargetRow{{Kind: "local", Enabled: true, KeepSets: 7, SettingsJSON: `{"path":"/b"}`}, {Kind: "s3", KeepSets: 30, SettingsJSON: `{"access_key":"secret:env:K"}`}}
	runs := []api.BackupRunRow{
		{RunID: "r1", SetID: "s1", StartedAt: "2026-12-29T10:00:00Z", FinishedAt: "2026-12-29T10:01:00Z", OK: true, ResultsJSON: "[]"},
		{RunID: "r2", SetID: "s2", StartedAt: "2026-12-30T10:00:00Z", Error: "boom", ResultsJSON: "[]"},
	}

	for range 2 { // replacing twice must not duplicate rows
		if err := indexbackup.ReplaceMirror(ctx, idx, targets, runs); err != nil {
			t.Fatal(err)
		}
	}

	gotT, gotR, err := indexbackup.ReadMirror(ctx, idx)
	if err != nil || len(gotT) != 2 || len(gotR) != 2 || gotR[0].RunID != "r2" || gotT[1].KeepSets != 30 {
		t.Fatalf("%+v %+v %v", gotT, gotR, err)
	}

	if err := indexbackup.ReplaceMirror(ctx, idx, nil, nil); err != nil {
		t.Fatal(err)
	}

	if gotT, gotR, _ = indexbackup.ReadMirror(ctx, idx); len(gotT) != 0 || len(gotR) != 0 {
		t.Fatal("the mirror was not emptied")
	}
}

func TestExportParquet_WritesEveryCodeTableAndCountsMatch(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx, _ := openClean(t)

	if err := exec(ctx, idx, "INSERT INTO projects VALUES ('p','P','/p','docs/specs','rex','go','[]','2026-12-29')"); err != nil {
		t.Fatal(err)
	}

	// a derived mirror table must not be exported: it is not part of the code's DDL
	if err := indexbackup.ReplaceMirror(ctx, idx, []api.BackupTargetRow{{Kind: "local", SettingsJSON: "{}"}}, nil); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	exp, err := indexbackup.ExportParquet(ctx, idx, dir)
	if err != nil {
		t.Fatal(err)
	}

	files, _ := filepath.Glob(filepath.Join(dir, "*.parquet"))
	if len(files) != len(duckindex.IndexTableNames()) || exp.DuckDBVersion == "" {
		t.Fatalf("%d files, version %q", len(files), exp.DuckDBVersion)
	}

	for _, f := range files {
		if strings.Contains(f, "backup_") {
			t.Errorf("a mirror table was exported: %s", f)
		}
	}

	var projectRows int64

	for _, tb := range exp.Schema.Tables {
		if tb.Name == "projects" {
			projectRows = tb.Rows
		}
	}

	if projectRows != 1 {
		t.Fatalf("row count %d", projectRows)
	}

	// the file is real Parquet DuckDB can read back
	var n int
	if err := idx.WithDB(ctx, func(ctx context.Context, db *sql.DB) error {
		return db.QueryRowContext(ctx, "SELECT count(*) FROM read_parquet('"+filepath.Join(dir, "projects.parquet")+"')").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("read back %d %v", n, err)
	}
}

//nolint:paralleltest // resets the package-level expected-schema cache before running
func TestVerify_CancelledFirstCallDoesNotPoisonLaterCalls(t *testing.T) {
	indexbackup.ResetExpectedSchemaForTest()

	idx, _ := openClean(t)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := indexbackup.Verify(cancelled, idx); err == nil {
		t.Fatal("Verify with cancelled context unexpectedly succeeded")
	}

	v, err := indexbackup.Verify(context.Background(), idx)
	if err != nil || !v.Clean || len(v.Problems) != 0 {
		t.Fatalf("subsequent Verify after cancelled call failed: v=%+v err=%v", v, err)
	}
}
