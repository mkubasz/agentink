package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/migrate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	worlds "github.com/mkubasz/agentink/internal/worlds/domain"
)

// G11 and G12 of INK-69 at the level of the hub's run(): an old-layout data directory, shaped like
// the real inventory, is started with the defaults and must come up migrated and serve what it
// served before. Everything lives in temp directories; no real data directory is read or written.

// readPaths are the GETs compared before and after the migration (the status carries the version).
var readPaths = []string{"/v1/projects", "/v1/inbox?status=all", "/v1/world", "/v1/devices", "/v1/orders", "/v1/hosts"}

// seedHub fills dir, in the new layout, through the hub's own API and returns what the API said
// about it. The result stands for "the hub's answers before the migration".
func seedHub(t *testing.T, dir string) map[string]string {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dir}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	h := a.Handler()

	post := func(method, path, body string, want int) {
		t.Helper()

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)

		if rec.Code != want {
			t.Fatalf("%s %s = %d (want %d): %s", method, path, rec.Code, want, rec.Body.String())
		}
	}

	reg, _ := json.Marshal(api.RegisterProjectRequest{Slug: "demo", Name: "Demo", Path: t.TempDir()})
	post(http.MethodPost, "/v1/projects", string(reg), http.StatusCreated)
	post(http.MethodPost, "/v1/questions", `{"project":"demo","question":{"kind":"decision","title":"Ship it?","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}}`, http.StatusCreated)
	post(http.MethodPut, "/v1/world", `{"world":"edo"}`, http.StatusOK)
	post(http.MethodPost, "/v1/devices", `{"name":"tablet","kind":"client"}`, http.StatusCreated)
	post(http.MethodPost, "/v1/orders/import", `{"orders":[],"seed_defaults":true}`, http.StatusOK)

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// The reference is what a restarted hub answers on the new layout: the first run's own answers
	// carry timestamps that the log rounds, so only a replay is comparable.
	return answersOf(t, dir)
}

// answersOf starts the hub's app on dir, reads readPaths and closes it again.
func answersOf(t *testing.T, dir string) map[string]string {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dir}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	h := a.Handler()
	before := map[string]string{}

	for _, p := range readPaths {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, http.NoBody))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", p, rec.Code, rec.Body.String())
		}

		before[p] = rec.Body.String()
	}

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	return before
}

