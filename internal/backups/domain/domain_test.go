package domain_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/domain"
)

const testSet domain.SetID = "20261229T101500Z-a1b2c3"

var t0 = time.Date(2026, 12, 29, 10, 15, 0, 0, time.UTC)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestSetID(t *testing.T) {
	t.Parallel()

	id := domain.NewSetID(t0, [3]byte{0xa1, 0xb2, 0xc3})
	if id != testSet || !id.Time().Equal(t0) {
		t.Fatalf("id %q time %v", id, id.Time())
	}

	for _, bad := range []string{"", "x", "20261229T101500Z-a1b2c", "20261229T101500Z-A1B2C3", "../20261229T101500Z-a1b2c3"} {
		if _, err := domain.ParseSetID(bad); !errors.Is(err, domain.ErrBadSetID) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestScope_ProfileNeverCoversAnotherProfileOrTheInstance(t *testing.T) {
	t.Parallel()

	a, err := domain.ProfileScope("owner", "a")
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]bool{
		"users/owner/profiles/a/decision-graph.jsonl": true,
		"users/owner/profiles/a/x/y":                  true,
		"users/owner/profiles/a-b/x":                  false,
		"users/owner/profiles/b/x":                    false,
		"users/anna/profiles/a/x":                     false,
		"instance/steward.json":                       false,
		"users/owner/profiles/a":                      false,
	}

	for path, want := range cases {
		if got := a.Covers(path); got != want {
			t.Errorf("Covers(%q) = %v, want %v", path, got, want)
		}

		if !domain.WholeInstance().Covers(path) {
			t.Errorf("the whole instance must cover %q", path)
		}
	}

	if _, err := domain.ProfileScope("../x", "a"); !errors.Is(err, domain.ErrBadScope) {
		t.Fatal("a non-slug user was accepted")
	}

	back, err := domain.ParseScope(a.String())
	if err != nil || back != a {
		t.Fatalf("round trip: %v %v", back, err)
	}
}

func goodSettings() domain.Settings {
	return domain.Settings{
		Targets:    domain.Targets{Local: domain.LocalSettings{Enabled: true}},
		Encryption: domain.Encryption{Key: "secret:env:BACKUP_KEY", KeyID: "main"},
	}
}

// badSettings are mutations that must each make goodSettings invalid. The values are secret
// references and literals that look like credentials, on purpose.
//
//nolint:gosec // test fixtures, not credentials
func badSettings() map[string]func(*domain.Settings) {
	hostKey := "SHA256:" + strings.Repeat("A", 43)

	return map[string]func(*domain.Settings){
		"no key (no plain mode)": func(s *domain.Settings) { s.Encryption.Key = "" },
		"literal key":            func(s *domain.Settings) { s.Encryption.Key = "AGE-SECRET-KEY-1ABC" },
		"no key id":              func(s *domain.Settings) { s.Encryption.KeyID = "" },
		"sftp without pinned key": func(s *domain.Settings) {
			s.Targets.SFTP = domain.SFTPSettings{Enabled: true, Host: "h", User: "u", Dir: "/d", Auth: domain.SFTPAuth{Password: "secret:env:P"}}
		},
		"sftp literal password": func(s *domain.Settings) {
			s.Targets.SFTP = domain.SFTPSettings{Enabled: true, Host: "h", User: "u", Dir: "/d", HostKey: hostKey, Auth: domain.SFTPAuth{Password: "hunter2"}}
		},
		"sftp without credentials": func(s *domain.Settings) {
			s.Targets.SFTP = domain.SFTPSettings{Enabled: true, Host: "h", User: "u", Dir: "/d", HostKey: hostKey}
		},
		"s3 literal access key": func(s *domain.Settings) {
			s.Targets.S3 = domain.S3Settings{Enabled: true, Bucket: "b", Region: "r", AccessKey: "AKIA", SecretKey: "secret:env:S"}
		},
		"s3 plain http": func(s *domain.Settings) {
			s.Targets.S3 = domain.S3Settings{Enabled: true, Bucket: "b", Region: "r", Endpoint: "http://x", AccessKey: "secret:env:A", SecretKey: "secret:env:S"}
		},
		"schedule without time": func(s *domain.Settings) { s.Schedule = domain.Schedule{Enabled: true} },
		"negative retention":    func(s *domain.Settings) { s.Targets.Local.Retention.Keep = -1 },
	}
}

//nolint:gosec // fixtures hold secret references
func TestSettings_Validate(t *testing.T) {
	t.Parallel()

	if err := goodSettings().Validate(); err != nil {
		t.Fatal(err)
	}

	cases := badSettings()

	for name, mutate := range cases {
		s := goodSettings()
		mutate(&s)

		err := s.Validate()
		if !errors.Is(err, domain.ErrInvalidSettings) {
			t.Errorf("%s: accepted (%v)", name, err)

			continue
		}

		for _, secret := range []string{"hunter2", "AKIA", "AGE-SECRET-KEY-1ABC"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error repeats a value: %v", name, err)
			}
		}
	}

	full := goodSettings()
	hostKey := "SHA256:" + strings.Repeat("A", 43)
	full.Targets.SFTP = domain.SFTPSettings{Enabled: true, Host: "h", User: "u", Dir: "/d", HostKey: hostKey, Auth: domain.SFTPAuth{PrivateKey: "secret:file:/run/k"}}
	full.Targets.S3 = domain.S3Settings{Enabled: true, Bucket: "b", Region: "r", AccessKey: "secret:env:A", SecretKey: "secret:pm:s3/password"}

	if err := full.Validate(); err != nil {
		t.Fatal(err)
	}

	if got := full.WithDefaults().Enabled(); len(got) != 3 || full.WithDefaults().Targets.S3.Retention.Keep != domain.DefaultKeep {
		t.Fatalf("enabled %v keep %d", got, full.WithDefaults().Targets.S3.Retention.Keep)
	}
}

