package restore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/backups/restore"
	"github.com/mkubasz/agentink/internal/backups/runbackup"
	"github.com/mkubasz/agentink/internal/backups/snapshot"
	"github.com/mkubasz/agentink/internal/backups/target/local"
	"github.com/mkubasz/agentink/internal/platform/ageseal"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/secrets"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const owner = "owner"

const passphrase = "restore-test-passphrase-8842"

type rig struct {
	data   string
	target *local.Target
	runner *runbackup.Handler
	stage  *restore.Handler
	clock  *backuptest.FixedClock
	events []restore.Event
}

type pub struct{ r *rig }

func (p pub) Publish(_ context.Context, e restore.Event) error {
	p.r.events = append(p.r.events, e)
	return nil
}

func write(t *testing.T, p, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newRig(t *testing.T) *rig {
	t.Helper()

	r := &rig{data: t.TempDir(), clock: &backuptest.FixedClock{T: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)}}
	inst := layout.NewInstance(r.data)

	write(t, inst.Steward(), "steward v1")
	write(t, inst.HubProject()+"/events.jsonl", "hub events v1")
	write(t, inst.BackupHistory(), "history of this machine\n")

	for _, name := range []string{"a", "b"} {
		prof, err := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: name})
		if err != nil {
			t.Fatal(err)
		}

		if err := prof.WriteRecord(prof.NewRecord("01ARZ3NDEKTSV4RRFFQ69G5FA"+strings.ToUpper(name), "rome", r.clock.T)); err != nil {
			t.Fatal(err)
		}

		write(t, prof.DecisionGraph(), "graph "+name+" v1")
		write(t, prof.ProjectsDir()+"/p/events.jsonl", "events "+name+" v1")
		write(t, prof.IndexDB(), "derived index "+name)
	}

	var err error

	r.target, err = local.New(layout.BackupsDir(r.data), inst.Dir(), layout.UsersDir(r.data))
	if err != nil {
		t.Fatal(err)
	}

	env := secrets.EnvResolver{Lookup: func(k string) (string, bool) { return passphrase, k == "KEY" }}
	settings := domain.Settings{
		Targets:    domain.Targets{Local: domain.LocalSettings{Enabled: true, Retention: domain.Retention{Keep: 50}}},
		Encryption: domain.Encryption{Key: "secret:env:KEY", KeyID: "main"},
	}.WithDefaults()

	r.runner = runbackup.New(runbackup.Deps{
		Settings: func() (domain.Settings, error) { return settings, nil }, Secrets: secrets.Mux{secrets.SchemeEnv: env},
		NewSealer: func(key []byte) (domain.Sealer, error) {
			return ageseal.NewSealer(key, ageseal.Options{WorkFactor: 10})
		},
		Targets:     func(context.Context, domain.TargetKind, domain.Settings) (domain.Target, error) { return r.target, nil },
		Snapshotter: &snapshot.Snapshotter{DataDir: r.data}, Clock: r.clock, IDs: runbackup.SystemIDs{},
		StageDir: layout.BackupStageDir(r.data), HubVersion: "t",
	})

	r.stage = restore.New(restore.Deps{
		DataDir: r.data, Secrets: secrets.Mux{secrets.SchemeEnv: env},
		Key:        func() (domain.SecretRef, error) { return settings.Encryption.Key, nil },
		OpenSealer: func(key []byte, wrapped string) (domain.Sealer, error) { return ageseal.OpenSet(key, wrapped) },
		Target:     func(context.Context, domain.TargetKind) (domain.Target, error) { return r.target, nil },
		SafetyBackup: func(ctx context.Context) (domain.SetID, error) {
			r.clock.Advance(time.Minute)

			res, err := r.runner.Handle(ctx, runbackup.Command{Targets: []domain.TargetKind{domain.KindLocal}})

			return res.SetID, err
		},
		Publisher: pub{r}, Clock: r.clock,
	})

	return r
}

func (r *rig) backup(t *testing.T) domain.SetID {
	t.Helper()

	r.clock.Advance(time.Hour)

	res, err := r.runner.Handle(context.Background(), runbackup.Command{})
	if err != nil || !res.OK() {
		t.Fatalf("%+v %v", res, err)
	}

	return res.SetID
}

