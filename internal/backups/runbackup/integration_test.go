package runbackup_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/backups/runbackup"
	"github.com/mkubasz/agentink/internal/backups/snapshot"
	"github.com/mkubasz/agentink/internal/backups/target/local"
	"github.com/mkubasz/agentink/internal/platform/ageseal"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/duckindex/indexbackup"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/secrets"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// realData builds a data directory with an instance part and one profile that has an open index.
func realData(t *testing.T) (string, tenancy.Scope, layout.Profile, *duckindex.Index) {
	t.Helper()

	ctx := context.Background()
	data := t.TempDir()
	inst := layout.NewInstance(data)

	for p, c := range map[string]string{inst.Steward(): "steward-state", inst.HubProject() + "/events.jsonl": "hub-events"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	scope := tenancy.Scope{User: "owner", Profile: "default"}

	prof, err := layout.NewProfile(data, scope)
	if err != nil {
		t.Fatal(err)
	}

	if err := prof.WriteRecord(prof.NewRecord("01ARZ3NDEKTSV4RRFFQ69G5FAV", "rome", time.Now())); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(prof.DecisionGraph(), []byte(`{"graph":true}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := duckindex.Open(ctx, prof.IndexDB(), nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = idx.Close() })

	return data, scope, prof, idx
}

// TestRun_RealSnapshotRealDuckDBRealLocalTarget runs the whole slice against a temporary data
// directory, a real index, the real age sealer and the real local directory target.
//
//nolint:gocyclo // one scenario read top to bottom
func TestRun_RealSnapshotRealDuckDBRealLocalTarget(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	data, scope, _, idx := realData(t)
	inst := layout.NewInstance(data)

	target, err := local.New(layout.BackupsDir(data), inst.Dir(), layout.UsersDir(data))
	if err != nil {
		t.Fatal(err)
	}

	clock := &backuptest.FixedClock{T: t0}
	settings := domain.Settings{
		Targets:    domain.Targets{Local: domain.LocalSettings{Enabled: true}},
		Encryption: domain.Encryption{Key: "secret:env:BACKUP_KEY", KeyID: "main"},
	}.WithDefaults()

	h := runbackup.New(runbackup.Deps{
		Settings: func() (domain.Settings, error) { return settings, settings.Validate() },
		Secrets:  secrets.EnvResolver{Lookup: func(string) (string, bool) { return passphrase, true }},
		NewSealer: func(key []byte) (domain.Sealer, error) {
			return ageseal.NewSealer(key, ageseal.Options{WorkFactor: 10})
		},
		Targets: func(context.Context, domain.TargetKind, domain.Settings) (domain.Target, error) { return target, nil },
		Snapshotter: &snapshot.Snapshotter{DataDir: data, Profiles: func(context.Context) ([]snapshot.ProfileSource, error) {
			return []snapshot.ProfileSource{{Scope: scope, Index: indexbackup.Exporter{Idx: idx}}}, nil
		}},
		Clock: clock, IDs: runbackup.SystemIDs{}, StageDir: layout.BackupStageDir(data), HubVersion: "test",
	})

	res, err := h.Handle(ctx, runbackup.Command{})
	if err != nil || !res.OK() {
		t.Fatalf("%+v %v", res, err)
	}

	m, err := domain.ReadManifest(ctx, target, res.SetID)
	if err != nil {
		t.Fatal(err)
	}

	if err := domain.VerifyStored(ctx, target, m.ID, m.Parts); err != nil {
		t.Fatal(err)
	}

	paths := map[string]domain.Part{}
	for _, p := range m.Parts {
		paths[p.Path] = p
	}

	prefix := "users/owner/profiles/default/"
	for _, want := range []string{"instance/steward.json", "instance/projects/hub/events.jsonl", prefix + "decision-graph.jsonl", prefix + "profile.json", prefix + ".backup/schema.sql", prefix + ".backup/index/projects.parquet"} {
		if _, ok := paths[want]; !ok {
			t.Errorf("missing part %s", want)
		}
	}

	for p := range paths {
		if strings.Contains(p, "index.duckdb") || strings.Contains(p, "backups/") {
			t.Errorf("a derived or self-referencing file is in the set: %s", p)
		}
	}

	if len(m.Profiles) != 1 || m.Profiles[0].Index.Status != domain.IndexOK || len(m.Profiles[0].Index.Tables) != len(duckindex.IndexTableNames()) {
		t.Fatalf("profiles %+v", m.Profiles)
	}

	// decrypt the decision graph and a Parquet file: bytes match the manifest, Parquet has its magic
	opener, err := ageseal.OpenSet([]byte(passphrase), m.Cipher.WrappedKey)
	if err != nil {
		t.Fatal(err)
	}

	for path, check := range map[string]func([]byte) bool{
		prefix + "decision-graph.jsonl":           func(b []byte) bool { return string(b) == `{"graph":true}`+"\n" },
		prefix + ".backup/index/projects.parquet": func(b []byte) bool { return bytes.HasPrefix(b, []byte("PAR1")) && bytes.HasSuffix(b, []byte("PAR1")) },
	} {
		rc, err := target.Get(ctx, domain.ObjectKey(m.ID, paths[path]))
		if err != nil {
			t.Fatal(err)
		}

		plain, err := opener.Open(rc)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(plain)
		_ = rc.Close()

		if !check(body) || int64(len(body)) != paths[path].PlainSize {
			t.Errorf("%s: unexpected plain content (%d bytes)", path, len(body))
		}
	}

	// nothing of the run is left in the stage directory, and the mode of the set is private
	if left, _ := os.ReadDir(layout.BackupStageDir(data)); len(left) != 0 {
		t.Errorf("the stage directory still holds %d entries", len(left))
	}

	info, err := os.Stat(filepath.Join(layout.BackupsDir(data), string(m.ID), "manifest.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("manifest mode %v %v", info, err)
	}
}