func TestSecretRef_Parse(t *testing.T) {
	t.Parallel()

	scheme, name, err := domain.SecretRef("secret:pm:nas/password").Parse()
	if err != nil || scheme != "pm" || name != "nas/password" {
		t.Fatalf("%q %q %v", scheme, name, err)
	}

	for _, bad := range []string{"", "env:X", "secret:vault:x", "secret:env:", "secret:env:a b"} {
		if domain.SecretRef(bad).Valid() {
			t.Errorf("%q accepted", bad)
		}
	}
}

func goodManifest() domain.Manifest {
	part := func(path string, kind domain.PartKind) domain.Part {
		return domain.Part{Path: path, Kind: kind, Size: 5, SHA256: sum([]byte(path)), PlainSize: 2, PlainSHA256: sum([]byte(path + "p"))}
	}

	return domain.Manifest{
		Format: 1, ID: testSet, CreatedAt: t0, HubVersion: "1", DuckDBVersion: "v1",
		Cipher: domain.Cipher{Name: "age", KeyID: "main"},
		Parts: []domain.Part{
			part("instance/steward.json", domain.PartFile),
			part("users/owner/profiles/a/decision-graph.jsonl", domain.PartFile),
			part("users/owner/profiles/b/decision-graph.jsonl", domain.PartFile),
		},
		Profiles: []domain.ProfileEntry{{User: "owner", Profile: "a", Index: domain.IndexInfo{Status: domain.IndexOK}}, {User: "owner", Profile: "b", Index: domain.IndexInfo{Status: domain.IndexMissing}}},
	}
}

func TestManifest_RoundTripAndScopes(t *testing.T) {
	t.Parallel()

	m := goodManifest()

	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}

	back, err := domain.DecodeManifest(raw)
	if err != nil || len(back.Parts) != 3 || back.Cipher.KeyID != "main" {
		t.Fatalf("%+v %v", back, err)
	}

	a, _ := domain.ProfileScope("owner", "a")
	if got := back.PartsFor(a); len(got) != 1 || got[0].Path != "users/owner/profiles/a/decision-graph.jsonl" {
		t.Fatalf("profile a parts: %+v", got)
	}

	if got := back.PartsFor(domain.WholeInstance()); len(got) != 3 {
		t.Fatalf("whole: %d", len(got))
	}

	ghost, _ := domain.ProfileScope("owner", "ghost")
	if back.HasProfile(ghost) || !back.HasProfile(a) {
		t.Fatal("HasProfile is wrong")
	}
}

