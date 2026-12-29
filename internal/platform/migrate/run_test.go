package migrate_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/migrate"
)

var errCrash = errors.New("simulated crash")

var fixedNow = func() time.Time { return time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC) }

// tree lists every path of root with its type, mode and content (or link target), skipping the
// files that belong to the migration itself.
func tree(t *testing.T, root string, skip ...string) map[string]string {
	t.Helper()

	out := map[string]string{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, p)
		if rel == "." || slices.Contains(skip, rel) {
			return nil
		}

		fi, _ := d.Info()

		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			out[rel] = "link->" + l
		case fi.IsDir():
			out[rel] = fmt.Sprintf("dir %o", fi.Mode().Perm())
		default:
			b, _ := os.ReadFile(p) //nolint:gosec // a test path
			out[rel] = fmt.Sprintf("file %o %s", fi.Mode().Perm(), b)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

var migrationFiles = []string{fInkdLck, "instance/migrate.lock", fJournal, fLayout}

func opts(t *testing.T, data string) migrate.Options {
	t.Helper()

	return migrate.Options{
		DataDir: data, World: rules, FallbackWorld: worldRome, Now: fixedNow,
		Target: migrate.DirTarget{Dir: filepath.Join(t.TempDir(), "backups")},
	}
}

func oldData(t *testing.T) string {
	t.Helper()

	d := oldLayout(t)
	hubLog(t, d)

	return d
}

func hubLog(t *testing.T, data string) {
	t.Helper()
	put(t, data, "projects/hub/events.jsonl", lineForest+"\n"+lineEdo+"\n")
}

func profileDir(data string) string {
	return filepath.Join(data, "users", "owner", "profiles", "default")
}

//nolint:gocyclo // one scenario asserted path by path
func TestRunMigratesTheOldLayout(t *testing.T) {
	t.Parallel()

	data := oldData(t)

	o := opts(t, data)

	res, err := migrate.Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}

	if !res.Migrated || res.Backup == nil || res.Journal.State != migrate.StateFinished {
		t.Fatalf("result: %+v", res)
	}

	got := tree(t, data)
	for _, want := range []string{
		"instance/projects/hub/events.jsonl", "instance/scout-equipment.json", "instance/steward.json", "instance/hooks/claude-settings.json",
		fLayout, "users/owner/profiles/default/profile.json",
		"users/owner/profiles/default/projects/alpha/events.jsonl", "users/owner/profiles/default/projects/beta/events.jsonl",
		"users/owner/profiles/default/orders.json", "users/owner/profiles/default/workflows/custom/workflow.json",
		"users/owner/profiles/default/activity/m1/activity.jsonl", fHubDB, "render/cache.bin",
		"users/owner/profiles/default/projects/hub/events.jsonl", // H2c: the world selection is read from the profile
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}

	for _, gone := range []string{"projects", fOrders, "workflows", "steward.json"} {
		if _, ok := got[gone]; ok {
			t.Errorf("%s should have moved", gone)
		}
	}

	var prof map[string]any

	raw, _ := os.ReadFile(filepath.Join(profileDir(data), "profile.json"))
	if err := json.Unmarshal(raw, &prof); err != nil {
		t.Fatal(err)
	}

	if prof["world"] != "edo" || prof["slug"] != "default" || prof["home"] != "instance" || prof["schema_version"] != float64(1) || prof["id"] == "" {
		t.Errorf("profile.json: %v", prof)
	}

	var lay struct{ Version int }

	raw, _ = os.ReadFile(filepath.Join(data, "instance", "layout.json")) //nolint:gosec // a test path
	if err := json.Unmarshal(raw, &lay); err != nil || lay.Version != 2 {
		t.Errorf("layout.json: %s %v", raw, err)
	}

	// The second run does nothing.
	before := tree(t, data)

	again, err := migrate.Run(context.Background(), o)
	if err != nil || again.Migrated {
		t.Fatalf("second run: %+v %v", again, err)
	}

	if diff := diffTrees(before, tree(t, data)); diff != "" {
		t.Errorf("second run changed the disk: %s", diff)
	}
}