// toOldLayout turns a directory written by the hub into the single-profile layout the hub used to
// write: projects/ (the hub project's two logs joined), files at the top, and the debris an old
// installation has (hub.duckdb, render/, a lock file, a cache).
func toOldLayout(t *testing.T, dir string) {
	t.Helper()

	prof, err := layout.NewProfile(dir, tenancy.DefaultScope())
	if err != nil {
		t.Fatal(err)
	}

	inst := layout.NewInstance(dir)

	move := func(from, to string) {
		t.Helper()

		if _, err := os.Lstat(from); err != nil {
			return
		}

		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}

	move(prof.ProjectsDir(), filepath.Join(dir, "projects"))

	for old, now := range prof.Entries() {
		if old != "projects" {
			move(now, filepath.Join(dir, old))
		}
	}

	for old, now := range inst.Entries() {
		move(now, filepath.Join(dir, old))
	}

	joinHubLogs(t, dir, inst)

	for _, gone := range []string{"users", "instance"} {
		if err := os.RemoveAll(filepath.Join(dir, gone)); err != nil {
			t.Fatal(err)
		}
	}

	for rel, body := range map[string]string{"hub.duckdb": "disposable", "render/cache.txt": "x", "workflows/notes.md": "a workflow file"} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// joinHubLogs writes the old single hub log: the instance's events (devices) then the profile's (the world).
func joinHubLogs(t *testing.T, dir string, inst layout.Instance) {
	t.Helper()

	// The hub project: instance events (devices) then the profile's (the world), one old log.
	hubLog := filepath.Join(dir, "projects", "hub", "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(hubLog), 0o700); err != nil {
		t.Fatal(err)
	}

	var joined []byte

	for _, p := range []string{filepath.Join(inst.HubProject(), "events.jsonl"), hubLog} {
		if raw, err := os.ReadFile(p); err == nil { //nolint:gosec // a temp dir
			joined = append(joined, raw...)
		}
	}

	if err := os.WriteFile(hubLog, joined, 0o600); err != nil { //nolint:gosec // a temp dir
		t.Fatal(err)
	}
}

// oldEvents is every (project, event id) of the old layout's logs.
func oldEvents(t *testing.T, dir string) []string {
	t.Helper()

	return eventsUnder(t, filepath.Join(dir, "projects"))
}

func eventsUnder(t *testing.T, projects string) []string {
	t.Helper()

	entries, err := os.ReadDir(projects)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		_, err := eventlog.Read(filepath.Join(projects, e.Name(), "events.jsonl"), func(ev eventlog.Envelope) error {
			out = append(out, ev.ID)

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	sort.Strings(out)

	return out
}

// startHub runs the hub like the binary does (flags only, defaults for everything else) and
// returns a client for its socket and a function that stops it and returns its exit code.
func startHub(t *testing.T, dir string, extra ...string) (get func(path string) string, stop func() int, stderr *bytes.Buffer) {
	t.Helper()

	sockDir, err := os.MkdirTemp("", "hub") //nolint:usetesting // t.TempDir carries the test name, which can pass the socket path limit
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	sock := filepath.Join(sockDir, "s")
	ctx, cancel := context.WithCancel(t.Context())
	buf := &lockedWriter{w: &bytes.Buffer{}}
	stderr = buf.w
	codes := make(chan int, 1)

	args := append([]string{
		flagData, dir, flagSocket, sock, flagHTTP, optOff, flagDAV, optOff, flagRender, optOff,
		flagObs, optOff, flagRex, optOff,
	}, extra...)

	go func() { codes <- run(ctx, args, io.Discard, buf) }()

	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}, Timeout: 20 * time.Second}

	stop = func() int {
		cancel()

		select {
		case c := <-codes:
			return c
		case <-time.After(30 * time.Second):
			t.Fatal("the hub did not stop")

			return -1
		}
	}

	get = func(path string) string {
		t.Helper()

		resp, err := client.Get("http://hub" + path) //nolint:noctx // a test against a unix socket
		if err != nil {
			t.Fatalf("GET %s: %v (hub stderr: %s)", path, err, buf.snapshot())
		}

		defer resp.Body.Close() //nolint:errcheck // a test

		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, resp.StatusCode, body)
		}

		return string(body)
	}

	deadline := time.Now().Add(60 * time.Second)

	for time.Now().Before(deadline) {
		select {
		case c := <-codes:
			codes <- c

			return get, stop, stderr // the hub exited: the caller reads the code and the message
		default:
		}

		if resp, err := client.Get("http://hub/healthz/live"); err == nil { //nolint:noctx // readiness probe against local unix socket
			_ = resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return get, stop, stderr
			}
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Fatal("the hub never listened")

	return nil, nil, nil
}

// lockedWriter makes a bytes.Buffer safe for the hub's goroutines and the test.
type lockedWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) snapshot() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.String()
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.Write(p)
}

func TestE2E_G11_OldLayoutStartsMigratedAndServesTheSameData(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "data")
	before := seedHub(t, dir)
	toOldLayout(t, dir)

	oldIDs := oldEvents(t, dir)
	if len(oldIDs) < 6 {
		t.Fatalf("the fixture is too small to prove anything: %d events", len(oldIDs))
	}

	get, stop, stderr := startHub(t, dir)

	for _, p := range readPaths {
		if got := get(p); got != before[p] {
			t.Errorf("GET %s differs after the migration\nbefore: %s\nafter:  %s", p, before[p], got)
		}
	}

	if code := stop(); code != 0 {
		t.Fatalf("the hub exited %d: %s", code, stderr.String())
	}

	assertMigrated(t, dir, oldIDs)
	assertSecondStartDoesNothing(t, dir, before)
}

func assertMigrated(t *testing.T, dir string, oldIDs []string) {
	t.Helper()

	prof, _ := layout.NewProfile(dir, tenancy.DefaultScope())
	inst := layout.NewInstance(dir)

	if f, err := layout.ReadFile(dir); err != nil || f.Version != layout.CurrentVersion {
		t.Fatalf("layout.json = %+v, %v", f, err)
	}

	for _, old := range []string{"projects", "orders.json", "workflows", "hub.duckdb.keep"} {
		if old == "hub.duckdb.keep" {
			continue
		}

		if _, err := os.Lstat(filepath.Join(dir, old)); err == nil {
			t.Errorf("%s is still in the old place", old)
		}
	}

	for _, want := range []string{prof.ProfileFile(), prof.Orders(), filepath.Join(prof.Workflows(), "notes.md"), inst.LayoutFile(), filepath.Join(inst.HubProject(), "events.jsonl")} {
		if _, err := os.Stat(want); err != nil {
			t.Errorf("missing after the migration: %v", err)
		}
	}

	rec, err := prof.ReadRecord()
	if err != nil || rec.World != worlds.WorldEdo {
		t.Fatalf("profile.json = %+v, %v; the default profile's world must come from the last selection", rec, err)
	}

	// Every event of the old logs is in the new ones: the profile's project logs and the instance's hub log.
	have := map[string]bool{}
	for _, id := range append(eventsUnder(t, prof.ProjectsDir()), eventsUnder(t, inst.ProjectsDir())...) {
		have[id] = true
	}

	for _, id := range oldIDs {
		if !have[id] {
			t.Errorf("event %s was lost", id)
		}
	}

	assertBackup(t, dir)
}

