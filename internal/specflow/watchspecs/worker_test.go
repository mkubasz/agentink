package watchspecs_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

const slug = "shop"

type projects struct{ p api.Project }

func (f projects) Get(string) (api.Project, error) { return f.p, nil }
func (f projects) List() []api.Project             { return []api.Project{f.p} }

type notes struct {
	mu  sync.Mutex
	got []string
}

func (n *notes) note(project string) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.got = append(n.got, project)
}

func (n *notes) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()

	return len(n.got)
}

func specDoc(id string) string {
	return "---\nid: " + id + "\ntitle: T\nstep: analyst\nstatus: todo\nbranch: main\n---\n<!-- spec-card -->\n\n# " + id + " — T\n\n## Log\n- 2026-12-16 09:00 — spec opened\n"
}

func setup(t *testing.T) (string, *domain.Store, *syncworkspace.Scanner, projects) {
	t.Helper()

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs", "specs", "archive"), 0o700); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(repo, "docs", "specs", "INK-1-t.md"), specDoc("INK-1"))

	p := projects{api.Project{Slug: slug, Path: repo, SpecsDir: "docs/specs"}}
	store := domain.NewStore()
	sc := syncworkspace.New(p, store, nil, nil)

	if err := sc.ScanAll(t.Context()); err != nil {
		t.Fatal(err)
	}

	return repo, store, sc, p
}

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func listed(t *testing.T, sc *syncworkspace.Scanner, id string) bool {
	t.Helper()

	rec := httptest.NewRecorder()
	sc.HandleListSpecs(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/specs", nil))

	var rows []api.SpecSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}

	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}

	return false
}

// D5 (R14): a spec file written in docs/specs/ by anyone is on GET /v1/specs
// within five seconds with no manual refresh, and the panel is told.
func TestNewSpecListedWithinFiveSeconds(t *testing.T) {
	t.Parallel()

	repo, store, sc, p := setup(t)
	n := &notes{}
	w := watchspecs.New(p, sc, store, n.note, 0, nil)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() { w.Run(ctx); close(done) }()

	t.Cleanup(func() { cancel(); <-done })

	time.Sleep(100 * time.Millisecond) // the first pass records what is there
	write(t, filepath.Join(repo, "docs", "specs", "INK-2-t.md"), specDoc("INK-2"))

	deadline := time.Now().Add(5 * time.Second)
	for !listed(t, sc, "INK-2") {
		if time.Now().After(deadline) {
			t.Fatal("INK-2 not listed within 5 s")
		}

		time.Sleep(100 * time.Millisecond)
	}

	if n.count() == 0 {
		t.Fatal("the panel was not told of the rescan")
	}

	before := n.count()

	w.Poll(t.Context())

	if n.count() != before {
		t.Fatal("a poll with nothing changed rescanned")
	}
}

// P9: RefreshSpec of a spec moved to archive/ holds the store's write lock
// and scans the project; a poll at the same time must neither deadlock nor
// scan inside that lock.
func TestScanDoesNotDeadlockRefreshSpec(t *testing.T) {
	t.Parallel()

	repo, store, sc, p := setup(t)
	w := watchspecs.New(p, sc, store, func(string) {}, time.Millisecond, nil)
	w.Poll(t.Context())

	if err := os.Rename(filepath.Join(repo, "docs", "specs", "INK-1-t.md"), filepath.Join(repo, "docs", "specs", "archive", "INK-1-t.md")); err != nil {
		t.Fatal(err)
	}

	finished := make(chan error, 2)

	go func() {
		_, err := sc.RefreshSpec(t.Context(), slug, "INK-1")
		finished <- err
	}()

	go func() { w.Poll(t.Context()); finished <- nil }()

	for range 2 {
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("refresh: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("deadlock: refresh and poll did not finish")
		}
	}

	sp, ok := store.GetSpec(slug, "INK-1")
	if !ok || !sp.Summary.Archived {
		t.Fatalf("INK-1 after archive: %+v %v", sp.Summary, ok)
	}
}