// mutate changes the live data after a backup: edits, a new project, a new profile, a deleted file.
func (r *rig) mutate(t *testing.T) {
	t.Helper()

	inst := layout.NewInstance(r.data)
	write(t, inst.Steward(), "steward v2 AFTER the backup")
	write(t, inst.Dir()+"/new-after-backup.json", "new")

	for _, name := range []string{"a", "b"} {
		prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: name})
		write(t, prof.DecisionGraph(), "graph "+name+" v2 AFTER")
		write(t, prof.ProjectsDir()+"/extra/events.jsonl", "a project created after the backup")
		_ = os.Remove(prof.ProjectsDir() + "/p/events.jsonl")
	}
}

// treeHash fingerprints the swept files (instance/ and the profiles) and the contents of the skipped
// ones, so two states are equal only when every byte is.
func treeHash(t *testing.T, root string) string {
	t.Helper()

	h := sha256.New()

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, p)
		h.Write([]byte(rel + "\n"))

		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p) //nolint:gosec // a path of the test tree
			h.Write(b)
		}

		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}

	return hex.EncodeToString(h.Sum(nil))
}

func (r *rig) state(t *testing.T) map[string]string {
	t.Helper()

	out := map[string]string{"instance": treeHash(t, layout.NewInstance(r.data).Dir())}

	for _, name := range []string{"a", "b"} {
		prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: name})
		out[name] = treeHash(t, prof.Dir())
	}

	return out
}

func cmd(set domain.SetID, scope domain.Scope) restore.Command {
	return restore.Command{SetID: set, Target: domain.KindLocal, Scope: scope, Confirm: string(set)}
}

func profileScope(t *testing.T, name string) domain.Scope {
	t.Helper()

	s, err := domain.ProfileScope(owner, name)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

//nolint:gocyclo // one scenario read top to bottom
func TestRestore_WholeInstanceReturnsEverythingToTheSet(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)
	original := r.state(t)

	r.mutate(t)

	mutated := r.state(t)

	res, err := r.stage.Stage(context.Background(), cmd(set, domain.WholeInstance()))
	if err != nil {
		t.Fatal(err)
	}

	if res.SafetySetID == "" || res.SafetySetID == set || !restore.Exists(r.data) {
		t.Fatalf("%+v", res)
	}

	// staged only: the live data did not change yet
	if got := r.state(t); got["instance"] != mutated["instance"] || got["a"] != mutated["a"] || got["b"] != mutated["b"] {
		t.Fatal("staging changed the live data")
	}

	rep, err := restore.Apply(r.data, restore.Options{})
	if err != nil || !rep.Applied || rep.SetID != set {
		t.Fatalf("%+v %v", rep, err)
	}

	got := r.state(t)

	// the instance carries over this machine's history; compare the swept content by checking the files
	inst := layout.NewInstance(r.data)
	if b, _ := os.ReadFile(inst.Steward()); string(b) != "steward v1" {
		t.Fatalf("steward: %q", b)
	}

	if _, err := os.Stat(inst.Dir() + "/new-after-backup.json"); err == nil {
		t.Fatal("a file created after the backup survived a whole-instance restore")
	}

	if b, _ := os.ReadFile(inst.BackupHistory()); string(b) != "history of this machine\n" {
		t.Fatalf("the run history was not carried over: %q", b)
	}

	for _, name := range []string{"a", "b"} {
		prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: name})

		if b, _ := os.ReadFile(prof.DecisionGraph()); string(b) != "graph "+name+" v1" {
			t.Errorf("%s graph: %q", name, b)
		}

		if _, err := os.Stat(prof.ProjectsDir() + "/extra"); err == nil {
			t.Errorf("%s: a project created after the backup survived", name)
		}

		if _, err := os.Stat(prof.IndexDB()); err == nil {
			t.Errorf("%s: the derived index was kept; the hub must rebuild it", name)
		}

		if info, err := os.Stat(prof.DecisionGraph()); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v %v", name, info, err)
		}
	}

	_ = original
	_ = got

	if restore.Exists(r.data) {
		t.Fatal("the staged restore is still there after the apply")
	}

	if _, err := os.Stat(layout.RestorePendingDir(r.data)); err == nil {
		t.Fatal("the staging directory was not removed")
	}

	// the safety backup holds the state before the restore
	safety, err := domain.ReadManifest(context.Background(), r.target, res.SafetySetID)
	if err != nil || !slices.ContainsFunc(safety.Parts, func(p domain.Part) bool { return p.Path == "instance/new-after-backup.json" }) {
		t.Fatalf("the safety backup lacks the pre-restore state: %v", err)
	}

	// apply again: nothing staged, nothing happens
	if rep, err := restore.Apply(r.data, restore.Options{}); err != nil || rep.Applied {
		t.Fatalf("second apply %+v %v", rep, err)
	}

	if len(r.events) != 1 || r.events[0].EventType() != "RestoreStaged" {
		t.Fatalf("events %+v", r.events)
	}

	raw, _ := json.Marshal(r.events[0])
	if err := contracts.Validate("backups/events/v1/restore-staged", raw); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

