package snapshot_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/backups/snapshot"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/duckindex/indexbackup"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func put(t *testing.T, p, content string, mode os.FileMode) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// fixture builds a data directory with an instance part and two profiles of one user.
func fixture(t *testing.T) string {
	t.Helper()

	data := t.TempDir()
	inst := layout.NewInstance(data)

	put(t, inst.Steward(), "steward", 0o600)
	put(t, inst.BackupSettings(), "targets: {}", 0o600)
	put(t, inst.HubProject()+"/events.jsonl", "hub events", 0o600)
	put(t, inst.Journal(), "journal", 0o600)
	put(t, inst.MigrateLock(), "", 0o600)
	put(t, inst.BackupHistory(), "history", 0o600)
	put(t, filepath.Join(inst.Dir(), ".tmp-123"), "tmp", 0o600)
	put(t, filepath.Join(inst.Dir(), "hooks", "Cargo.lock"), "the owner's nested lock file is data", 0o600)
	put(t, layout.BackupsDir(data)+"/older-set/manifest.json", "{}", 0o600) // outside instance/ and users/: never swept

	for _, name := range []string{"a", "b"} {
		p, err := layout.NewProfile(data, tenancy.Scope{User: "owner", Profile: name})
		if err != nil {
			t.Fatal(err)
		}

		if err := p.WriteRecord(p.NewRecord("01ARZ3NDEKTSV4RRFFQ69G5FA"+strings.ToUpper(name), "rome", time.Now())); err != nil {
			t.Fatal(err)
		}

		put(t, p.DecisionGraph(), "graph of "+name, 0o600)
		put(t, p.ProjectsDir()+"/proj/events.jsonl", "events of "+name, 0o600)
		put(t, p.IndexDB(), "disposable index", 0o600)
		put(t, p.IndexDB()+".wal", "wal", 0o600)
		put(t, filepath.Join(p.Dir(), snapshot.Reserved, "x"), "reserved", 0o600)
	}

	return data
}

func names(parts []domain.StagedPart) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, p.Path)
	}

	return out
}

