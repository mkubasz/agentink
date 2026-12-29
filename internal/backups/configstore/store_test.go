package configstore_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/backups/configstore"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/duckindex/indexbackup"
)

//nolint:gosec // a settings file of secret references, not credentials
const goodYAML = `
version: 1
targets:
  local: { enabled: true, path: /var/backups/agentink, retention: { keep: 5 } }
  sftp:
    enabled: true
    host: nas.lan
    port: 22
    user: backup
    dir: /volume1/agentink
    auth: { password: "secret:pm:nas/password" }
    host_key: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
  s3:
    enabled: false
    bucket: agentink
    region: eu-1
    access_key: "secret:env:BACKUP_S3_KEY"
    secret_key: "secret:file:/run/secrets/s3-secret"
schedule: { enabled: true, at: "03:00" }
encryption: { key: "secret:pm:agentink-backup/password", key_id: main-2026 }
`

func write(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "instance", "backup.yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}

	return p
}

func TestLoad_ReadsTheFileAndFillsDefaults(t *testing.T) {
	t.Parallel()

	s, err := configstore.New(write(t, goodYAML, 0o600)).Load()
	if err != nil {
		t.Fatal(err)
	}

	if got := s.Enabled(); len(got) != 2 || got[0] != domain.KindLocal || got[1] != domain.KindSFTP {
		t.Fatalf("enabled %v", got)
	}

	if s.Targets.Local.Retention.Keep != 5 || s.Targets.SFTP.Retention.Keep != domain.DefaultKeep {
		t.Fatalf("retention %+v %+v", s.Targets.Local.Retention, s.Targets.SFTP.Retention)
	}

	if s.Encryption.KeyID != "main-2026" || s.Encryption.Key != "secret:pm:agentink-backup/password" || !s.Schedule.Enabled {
		t.Fatalf("%+v", s)
	}
}

func TestLoad_RefusesLoudly(t *testing.T) {
	t.Parallel()

	const literal = "hunter2-LITERAL"

	cases := map[string]struct {
		yaml string
		mode os.FileMode
		want error
	}{
		"no file mode 0644":     {goodYAML, 0o644, configstore.ErrInsecureMode},
		"world readable 0604":   {goodYAML, 0o604, configstore.ErrInsecureMode},
		"no encryption":         {"targets: { local: { enabled: true } }\n", 0o600, configstore.ErrInvalid},
		"encryption off switch": {"targets: { local: { enabled: true } }\nencryption: { enabled: false, key: \"secret:env:K\", key_id: a }\n", 0o600, configstore.ErrInvalid},
		"literal password":      {"targets: { sftp: { enabled: true, auth: { password: " + literal + " } } }\nencryption: { key: \"secret:env:K\", key_id: a }\n", 0o600, configstore.ErrInvalid},
		"unknown field":         {"surprise: 1\ntargets: {}\nencryption: { key: \"secret:env:K\", key_id: a }\n", 0o600, configstore.ErrInvalid},
		"not yaml":              {"targets: [unclosed\n", 0o600, configstore.ErrInvalid},
		"sftp without host key": {"targets: { sftp: { enabled: true, host: h, user: u, dir: /d, auth: { password: \"secret:env:P\" } } }\nencryption: { key: \"secret:env:K\", key_id: a }\n", 0o600, domain.ErrInvalidSettings},
	}

	for name, tc := range cases {
		_, err := configstore.New(write(t, tc.yaml, tc.mode)).Load()
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)

			continue
		}

		if strings.Contains(err.Error(), literal) {
			t.Errorf("%s: the error repeats the literal credential: %v", name, err)
		}
	}

	if _, err := configstore.New(filepath.Join(t.TempDir(), "none.yaml")).Load(); !errors.Is(err, configstore.ErrNotConfigured) {
		t.Fatalf("missing file: %v", err)
	}
}