func diffTrees(a, b map[string]string) string {
	var d []string

	for k, v := range a {
		if w, ok := b[k]; !ok {
			d = append(d, "-"+k)
		} else if v != w {
			d = append(d, "~"+k)
		}
	}

	for k := range b {
		if _, ok := a[k]; !ok {
			d = append(d, "+"+k)
		}
	}

	sort.Strings(d)

	return strings.Join(d, " ")
}

func TestRunWorldFallsBackWithoutAnEvent(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	put(t, data, "projects/hub/events.jsonl", "")

	if _, err := migrate.Run(context.Background(), opts(t, data)); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(profileDir(data), "profile.json"))
	if !strings.Contains(string(raw), `"world": "rome"`) {
		t.Errorf("profile.json: %s", raw)
	}
}

// TestRunKillAtEveryStep stops the run after each durable step, runs again and expects the same
// disk as an uninterrupted run (INK-69 gate M3).
//
//nolint:gocyclo // the crash matrix and its checks read best in one place
func TestRunKillAtEveryStep(t *testing.T) {
	t.Parallel()

	ref := oldData(t)

	var steps []string

	rec := migrate.WithStep(opts(t, ref), func(n string) error { steps = append(steps, n); return nil })
	if _, err := migrate.Run(context.Background(), rec); err != nil {
		t.Fatal(err)
	}

	want := tree(t, ref, "instance/migrate.lock", fJournal, fLayout, "users/owner/profiles/default/profile.json")
	wantProfile := profileWithout(t, ref)

	for _, name := range []string{"planned", "backup_written", "backup_done", "renamed:orders.json", "moved:orders.json", "renamed:projects/hub", "cleanup_done", "profile_written", "layout_written", "done"} {
		if !slices.Contains(steps, name) {
			t.Fatalf("step %q never happened (steps %v)", name, steps)
		}
	}

	for k, crashAt := range steps {
		t.Run(fmt.Sprintf("%02d_%s", k, crashAt), func(t *testing.T) {
			t.Parallel()

			data := oldData(t)

			o := opts(t, data)
			crash := migrate.WithStep(o, func(n string) error {
				if n == crashAt {
					return errCrash
				}

				return nil
			})

			if _, err := migrate.Run(context.Background(), crash); !errors.Is(err, errCrash) {
				t.Fatalf("crash run: %v", err)
			}

			if crashAt != "done" && crashAt != "layout_written" {
				if _, err := os.Stat(filepath.Join(data, "instance", "layout.json")); err == nil {
					t.Fatal("layout.json must be written last")
				}
			}

			res, err := migrate.Run(context.Background(), o)
			if err != nil {
				t.Fatalf("resume: %v", err)
			}

			if res.Journal.State != migrate.StateFinished {
				t.Fatalf("journal state %s", res.Journal.State)
			}

			got := tree(t, data, "instance/migrate.lock", fJournal, fLayout, "users/owner/profiles/default/profile.json")
			if d := diffTrees(want, got); d != "" {
				t.Errorf("resume differs from a straight run: %s", d)
			}

			if p := profileWithout(t, data); p != wantProfile {
				t.Errorf("profile.json %s, want %s", p, wantProfile)
			}

			again, err := migrate.Run(context.Background(), o)
			if err != nil || again.Migrated {
				t.Errorf("third run: %+v %v", again, err)
			}
		})
	}
}