func TestRestore_OneProfileNeverTouchesTheOthers(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)

	r.mutate(t)

	before := r.state(t)

	if _, err := r.stage.Stage(context.Background(), cmd(set, profileScope(t, "a"))); err != nil {
		t.Fatal(err)
	}

	if _, err := restore.Apply(r.data, restore.Options{}); err != nil {
		t.Fatal(err)
	}

	after := r.state(t)

	if after["b"] != before["b"] || after["instance"] != before["instance"] {
		t.Fatalf("restoring profile a changed profile b or the instance part: %v vs %v", after, before)
	}

	prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: "a"})
	if b, _ := os.ReadFile(prof.DecisionGraph()); string(b) != "graph a v1" {
		t.Fatalf("profile a: %q", b)
	}

	if _, err := os.Stat(prof.ProjectsDir() + "/extra"); err == nil {
		t.Fatal("profile a kept a project created after the backup")
	}
}

func TestRestore_ADeletedProfileComesBack(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)

	prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: "b"})
	if err := os.RemoveAll(prof.Dir()); err != nil {
		t.Fatal(err)
	}

	if _, err := r.stage.Stage(context.Background(), cmd(set, profileScope(t, "b"))); err != nil {
		t.Fatal(err)
	}

	if _, err := restore.Apply(r.data, restore.Options{}); err != nil {
		t.Fatal(err)
	}

	if b, err := os.ReadFile(prof.DecisionGraph()); err != nil || string(b) != "graph b v1" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestRestore_RefusalsStageNothingAndTouchNothing(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)

	r.mutate(t)

	before := r.state(t)
	ctx := context.Background()

	bad := cmd(set, domain.WholeInstance())
	bad.Confirm = "yes"

	if _, err := r.stage.Stage(ctx, bad); !errors.Is(err, domain.ErrConfirmMismatch) {
		t.Fatalf("confirm: %v", err)
	}

	ghost, _ := domain.ProfileScope(owner, "ghost")
	if _, err := r.stage.Stage(ctx, cmd(set, ghost)); !errors.Is(err, restore.ErrNoSuchProfile) {
		t.Fatalf("ghost: %v", err)
	}

	if _, err := r.stage.Stage(ctx, cmd("20260101T000000Z-000000", domain.WholeInstance())); err == nil {
		t.Fatal("a set that does not exist was staged")
	}

	// one byte of one object changed
	m, _ := domain.ReadManifest(ctx, r.target, set)
	key := domain.ObjectKey(set, m.Parts[0])

	raw, _ := os.ReadFile(filepath.Join(r.target.Root(), filepath.FromSlash(key)))
	raw[len(raw)/2] ^= 0xff

	if err := os.WriteFile(filepath.Join(r.target.Root(), filepath.FromSlash(key)), raw, 0o600); err != nil { //nolint:gosec // a path of the test target
		t.Fatal(err)
	}

	if _, err := r.stage.Stage(ctx, cmd(set, domain.WholeInstance())); !errors.Is(err, domain.ErrTampered) {
		t.Fatalf("tampered: %v", err)
	}

	if restore.Exists(r.data) {
		t.Fatal("a tampered set was staged")
	}

	if _, err := os.Stat(layout.RestorePendingDir(r.data)); err == nil {
		t.Fatal("a staging directory was left")
	}

	if got := r.state(t); got["instance"] != before["instance"] || got["a"] != before["a"] || got["b"] != before["b"] {
		t.Fatal("a refused restore changed the data")
	}
}

