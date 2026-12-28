package migrate_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/migrate"
)

// writeTree creates files (path -> content) under root; a path ending in "/" is a directory.
const aLog = "projects/a/events.jsonl"

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(p, 0o700); err != nil {
				t.Fatal(err)
			}

			continue
		}

		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLockSecondTakerExitsAtOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	first, err := migrate.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}

	defer first.Close() //nolint:errcheck // test

	start := time.Now()
	_, err = migrate.Lock(dir)

	if !errors.Is(err, migrate.ErrBusy) {
		t.Fatalf("second lock: got %v, want ErrBusy", err)
	}

	if time.Since(start) > 2*time.Second {
		t.Fatalf("the second taker waited %s instead of failing at once", time.Since(start))
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := migrate.Lock(dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}

	_ = again.Close()
}

// TestLockHelper is the second process of TestLockTwoProcesses.
func TestLockHelper(t *testing.T) {
	t.Parallel()

	dir := os.Getenv("MIGRATE_LOCK_HELPER_DIR")
	if dir == "" {
		t.Skip("helper process only")
	}

	_, err := migrate.Lock(dir)
	if errors.Is(err, migrate.ErrBusy) {
		os.Exit(7)
	}

	if err != nil {
		os.Exit(1)
	}

	os.Exit(0)
}

func TestLockTwoProcesses(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	f, err := migrate.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}

	helper := func() error {
		cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestLockHelper$") //nolint:gosec // the test binary itself

		cmd.Env = append(os.Environ(), "MIGRATE_LOCK_HELPER_DIR="+dir)

		return cmd.Run()
	}

	err = helper()

	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("the other process: got %v, want exit 7 (busy)", err)
	}

	_ = f.Close()

	if err := helper(); err != nil {
		t.Fatalf("after release the other process should win: %v", err)
	}
}

func TestBackupHoldsTheWholeDirectoryAndChecksOut(t *testing.T) {
	t.Parallel()

	data := filepath.Join(t.TempDir(), "data")
	writeTree(t, data, map[string]string{
		aLog:                       "one\n",
		fHubDB:                     "index",
		"render/cache/x":           "cache",
		"empty/":                   "",
		fInkdLck:                   "",
		fJournal:                   "{}",
		"instance/migrate.lock":    "",
		"users/owner/profiles/d/s": "session",
	})

	if err := os.Symlink("projects/a", filepath.Join(data, "link")); err != nil {
		t.Fatal(err)
	}

	target := migrate.DirTarget{Dir: filepath.Join(t.TempDir(), "bk")}

	info, err := migrate.WriteBackup(context.Background(), data, target, "b.tar.gz")
	if err != nil {
		t.Fatal(err)
	}

	if info.SHA256 == "" || info.Files != 4 || info.Bytes == 0 {
		t.Fatalf("info: %+v", info)
	}

	got := tarNames(t, target, "b.tar.gz")

	for _, want := range []string{aLog, fHubDB, "render/cache/x", "empty/", "link", "users/owner/profiles/d/s"} {
		if !got[want] {
			t.Errorf("backup lacks %q (has %v)", want, got)
		}
	}

	for _, no := range []string{fInkdLck, fJournal, "instance/migrate.lock"} {
		if got[no] {
			t.Errorf("backup must not hold %q", no)
		}
	}

	if _, err := os.Stat(filepath.Join(target.Dir, "b.tar.gz.partial")); !os.IsNotExist(err) {
		t.Fatalf("a .partial file is left: %v", err)
	}
}

func tarNames(t *testing.T, target migrate.Target, name string) map[string]bool {
	t.Helper()

	r, err := target.Open(name)
	if err != nil {
		t.Fatal(err)
	}

	defer r.Close() //nolint:errcheck // test

	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}

	out := map[string]bool{}
	tr := tar.NewReader(gz)

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}

		if err != nil {
			t.Fatal(err)
		}

		out[h.Name] = true
	}
}

func TestBackupRefusesToWriteInsideTheDataDirectory(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	writeTree(t, data, map[string]string{aLog: "x"})

	_, err := migrate.WriteBackup(context.Background(), data, migrate.DirTarget{Dir: filepath.Join(data, "backups")}, "b.tar.gz")
	if !errors.Is(err, migrate.ErrBackupInsideData) {
		t.Fatalf("got %v, want ErrBackupInsideData", err)
	}

	if _, err := os.Stat(filepath.Join(data, "backups")); !os.IsNotExist(err) {
		t.Fatalf("nothing may be created inside the data directory: %v", err)
	}
}

func TestBackupChecksumMismatchIsCaught(t *testing.T) {
	t.Parallel()

	data := filepath.Join(t.TempDir(), "data")
	writeTree(t, data, map[string]string{aLog: "x"})

	target := migrate.DirTarget{Dir: filepath.Join(t.TempDir(), "bk")}

	info, err := migrate.WriteBackup(context.Background(), data, target, "b.tar.gz")
	if err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(target.Where("b.tar.gz"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.WriteAt([]byte{0xff}, 4); err != nil {
		t.Fatal(err)
	}

	_ = f.Close()

	if err := migrate.VerifyBackup(target, info); !errors.Is(err, migrate.ErrChecksum) {
		t.Fatalf("got %v, want ErrChecksum", err)
	}
}

func TestJournalRoundTripAndBadFile(t *testing.T) {
	t.Parallel()

	j := migrate.Journal{State: migrate.StatePlanned, ProfileID: "01X", World: "edo"}
	j.MarkMoved("orders.json")
	j.MarkMoved("orders.json")

	roundTrip := t.TempDir()
	if err := j.Write(roundTrip, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}

	got, ok, err := migrate.ReadJournal(roundTrip)
	if err != nil || !ok || got.World != "edo" || len(got.Moved) != 1 || got.Version != 1 || got.UpdatedAt.IsZero() {
		t.Fatalf("round trip: %+v %v %v", got, ok, err)
	}

	data := t.TempDir()

	if _, ok, err := migrate.ReadJournal(data); ok || err != nil {
		t.Fatalf("no journal: %v %v", ok, err)
	}

	writeTree(t, data, map[string]string{fJournal: "{not json"})

	if _, _, err := migrate.ReadJournal(data); !errors.Is(err, migrate.ErrBadJournal) {
		t.Fatalf("got %v, want ErrBadJournal", err)
	}
}

func TestLayoutVersionReadsLayoutJSON(t *testing.T) {
	t.Parallel()

	data := t.TempDir()

	if v, err := migrate.LayoutVersion(data); err != nil || v != 0 {
		t.Fatalf("absent: %d %v", v, err)
	}

	writeTree(t, data, map[string]string{fLayout: `{"version":2}`})

	if v, err := migrate.LayoutVersion(data); err != nil || v != 2 {
		t.Fatalf("v2: %d %v", v, err)
	}

	writeTree(t, data, map[string]string{fLayout: `nope`})

	if _, err := migrate.LayoutVersion(data); !errors.Is(err, migrate.ErrBadLayoutFile) {
		t.Fatalf("bad: %v", err)
	}
}