// profileWithout is profile.json minus the fields that differ per run (id).
func profileWithout(t *testing.T, data string) string {
	t.Helper()

	var m map[string]any

	raw, err := os.ReadFile(filepath.Join(profileDir(data), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}

	delete(m, "id")

	b, _ := json.Marshal(m)

	return string(b)
}

func TestRunConflictStopsBeforeAnythingMoves(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	put(t, data, "users/owner/profiles/default/orders.json", "already here")

	o := opts(t, data)
	backups := filepath.Join(t.TempDir(), "bk")
	o.Target = migrate.DirTarget{Dir: backups}
	before := tree(t, data)

	_, err := migrate.Run(context.Background(), o)
	if !errors.Is(err, migrate.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}

	if d := diffTrees(before, tree(t, data)); d != "" {
		t.Errorf("a conflict changed the disk: %s", d)
	}

	if entries, _ := os.ReadDir(backups); len(entries) != 0 {
		t.Errorf("a backup was taken before the conflict stopped the run: %v", entries)
	}
}

type tinyTarget struct{ migrate.DirTarget }

func (tinyTarget) FreeBytes() int64 { return 10 }

func TestRunNeedsRoomForTheBackup(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	before := tree(t, data)

	o := opts(t, data)
	o.Target = tinyTarget{migrate.DirTarget{Dir: filepath.Join(t.TempDir(), "bk")}}

	if _, err := migrate.Run(context.Background(), o); !errors.Is(err, migrate.ErrNoSpace) {
		t.Fatalf("got %v, want ErrNoSpace", err)
	}

	if d := diffTrees(before, tree(t, data, "instance", "instance/migrate.lock", fJournal)); d != "" {
		t.Errorf("moves started without a backup: %s", d)
	}
}

func TestRunMovesALinkAsALinkAndNeverFollowsIt(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	outside := filepath.Join(t.TempDir(), "elsewhere.json")

	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(data, fOrders)); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(data, fOrders)); err != nil {
		t.Fatal(err)
	}

	if _, err := migrate.Run(context.Background(), opts(t, data)); err != nil {
		t.Fatal(err)
	}

	l := filepath.Join(profileDir(data), fOrders)
	if target, err := os.Readlink(l); err != nil || target != outside {
		t.Fatalf("moved link: %q %v", target, err)
	}

	if b, _ := os.ReadFile(outside); string(b) != "keep" { //nolint:gosec // a test path
		t.Errorf("the link target changed: %q", b)
	}
}

func TestRunRefusesADestinationBehindALink(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	outside := t.TempDir()

	if err := os.MkdirAll(filepath.Join(data, "users", "owner"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(data, "users", "owner", "profiles")); err != nil {
		t.Fatal(err)
	}

	if _, err := migrate.Run(context.Background(), opts(t, data)); !errors.Is(err, migrate.ErrSymlinkInPath) {
		t.Fatalf("got %v, want ErrSymlinkInPath", err)
	}

	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("a move went through the link: %v", entries)
	}
}

func TestRunStopsWhileProjectsStillHoldForeignPaths(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	put(t, data, "projects/NOTES.txt", "mine")

	o := opts(t, data)

	_, err := migrate.Run(context.Background(), o)
	if !errors.Is(err, migrate.ErrProjectsNotEmpty) {
		t.Fatalf("got %v, want ErrProjectsNotEmpty", err)
	}

	if _, err := os.Stat(filepath.Join(data, "instance", "layout.json")); err == nil {
		t.Fatal("layout.json written although projects/ was not empty")
	}

	if err := os.Remove(filepath.Join(data, "projects", "NOTES.txt")); err != nil {
		t.Fatal(err)
	}

	if res, err := migrate.Run(context.Background(), o); err != nil || !res.Migrated {
		t.Fatalf("resume: %+v %v", res, err)
	}
}

func TestRunRefusesWhileAnotherMigratorHoldsTheLock(t *testing.T) {
	t.Parallel()

	data := oldData(t)

	l, err := migrate.Lock(data)
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close() //nolint:errcheck // test

	if _, err := migrate.Run(context.Background(), opts(t, data)); !errors.Is(err, migrate.ErrBusy) {
		t.Fatalf("got %v, want ErrBusy", err)
	}

	if _, err := migrate.Rollback(context.Background(), opts(t, data)); !errors.Is(err, migrate.ErrBusy) {
		t.Fatalf("rollback: got %v, want ErrBusy", err)
	}
}

func TestRunDoesNothingOnAFreshDirectory(t *testing.T) {
	t.Parallel()

	data := t.TempDir()

	res, err := migrate.Run(context.Background(), opts(t, data))
	if err != nil || res.Migrated {
		t.Fatalf("%+v %v", res, err)
	}

	if entries, _ := os.ReadDir(data); len(entries) != 0 {
		t.Errorf("a fresh directory was written to: %v", entries)
	}
}