func TestSave_WritesA0600FileThatLoadsBack(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "instance", "backup.yaml")
	st := configstore.New(path)

	in := domain.Settings{
		Targets:    domain.Targets{Local: domain.LocalSettings{Enabled: true, Path: "/b"}},
		Encryption: domain.Encryption{Key: "secret:env:BACKUP_KEY", KeyID: "main"},
	}

	if err := st.Save(in); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", info.Mode(), err)
	}

	out, err := st.Load()
	if err != nil || out.Targets.Local.Path != "/b" || out.Encryption.KeyID != "main" || out.Version != 1 {
		t.Fatalf("%+v %v", out, err)
	}

	// no key, no file: there is no plain mode
	bad := in
	bad.Encryption = domain.Encryption{}

	other := filepath.Join(t.TempDir(), "x.yaml")
	if err := configstore.New(other).Save(bad); !errors.Is(err, domain.ErrInvalidSettings) {
		t.Fatalf("a set with no key was saved: %v", err)
	}

	if _, err := os.Stat(other); err == nil {
		t.Fatal("an invalid settings file was written")
	}
}

func TestHistory_AppendLoadSkipsATornLine(t *testing.T) {
	t.Parallel()

	p := filepath.Join(t.TempDir(), "instance", "backup-history.jsonl")
	h := configstore.NewHistory(p)

	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	for _, rec := range []domain.RunRecord{
		{RunID: "r1", SetID: "20261229T100000Z-000001", StartedAt: at, FinishedAt: at.Add(time.Minute), Results: []domain.TargetResult{{Target: domain.KindLocal, OK: true, Bytes: 9}}},
		{RunID: "r2", StartedAt: at.Add(time.Hour), FinishedAt: at.Add(time.Hour), Error: "no key"},
	} {
		if err := h.Append(rec); err != nil {
			t.Fatal(err)
		}
	}

	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // a temp file of this test
	_, _ = f.WriteString(`{"run_id":"r3","set_`)           // a torn write
	_ = f.Close()

	recs, skipped, err := h.Load()
	if err != nil || len(recs) != 2 || skipped != 1 || !recs[0].OK() || recs[1].OK() {
		t.Fatalf("%+v skipped %d %v", recs, skipped, err)
	}

	if info, _ := os.Stat(p); info.Mode().Perm() != 0o600 {
		t.Fatalf("history mode %v", info.Mode())
	}
}

func TestMirror_RebuildHoldsReferencesNeverValues(t *testing.T) {
	t.Setenv("BACKUP_S3_KEY", "AKIA-the-resolved-value") // a resolved value that exists in the process

	ctx := context.Background()

	idx, err := duckindex.Open(ctx, filepath.Join(t.TempDir(), "index.duckdb"), nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = idx.Close() }()

	settings, err := configstore.New(write(t, goodYAML, 0o600)).Load()
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	hist := []domain.RunRecord{{RunID: "r1", SetID: "20261229T100000Z-000001", StartedAt: at, FinishedAt: at, Results: []domain.TargetResult{{Target: domain.KindLocal, OK: true}}}}

	for range 2 {
		if err := configstore.Rebuild(ctx, indexbackup.IndexMirror{Idx: idx}, settings, hist); err != nil {
			t.Fatal(err)
		}
	}

	targets, runs, err := indexbackup.ReadMirror(ctx, idx)
	if err != nil || len(targets) != 3 || len(runs) != 1 || !runs[0].OK {
		t.Fatalf("%+v %+v %v", targets, runs, err)
	}

	var dump strings.Builder

	for _, r := range targets {
		dump.WriteString(r.SettingsJSON)
	}

	for _, want := range []string{"secret:pm:nas/password", "secret:env:BACKUP_S3_KEY"} {
		if !strings.Contains(dump.String(), want) {
			t.Errorf("the mirror lost the reference %s: %s", want, dump.String())
		}
	}

	if strings.Contains(dump.String(), "AKIA-the-resolved-value") {
		t.Fatal("a resolved value reached the mirror")
	}
}