//nolint:gocyclo // one scenario read top to bottom
func TestSnapshot_SweepsInstanceAndEveryProfileAndSkipsDerivedFiles(t *testing.T) {
	t.Parallel()

	data := fixture(t)
	s := &snapshot.Snapshotter{DataDir: data}

	snap, err := s.Snapshot(context.Background(), domain.SnapshotRequest{SetID: "20261229T101500Z-a1b2c3", StageDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = snap.Close() }()

	got := names(snap.Parts)

	for _, want := range []string{
		"instance/steward.json", "instance/backup.yaml", "instance/hooks/Cargo.lock", "instance/projects/hub/events.jsonl",
		"users/owner/profiles/a/decision-graph.jsonl", "users/owner/profiles/a/projects/proj/events.jsonl",
		"users/owner/profiles/b/decision-graph.jsonl", "users/owner/profiles/a/profile.json",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}

	for _, part := range got {
		for _, bad := range []string{"migration.json", "migrate.lock", "backup-history", ".tmp-", "index.duckdb", ".backup", "older-set", "manifest.json"} {
			if strings.Contains(part, bad) {
				t.Errorf("%s should not be in a set (%s)", part, bad)
			}
		}

		if !domain.SafePartPath(part) {
			t.Errorf("unsafe part path %s", part)
		}
	}

	if len(snap.Profiles) != 2 || snap.Profiles[0].Index.Status != domain.IndexMissing {
		t.Fatalf("profiles %+v", snap.Profiles)
	}

	// the reader gives the file's bytes, and the kind of the settings copy is recognised
	for _, p := range snap.Parts {
		if p.Path == "instance/backup.yaml" {
			rc, _ := p.Open()
			b, _ := io.ReadAll(rc)
			_ = rc.Close()

			if string(b) != "targets: {}" || p.Kind != domain.PartSettings || p.Mode != 0o600 {
				t.Fatalf("%q %v %v", b, p.Kind, p.Mode)
			}
		}
	}
}

func TestSnapshot_NeverFollowsALinkOutOfTheDataDirectory(t *testing.T) {
	t.Parallel()

	data := fixture(t)
	outside := filepath.Join(t.TempDir(), "outside-secret")
	put(t, outside, "do not copy", 0o600)

	if err := os.Symlink(outside, layout.NewInstance(data).Dir()+"/link-to-outside"); err != nil {
		t.Fatal(err)
	}

	snap, err := (&snapshot.Snapshotter{DataDir: data}).Snapshot(context.Background(), domain.SnapshotRequest{StageDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = snap.Close() }()

	for _, n := range names(snap.Parts) {
		if strings.Contains(n, "link-to-outside") {
			t.Fatalf("a symlink was swept: %s", n)
		}
	}
}

type failingExporter struct{}

func (failingExporter) ExportIndex(context.Context, string) (indexbackup.Export, error) {
	return indexbackup.Export{}, errors.New("disk full")
}

func openIndex(t *testing.T) *duckindex.Index {
	t.Helper()

	idx, err := duckindex.Open(context.Background(), filepath.Join(t.TempDir(), "i.duckdb"), nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = idx.Close() })

	return idx
}

//nolint:gocyclo // one scenario read top to bottom
func TestSnapshot_ExportsOpenIndexesAndAFailedExportKeepsTheRest(t *testing.T) {
	t.Parallel()

	data := fixture(t)
	good := openIndex(t)

	s := &snapshot.Snapshotter{DataDir: data, Profiles: func(context.Context) ([]snapshot.ProfileSource, error) {
		return []snapshot.ProfileSource{
			{Scope: tenancy.Scope{User: "owner", Profile: "a"}, Index: indexbackup.Exporter{Idx: good}},
			{Scope: tenancy.Scope{User: "owner", Profile: "b"}, Index: failingExporter{}},
		}, nil
	}}

	snap, err := s.Snapshot(context.Background(), domain.SnapshotRequest{StageDir: t.TempDir()})
	if err != nil {
		t.Fatalf("a failed export failed the snapshot: %v", err)
	}

	defer func() { _ = snap.Close() }()

	byProfile := map[string]domain.ProfileEntry{}
	for _, p := range snap.Profiles {
		byProfile[p.Profile] = p
	}

	a, b := byProfile["a"], byProfile["b"]
	if a.Index.Status != domain.IndexOK || len(a.Index.Tables) < 16 || len(a.Index.Fingerprint) != 64 {
		t.Fatalf("a: %+v", a.Index)
	}

	if b.Index.Status != domain.IndexFailed || !strings.Contains(b.Index.Note, "disk full") {
		t.Fatalf("b: %+v", b.Index)
	}

	parquet, schemaSQL := 0, 0

	for _, p := range snap.Parts {
		switch {
		case strings.HasPrefix(p.Path, "users/owner/profiles/a/.backup/index/") && strings.HasSuffix(p.Path, ".parquet"):
			parquet++
		case p.Path == "users/owner/profiles/a/.backup/schema.sql":
			schemaSQL++
		case strings.HasPrefix(p.Path, "users/owner/profiles/b/.backup/"):
			t.Errorf("a part of the failed export is in the set: %s", p.Path)
		}
	}

	if parquet != len(duckindex.IndexTableNames()) || schemaSQL != 1 || snap.DuckDBVersion == "" {
		t.Fatalf("parquet %d schema %d version %q", parquet, schemaSQL, snap.DuckDBVersion)
	}

	if err := snap.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestScanProfiles_OnlyDirectoriesWithAProfileJSON(t *testing.T) {
	t.Parallel()

	data := fixture(t)
	put(t, filepath.Join(layout.UsersDir(data), "owner", "profiles", "ghost", "stray.txt"), "no profile.json", 0o600)

	got, err := snapshot.ScanProfiles(data)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}