//nolint:gocyclo // one scenario per crash point
func TestRollbackRestoresByteForByte(t *testing.T) {
	t.Parallel()

	for _, crashAt := range []string{"", "backup_done", "renamed:orders.json", "moved:projects/beta", "profile_written"} {
		t.Run("after_"+crashAt, func(t *testing.T) {
			t.Parallel()

			data := oldData(t)
			put(t, data, "users/owner/profiles/default/session/events.jsonl", "old session log") // already there before

			o := opts(t, data)
			want := tree(t, data, migrationFiles...)

			run := o
			if crashAt != "" {
				run = migrate.WithStep(o, func(n string) error {
					if n == crashAt {
						return errCrash
					}

					return nil
				})
			}

			// The session log sits where profile files go; it is not a conflict (it is not in the inventory).
			if _, err := migrate.Run(context.Background(), run); crashAt == "" && err != nil || crashAt != "" && !errors.Is(err, errCrash) {
				t.Fatalf("run: %v", err)
			}

			if crashAt == "" {
				put(t, data, "users/owner/profiles/default/projects/alpha/events.jsonl", "written after the migration")

				if _, err := migrate.Rollback(context.Background(), o); !errors.Is(err, migrate.ErrRollbackAfterDone) {
					t.Fatalf("rollback of a done migration: %v", err)
				}

				o.Force = true
			}

			if _, err := migrate.Rollback(context.Background(), o); err != nil {
				t.Fatal(err)
			}

			if d := diffTrees(want, tree(t, data, migrationFiles...)); d != "" {
				ents, _ := os.ReadDir(filepath.Join(data, "instance"))
				t.Errorf("rollback differs from the original: %s (instance: %v)", d, ents)
			}

			if _, err := os.Stat(filepath.Join(data, "instance", "migration.json")); err == nil {
				t.Error("the journal is still there after a rollback")
			}

			// And the migration can be run again from the restored state.
			if res, err := migrate.Run(context.Background(), o); err != nil || !res.Migrated {
				t.Fatalf("run after rollback: %+v %v", res, err)
			}
		})
	}
}

func TestRollbackWithoutAJournal(t *testing.T) {
	t.Parallel()

	if _, err := migrate.Rollback(context.Background(), opts(t, oldData(t))); !errors.Is(err, migrate.ErrNoJournal) {
		t.Fatalf("got %v, want ErrNoJournal", err)
	}
}

func TestRollbackRefusesATamperedBackup(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	o := opts(t, data)

	_, err := migrate.Run(context.Background(), migrate.WithStep(o, func(n string) error {
		if n == "backup_done" {
			return errCrash
		}

		return nil
	}))
	if !errors.Is(err, errCrash) {
		t.Fatal(err)
	}

	j, _, _ := migrate.ReadJournal(data)

	f, err := os.OpenFile(j.Backup.Location, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = f.WriteAt([]byte{1, 2, 3}, 10)
	_ = f.Close()

	before := tree(t, data)

	if _, err := migrate.Rollback(context.Background(), o); !errors.Is(err, migrate.ErrChecksum) {
		t.Fatalf("got %v, want ErrChecksum", err)
	}

	if d := diffTrees(before, tree(t, data)); d != "" {
		t.Errorf("a bad backup must leave the data alone: %s", d)
	}
}

func TestPreviewWritesNothing(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	before := tree(t, data)
	o := opts(t, data)

	p, err := migrate.Preview(o)
	if err != nil {
		t.Fatal(err)
	}

	if len(p.Plan.Pending()) == 0 || p.BackupPath == "" || p.BackupFree <= 0 || p.Plan.DataBytes <= 0 || !p.EnoughSpace {
		t.Errorf("preview: %+v", p)
	}

	if d := diffTrees(before, tree(t, data)); d != "" {
		t.Errorf("preview wrote: %s", d)
	}

	if entries, _ := os.ReadDir(filepath.Dir(p.BackupPath)); len(entries) != 0 {
		t.Errorf("preview created the backup: %v", entries)
	}

	_ = io.Discard
}

func TestBackupDirFormatIsPinned(t *testing.T) {
	t.Parallel()

	// The layout package computes the same path; the two are reconciled at merge (INK-69 Q20 = C).
	if got, want := migrate.BackupDir("/home/u/.local/share/agentink/", "20261229T100000Z"), "/home/u/.local/share/agentink.backup/20261229T100000Z"; got != want {
		t.Fatalf("BackupDir = %s, want %s", got, want)
	}
}

func TestRunWritesTheBackupToTheDefaultAndToTheChosenDirectory(t *testing.T) {
	t.Parallel()

	for _, chosen := range []bool{false, true} {
		data := filepath.Join(t.TempDir(), "data")
		writeTree(t, data, map[string]string{"projects/hub/events.jsonl": "", fOrders: "{}"})

		parent := migrate.BackupParent(data)
		o := migrate.Options{DataDir: data, World: rules, FallbackWorld: worldRome, Now: fixedNow}

		if chosen {
			parent = filepath.Join(t.TempDir(), "elsewhere")
			o.BackupDir = parent
		}

		if _, err := migrate.Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}

		if _, err := os.Stat(filepath.Join(parent, "20261229T100000Z", "premigration.tar.gz")); err != nil {
			t.Errorf("chosen=%v: %v", chosen, err)
		}
	}
}