func TestRestore_AWrongKeyAndASecondStage(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)
	ctx := context.Background()

	wrong := restore.New(restore.Deps{
		DataDir: r.data, Secrets: secrets.EnvResolver{Lookup: func(string) (string, bool) { return "another passphrase entirely", true }},
		Key:          func() (domain.SecretRef, error) { return "secret:env:KEY", nil },
		OpenSealer:   func(key []byte, wrapped string) (domain.Sealer, error) { return ageseal.OpenSet(key, wrapped) },
		Target:       func(context.Context, domain.TargetKind) (domain.Target, error) { return r.target, nil },
		SafetyBackup: func(context.Context) (domain.SetID, error) { return "x", nil }, Clock: r.clock,
	})

	if _, err := wrong.Stage(ctx, cmd(set, domain.WholeInstance())); !errors.Is(err, ageseal.ErrWrongKey) || restore.Exists(r.data) {
		t.Fatalf("wrong key: %v", err)
	}

	if _, err := r.stage.Stage(ctx, cmd(set, domain.WholeInstance())); err != nil {
		t.Fatal(err)
	}

	if _, err := r.stage.Stage(ctx, cmd(set, domain.WholeInstance())); !errors.Is(err, domain.ErrRestorePending) {
		t.Fatalf("second stage: %v", err)
	}

	if err := restore.Discard(r.data); err != nil || restore.Exists(r.data) {
		t.Fatalf("discard: %v", err)
	}
}

func TestRestore_NoSafetyBackupNoStage(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)

	failing := restore.New(restore.Deps{
		DataDir: r.data, Secrets: secrets.EnvResolver{Lookup: func(string) (string, bool) { return passphrase, true }},
		Key:          func() (domain.SecretRef, error) { return "secret:env:KEY", nil },
		OpenSealer:   func(key []byte, wrapped string) (domain.Sealer, error) { return ageseal.OpenSet(key, wrapped) },
		Target:       func(context.Context, domain.TargetKind) (domain.Target, error) { return r.target, nil },
		SafetyBackup: func(context.Context) (domain.SetID, error) { return "", errors.New("disk full") }, Clock: r.clock,
	})

	if _, err := failing.Stage(context.Background(), cmd(set, domain.WholeInstance())); !errors.Is(err, domain.ErrNoSafetyBackup) || restore.Exists(r.data) {
		t.Fatalf("%v", err)
	}

	if _, err := os.Stat(layout.RestorePendingDir(r.data)); err == nil {
		t.Fatal("a staging directory was left")
	}
}

var errCrash = errors.New("simulated crash")

// TestRestore_CrashAtEveryStepNeverLeavesHalfOfEach crashes the apply at each named step, then
// starts again: the live data is the old state until the commit and the new one after the second
// start, with no mix, and the restore applies exactly once.
//
//nolint:gocyclo // one scenario read top to bottom
func TestRestore_CrashAtEveryStepNeverLeavesHalfOfEach(t *testing.T) {
	t.Parallel()

	// learn the step names from a dry run
	var steps []string

	{
		r := newRig(t)
		set := r.backup(t)
		r.mutate(t)

		if _, err := r.stage.Stage(context.Background(), cmd(set, domain.WholeInstance())); err != nil {
			t.Fatal(err)
		}

		if _, err := restore.Apply(r.data, restore.Options{Hook: func(s string) error { steps = append(steps, s); return nil }}); err != nil {
			t.Fatal(err)
		}
	}

	if len(steps) < 8 {
		t.Fatalf("steps %v", steps)
	}

	for _, crashAt := range steps {
		t.Run(crashAt, func(t *testing.T) {
			t.Parallel()

			r := newRig(t)
			set := r.backup(t)
			r.mutate(t)

			mutated := r.state(t)

			if _, err := r.stage.Stage(context.Background(), cmd(set, domain.WholeInstance())); err != nil {
				t.Fatal(err)
			}

			_, err := restore.Apply(r.data, restore.Options{Hook: func(s string) error {
				if s == crashAt {
					return errCrash
				}

				return nil
			}})
			if !errors.Is(err, errCrash) {
				t.Fatalf("the crash did not surface: %v", err)
			}

			// before the commit marker the old data is intact
			if idx := slices.Index(steps, crashAt); idx <= slices.Index(steps, "commit-written")-1 {
				if got := r.state(t); got["instance"] != mutated["instance"] || got["a"] != mutated["a"] || got["b"] != mutated["b"] {
					t.Fatalf("a crash at %s changed the live data before the commit", crashAt)
				}
			}

			// the next start finishes it, once
			rep, err := restore.Apply(r.data, restore.Options{})
			if err != nil || !rep.Applied {
				t.Fatalf("second start: %+v %v", rep, err)
			}

			assertRestored(t, r)

			if rep, err := restore.Apply(r.data, restore.Options{}); err != nil || rep.Applied {
				t.Fatalf("a third start applied again: %+v %v", rep, err)
			}

			assertRestored(t, r)
		})
	}
}