func assertBackup(t *testing.T, dir string) {
	t.Helper()

	j, _, err := migrate.ReadJournal(dir)
	if err != nil || j.Backup == nil || j.State != migrate.StateFinished {
		t.Fatalf("journal = %+v, %v", j, err)
	}

	matches, _ := filepath.Glob(dir + ".backup/*/premigration.tar.gz")
	if len(matches) != 1 {
		t.Fatalf("backups: %v", matches)
	}

	if err := migrate.VerifyBackup(migrate.DirTarget{Dir: filepath.Dir(matches[0])}, *j.Backup); err != nil {
		t.Fatalf("the backup does not verify: %v", err)
	}
}

func assertSecondStartDoesNothing(t *testing.T, dir string, before map[string]string) {
	t.Helper()

	backupsBefore, _ := filepath.Glob(dir + ".backup/*")

	get, stop, stderr := startHub(t, dir)

	for _, p := range readPaths {
		if got := get(p); got != before[p] {
			t.Errorf("second start: GET %s differs", p)
		}
	}

	if code := stop(); code != 0 {
		t.Fatalf("second start exited %d: %s", code, stderr.String())
	}

	if after, _ := filepath.Glob(dir + ".backup/*"); len(after) != len(backupsBefore) {
		t.Fatalf("a second start made another backup: %v -> %v", backupsBefore, after)
	}
}

// A hub killed after any durable step of the migration converges when it is started again, to the
// data an uninterrupted start gives.
func TestE2E_G11_KilledMidMigrationConverges(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "data")
	before := seedHub(t, dir)
	toOldLayout(t, dir)

	oldIDs := oldEvents(t, dir)

	// The "kill": a migration that stops after its first renames, as a crash would leave the disk.
	errCrash := errors.New("simulated crash")

	_, err := migrate.Run(t.Context(), migrate.Options{
		DataDir: dir, World: worlds.MigrationRules(), FallbackWorld: worlds.DefaultWorld,
		AfterStep: func(name string) error {
			if name == "moved:orders.json" {
				return errCrash
			}

			return nil
		},
	})
	if !errors.Is(err, errCrash) {
		t.Fatalf("the interrupted run = %v, want the simulated crash", err)
	}

	if _, err := os.Stat(layout.NewInstance(dir).LayoutFile()); err == nil {
		t.Fatal("the interrupted run had finished already")
	}

	get, stop, stderr := startHub(t, dir)

	for _, p := range readPaths {
		if got := get(p); got != before[p] {
			t.Errorf("GET %s differs after a resumed migration", p)
		}
	}

	if code := stop(); code != 0 {
		t.Fatalf("the hub exited %d: %s", code, stderr.String())
	}

	assertMigrated(t, dir, oldIDs)
}

// G12: with AGENTINK_AUTO_MIGRATE=off the hub refuses an old layout, names the command and changes nothing.
func TestE2E_G12_AutoMigrateOffRefusesAndNamesTheCommand(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "data")
	seedHub(t, dir)
	toOldLayout(t, dir)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	var stderr bytes.Buffer

	code := run(ctx, []string{
		flagData, dir, flagSocket, filepath.Join(t.TempDir(), "s"), flagHTTP, optOff, flagDAV, optOff, flagRender, optOff,
		flagObs, optOff, flagRex, optOff, "--auto-migrate", optOff,
	}, io.Discard, &stderr)

	if code != 1 || !strings.Contains(stderr.String(), "agentink-cli instance migrate") {
		t.Fatalf("exit %d, stderr %q: want a refusal that names the command", code, stderr.String())
	}

	for _, gone := range []string{"instance", "users"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("a refused start created %s", gone)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "projects")); err != nil {
		t.Fatalf("a refused start moved the projects: %v", err)
	}
}