func TestManifest_Refuses(t *testing.T) {
	t.Parallel()

	mutations := map[string]func(*domain.Manifest){
		"no cipher":      func(m *domain.Manifest) { m.Cipher = domain.Cipher{} },
		"plain cipher":   func(m *domain.Manifest) { m.Cipher.Name = "none" },
		"bad format":     func(m *domain.Manifest) { m.Format = 2 },
		"path escape":    func(m *domain.Manifest) { m.Parts[0].Path = "instance/../../etc/passwd" },
		"absolute path":  func(m *domain.Manifest) { m.Parts[0].Path = "/etc/passwd" },
		"outside prefix": func(m *domain.Manifest) { m.Parts[0].Path = "other/x" },
		"backslash":      func(m *domain.Manifest) { m.Parts[0].Path = `instance\x` },
		"dot element":    func(m *domain.Manifest) { m.Parts[0].Path = "instance/./x" },
		"duplicate":      func(m *domain.Manifest) { m.Parts[1].Path = m.Parts[0].Path },
		"bad checksum":   func(m *domain.Manifest) { m.Parts[0].SHA256 = "zz" },
		"no parts":       func(m *domain.Manifest) { m.Parts = nil },
		"bad id":         func(m *domain.Manifest) { m.ID = "x" },
	}

	for name, mutate := range mutations {
		m := goodManifest()
		mutate(&m)

		if err := m.Validate(); !errors.Is(err, domain.ErrInvalidManifest) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}

	if _, err := domain.DecodeManifest([]byte(`{"format":1,"surprise":true}`)); !errors.Is(err, domain.ErrInvalidManifest) {
		t.Fatalf("unknown field accepted: %v", err)
	}
}

func TestPlanRetention(t *testing.T) {
	t.Parallel()

	ids := make([]domain.SetID, 0, 9)
	for i := range 9 { // 9 daily sets ending now
		ids = append(ids, domain.NewSetID(t0.AddDate(0, 0, -i), [3]byte{byte(i)}))
	}

	keep, prune := domain.PlanRetention(ids, domain.Retention{Keep: 7}, t0)
	if len(keep) != 7 || len(prune) != 2 || prune[0] != ids[7] {
		t.Fatalf("keep %d prune %v", len(keep), prune)
	}

	// days extends the floor: the two older sets are younger than 30 days and stay.
	keep, prune = domain.PlanRetention(ids, domain.Retention{Keep: 3, Days: 30}, t0)
	if len(keep) != 9 || len(prune) != 0 {
		t.Fatalf("days: keep %d prune %d", len(keep), len(prune))
	}

	keep, prune = domain.PlanRetention(ids, domain.Retention{Keep: 3, Days: 5}, t0)
	if len(keep) != 5 || len(prune) != 4 {
		t.Fatalf("days 5: keep %d prune %d", len(keep), len(prune))
	}

	// the newest set is never pruned, even for keep 0.
	keep, _ = domain.PlanRetention(ids, domain.Retention{}, t0)
	if len(keep) != 1 || keep[0] != ids[0] {
		t.Fatalf("zero keep: %v", keep)
	}
}