func assertRestored(t *testing.T, r *rig) {
	t.Helper()

	inst := layout.NewInstance(r.data)
	if b, _ := os.ReadFile(inst.Steward()); string(b) != "steward v1" {
		t.Fatalf("instance steward: %q", b)
	}

	for _, name := range []string{"a", "b"} {
		prof, _ := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: name})
		if b, _ := os.ReadFile(prof.DecisionGraph()); string(b) != "graph "+name+" v1" {
			t.Fatalf("profile %s: %q", name, b)
		}
	}

	for _, leftover := range []string{inst.Dir() + ".restore-new", inst.Dir() + ".restore-old", layout.RestorePendingDir(r.data)} {
		if _, err := os.Stat(leftover); err == nil {
			t.Fatalf("leftover %s", leftover)
		}
	}
}

func TestRestore_AFailedSwapPutsTheOldDataBack(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)
	r.mutate(t)

	mutated := r.state(t)

	if _, err := r.stage.Stage(context.Background(), cmd(set, domain.WholeInstance())); err != nil {
		t.Fatal(err)
	}

	// the instance and profile a are swapped, then profile b fails: all three must be put back
	rep, err := restore.Apply(r.data, restore.Options{Hook: func(s string) error {
		if s == "swapped:users/owner/profiles/b" {
			return restore.ErrInjected
		}

		return nil
	}})
	if err == nil || rep.Applied || !rep.RolledBack {
		t.Fatalf("%+v %v", rep, err)
	}

	if got := r.state(t); got["instance"] != mutated["instance"] || got["a"] != mutated["a"] || got["b"] != mutated["b"] {
		t.Fatal("the old data was not put back after a failed apply")
	}

	if restore.Exists(r.data) {
		t.Fatal("a failed restore stays staged and would retry at every start")
	}

	if _, err := os.Stat(layout.RestorePendingDir(r.data) + "/failed.json"); err != nil {
		t.Fatalf("the failure was not recorded: %v", err)
	}
}

func TestApply_RefusesAPendingFileThatNamesAPathOutsideTheData(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	root := layout.RestorePendingDir(data)

	bad := `{"format":1,"set_id":"20261229T101500Z-a1b2c3","scope":"instance","safety_set_id":"x","target":"local","staged_at":"2026-12-29T10:00:00Z","files":[{"path":"instance/../../etc/x","size":1,"sha256":"` + strings.Repeat("a", 64) + `","mode":384}],"dirs":["instance"]}`
	write(t, root+"/pending.json", bad)

	if _, err := restore.Apply(data, restore.Options{}); !errors.Is(err, restore.ErrBadPending) {
		t.Fatalf("%v", err)
	}

	for _, dirs := range []string{`["../../tmp"]`, `["users/x/profiles/../../y"]`, `["instance/../x"]`} {
		write(t, root+"/pending.json", strings.Replace(bad, `"dirs":["instance"]`, `"dirs":`+dirs, 1))

		if _, err := restore.Apply(data, restore.Options{}); err == nil {
			t.Fatalf("dirs %s were accepted", dirs)
		}
	}

	if restore.Exists(data) {
		t.Fatal("a damaged pending.json was kept and would be read at every start")
	}
}

func TestApply_NothingStagedRemovesAnUnfinishedStagingArea(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	write(t, layout.RestorePendingDir(data)+"/tree/instance/x", "half a stage")

	if rep, err := restore.Apply(data, restore.Options{}); err != nil || rep.Applied {
		t.Fatalf("%+v %v", rep, err)
	}

	if _, err := os.Stat(layout.RestorePendingDir(data)); err == nil {
		t.Fatal("the unfinished staging area was kept")
	}
}

func TestRestore_RollbackRemovesNewlyCreatedProfileDirectory(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	set := r.backup(t)

	// Delete profile b before staging the whole-instance restore so profile b is newly created by Apply.
	profB, err := layout.NewProfile(r.data, tenancy.Scope{User: owner, Profile: "b"})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(profB.Dir()); err != nil {
		t.Fatal(err)
	}

	if _, err := r.stage.Stage(context.Background(), cmd(set, domain.WholeInstance())); err != nil {
		t.Fatal(err)
	}

	// Fail right after profile b (which did not exist before Apply) is swapped in.
	rep, err := restore.Apply(r.data, restore.Options{Hook: func(s string) error {
		if s == "swapped:users/owner/profiles/b" {
			return restore.ErrInjected
		}

		return nil
	}})
	if err == nil || rep.Applied || !rep.RolledBack {
		t.Fatalf("%+v %v", rep, err)
	}

	if _, err := os.Stat(profB.Dir()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("newly created profile dir %s survived rollback (err=%v)", profB.Dir(), err)
	}
}