func TestBackupDirInsideOrEqualToTheDataDirectoryIsRefused(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	before := tree(t, data)

	for _, dir := range []string{data, filepath.Join(data, "backups")} {
		o := migrate.Options{DataDir: data, BackupDir: dir, World: rules, Now: fixedNow}

		if _, err := migrate.Run(context.Background(), o); !errors.Is(err, migrate.ErrBackupInsideData) {
			t.Errorf("Run with %s: %v", dir, err)
		}

		if _, err := migrate.Preview(o); !errors.Is(err, migrate.ErrBackupInsideData) {
			t.Errorf("Preview with %s: %v", dir, err)
		}
	}

	if d := diffTrees(before, tree(t, data)); d != "" {
		t.Errorf("a refused backup location changed the disk: %s", d)
	}
}

// H2c: the hub log moves to the instance and the profile keeps a copy of it, so the world selection
// (a profile event) is replayed from the profile and the devices from the instance.
func TestRunSeedsTheProfileHubLogFromTheInstanceOne(t *testing.T) {
	t.Parallel()

	data := oldData(t)

	if _, err := migrate.Run(context.Background(), opts(t, data)); err != nil {
		t.Fatal(err)
	}

	fromInstance, err := os.ReadFile(filepath.Join(data, "instance", "projects", "hub", "events.jsonl")) //nolint:gosec // a temp dir
	if err != nil {
		t.Fatal(err)
	}

	fromProfile, err := os.ReadFile(filepath.Join(profileDir(data), "projects", "hub", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	if string(fromInstance) != lineForest+"\n"+lineEdo+"\n" || string(fromProfile) != string(fromInstance) {
		t.Fatalf("instance hub log %q, profile hub log %q", fromInstance, fromProfile)
	}
}

func TestRun_ReplacesEmptyDestinationDirectoryTree(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	writeTree(t, data, map[string]string{
		"hooks/claude-settings.json": `{"ok":true}`,
		"hooks/agy-transcript/s1":    "42\n",
	})

	// Simulate an empty instance/hooks/agy-transcript created before migration.
	if err := os.MkdirAll(filepath.Join(data, "instance", "hooks", "agy-transcript"), 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := migrate.Run(context.Background(), opts(t, data)); err != nil {
		t.Fatalf("migrate.Run with empty destination tree failed: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(data, "instance", "hooks", "agy-transcript", "s1")) //nolint:gosec // temp dir
	if err != nil || string(got) != "42\n" {
		t.Fatalf("migrated hook state = (%q, %v), want 42", got, err)
	}
}

func TestRun_StillConflictsWhenDestinationHasAFile(t *testing.T) {
	t.Parallel()

	data := oldData(t)
	writeTree(t, data, map[string]string{
		"hooks/claude-settings.json":          `{"old":true}`,
		"instance/hooks/agy-transcript/exist": "99\n",
	})

	if _, err := migrate.Run(context.Background(), opts(t, data)); !errors.Is(err, migrate.ErrConflict) {
		t.Fatalf("migrate.Run with non-empty destination = %v, want ErrConflict", err)
	}
}