func commit(t *testing.T, tg domain.Target, m domain.Manifest, bodies map[string][]byte) {
	t.Helper()

	ctx := context.Background()

	for _, p := range m.Parts {
		if err := tg.Put(ctx, domain.ObjectKey(m.ID, p), bytes.NewReader(bodies[p.Path])); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}

	if err := tg.Put(ctx, domain.ManifestKey(m.ID), bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
}

func manifestWithBodies() (domain.Manifest, map[string][]byte) {
	m := goodManifest()
	bodies := map[string][]byte{}

	for i := range m.Parts {
		b := []byte("stored:" + m.Parts[i].Path)
		bodies[m.Parts[i].Path] = b
		m.Parts[i].Size, m.Parts[i].SHA256 = int64(len(b)), sum(b)
	}

	return m, bodies
}

func twoSets(t *testing.T) (*backuptest.MemTarget, domain.Manifest, domain.Manifest) {
	t.Helper()

	tg := backuptest.NewMemTarget(domain.KindLocal)

	m1, b1 := manifestWithBodies()
	m2, b2 := manifestWithBodies()
	m2.ID = "20261230T101500Z-a1b2c3"

	commit(t, tg, m1, b1)
	commit(t, tg, m2, b2)

	return tg, m1, m2
}

func TestSets_ListAndIncomplete(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tg, _, m2 := twoSets(t)

	// an uncommitted set: objects but no manifest
	_ = tg.Put(ctx, "20261231T101500Z-ffffff/instance/x.age", strings.NewReader("half"))

	sets, err := domain.ListSets(ctx, tg)
	if err != nil || len(sets) != 2 || sets[0].ID != m2.ID {
		t.Fatalf("sets %+v %v", sets, err)
	}

	inc, err := domain.IncompleteSets(ctx, tg)
	if err != nil || len(inc) != 1 || inc[0] != "20261231T101500Z-ffffff" {
		t.Fatalf("incomplete %v %v", inc, err)
	}
}

func TestSets_VerifyReportsEveryTamper(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tg, m1, _ := twoSets(t)

	if err := domain.VerifyStored(ctx, tg, m1.ID, m1.Parts); err != nil {
		t.Fatal(err)
	}

	// one byte changed, and a missing object, are both refused
	if err := tg.Corrupt(domain.ObjectKey(m1.ID, m1.Parts[1])); err != nil {
		t.Fatal(err)
	}

	_ = tg.Delete(ctx, domain.ObjectKey(m1.ID, m1.Parts[2]))

	err := domain.VerifyStored(ctx, tg, m1.ID, m1.Parts)
	if !errors.Is(err, domain.ErrTampered) || !strings.Contains(err.Error(), m1.Parts[1].Path) || !strings.Contains(err.Error(), m1.Parts[2].Path) {
		t.Fatalf("tamper not reported fully: %v", err)
	}
}

func TestSets_DeleteAndMisplacedManifest(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tg, m1, m2 := twoSets(t)

	if err := domain.DeleteSet(ctx, tg, m1.ID); err != nil {
		t.Fatal(err)
	}

	left, _ := tg.List(ctx, string(m1.ID)+"/")
	if len(left) != 0 {
		t.Fatalf("left %v", left)
	}

	// a manifest stored under the wrong set id is refused
	raw, _ := m2.Encode()
	_ = tg.Put(ctx, "20261201T000000Z-000001/manifest.json", bytes.NewReader(raw))

	if _, err := domain.ReadManifest(ctx, tg, "20261201T000000Z-000001"); !errors.Is(err, domain.ErrInvalidManifest) {
		t.Fatalf("misplaced manifest: %v", err)
	}
}

func TestRun_Decider(t *testing.T) {
	t.Parallel()

	enabled := []domain.TargetKind{domain.KindLocal, domain.KindS3}

	if _, err := domain.DecideStartRun(domain.RunState{}, domain.StartRun{RunID: "r"}); !errors.Is(err, domain.ErrNoTargets) {
		t.Fatalf("no targets: %v", err)
	}

	if _, err := domain.DecideStartRun(domain.RunState{}, domain.StartRun{RunID: "r", Enabled: enabled, Targets: []domain.TargetKind{domain.KindSFTP}}); !errors.Is(err, domain.ErrUnknownTarget) {
		t.Fatalf("disabled target named: %v", err)
	}

	evs, err := domain.DecideStartRun(domain.RunState{}, domain.StartRun{RunID: "r", Enabled: enabled, At: t0})
	if err != nil {
		t.Fatal(err)
	}

	s := domain.RunState{}.Apply(evs[0])
	if s.Phase != domain.RunRunning || len(s.Targets) != 2 {
		t.Fatalf("%+v", s)
	}

	if _, err := domain.DecideStartRun(s, domain.StartRun{RunID: "r2", Enabled: enabled}); !errors.Is(err, domain.ErrRunInProgress) {
		t.Fatalf("second run: %v", err)
	}

	finishRun(t, s, enabled)
}

func finishRun(t *testing.T, s domain.RunState, enabled []domain.TargetKind) {
	t.Helper()

	var (
		evs []domain.RunEvent
		err error
	)

	for _, r := range []domain.TargetResult{{Target: domain.KindLocal, OK: true, Bytes: 9}, {Target: domain.KindS3, Error: "down"}} {
		evs, err = domain.DecideFinishTarget(s, r)
		if err != nil {
			t.Fatal(err)
		}

		s = s.Apply(evs[0])
	}

	if _, err := domain.DecideFinishTarget(s, domain.TargetResult{Target: domain.KindSFTP}); !errors.Is(err, domain.ErrUnknownTarget) {
		t.Fatalf("result for a target not in the run: %v", err)
	}

	evs, _ = domain.DecideComplete(s, testSet, t0)
	s = s.Apply(evs[0])

	if s.Phase != domain.RunFinished || len(s.Results) != 2 || s.Results[1].OK {
		t.Fatalf("%+v", s)
	}

	if _, err := domain.DecideAbort(s, "x", t0); !errors.Is(err, domain.ErrRunNotStarted) {
		t.Fatalf("abort after finish: %v", err)
	}

	again, err := domain.DecideStartRun(s, domain.StartRun{RunID: "r3", Enabled: enabled})
	if err != nil || (domain.RunState{}).Apply(again[0]).Phase != domain.RunRunning {
		t.Fatal("a finished run must allow the next one")
	}
}

func TestRestore_Decider(t *testing.T) {
	t.Parallel()

	a, _ := domain.ProfileScope("owner", "a")
	cmd := domain.StageRestore{SetID: testSet, Scope: a, Confirm: string(testSet), SafetySetID: "20261229T101600Z-000001", At: t0}

	for name, mutate := range map[string]func(*domain.StageRestore){
		"confirmation names another set": func(c *domain.StageRestore) { c.Confirm = "yes" },
		"empty confirmation":             func(c *domain.StageRestore) { c.Confirm = "" },
		"no safety backup":               func(c *domain.StageRestore) { c.SafetySetID = "" },
	} {
		c := cmd
		mutate(&c)

		if _, err := domain.DecideStageRestore(domain.RestoreState{}, c); err == nil {
			t.Errorf("%s: staged", name)
		}
	}

	evs, err := domain.DecideStageRestore(domain.RestoreState{}, cmd)
	if err != nil {
		t.Fatal(err)
	}

	s := domain.RestoreState{}.Apply(evs[0])
	if s.Phase != domain.RestoreStaged || s.Scope != a {
		t.Fatalf("%+v", s)
	}

	if _, err := domain.DecideStageRestore(s, cmd); !errors.Is(err, domain.ErrRestorePending) {
		t.Fatalf("second stage: %v", err)
	}

	applied, err := domain.DecideApplyRestore(s, t0)
	if err != nil || s.Apply(applied[0]).Phase != domain.RestoreApplied {
		t.Fatal("apply failed")
	}

	rolled, err := domain.DecideRollbackRestore(s, "boom", t0)
	if err != nil || s.Apply(rolled[0]).Phase != domain.RestoreRolledBack {
		t.Fatal("rollback failed")
	}

	if _, err := domain.DecideApplyRestore(domain.RestoreState{}, t0); !errors.Is(err, domain.ErrNothingStaged) {
		t.Fatalf("apply with nothing staged: %v", err)
	}
}

func TestValidKey(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"a", "s1/instance/x.age", "20261229T101500Z-a1b2c3/manifest.json"} {
		if err := domain.ValidKey(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}

	for _, bad := range []string{"", "/a", "a/", "a//b", "a/../b", "..", ".", `a\b`, "a\x00b"} {
		if err := domain.ValidKey(bad); !errors.Is(err, domain.ErrBadKey) {
			t.Errorf("%q accepted", bad)
		}
	}
}
